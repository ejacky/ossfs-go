// Package statcache caches object attributes (the equivalent of ossfs'
// StatCache). A stat on an object-backed filesystem costs one HEAD request, and
// readdir/lookup sequences do many of them, so the cache is essential.
//
// The flags mirror src/cache.cpp:
//   - Fake:      the entry was synthesised from a ListObjects result (no HEAD)
//   - NoObject:  negative entry ("this key does not exist")
//   - NoTruncate: entry must not be evicted (used during rename)
package statcache

import (
	"sync"
	"time"

	"ossfs-go/internal/meta"
)

// Entry is one cached attribute set.
type Entry struct {
	Meta       *meta.Meta
	ETag       string
	Fetched    time.Time
	Hits       int
	Fake       bool
	NoObject   bool
	NoTruncate bool
}

// Cache is a size and time limited attribute cache.
type Cache struct {
	mu   sync.RWMutex
	m    map[string]*Entry
	size int
	// expire < 0 disables expiry; 0 means "expire immediately".
	expire   time.Duration
	interval bool // reset Fetched on hit (stat_cache_interval_expire)
	now      func() time.Time
}

// New creates a cache. size<=0 disables the cache; expire<0 disables expiry.
func New(size int, expire time.Duration, interval bool) *Cache {
	return &Cache{
		m:        map[string]*Entry{},
		size:     size,
		expire:   expire,
		interval: interval,
		now:      time.Now,
	}
}

// SetClock overrides the clock (tests).
func (c *Cache) SetClock(f func() time.Time) { c.now = f }

func (c *Cache) expired(e *Entry) bool {
	if c.expire < 0 || e.NoTruncate {
		return false
	}
	return c.now().Sub(e.Fetched) > c.expire
}

// Get returns a cached entry for path. overcheck also tries the directory form
// (path + "/"), matching ossfs' behaviour for ambiguous keys.
func (c *Cache) Get(path string, overcheck bool) (*Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	keys := []string{path}
	if overcheck && path != "/" && !hasTrailingSlash(path) {
		keys = append([]string{path + "/"}, keys...)
	}
	for _, k := range keys {
		e, ok := c.m[k]
		if !ok {
			continue
		}
		if e.NoObject {
			if c.expired(e) {
				delete(c.m, k)
				return nil, false
			}
			return e, true
		}
		if c.expired(e) {
			delete(c.m, k)
			return nil, false
		}
		e.Hits++
		if c.interval {
			e.Fetched = c.now()
		}
		return e, true
	}
	return nil, false
}

// Put stores an entry, evicting when the cache is over its size limit.
func (c *Cache) Put(path string, e *Entry) {
	if c.size <= 0 || e == nil {
		return
	}
	if e.Fetched.IsZero() {
		e.Fetched = c.now()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[path] = e
	if len(c.m) > c.size {
		c.evictLocked()
	}
}

// evictLocked drops the least used entries, never the NoTruncate ones.
func (c *Cache) evictLocked() {
	for len(c.m) > c.size {
		var victim string
		worst := int(^uint(0) >> 1)
		for k, e := range c.m {
			if e.NoTruncate {
				continue
			}
			if e.Hits < worst {
				worst, victim = e.Hits, k
			}
		}
		if victim == "" {
			return
		}
		delete(c.m, victim)
	}
}

// Delete removes path from the cache.
func (c *Cache) Delete(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, path)
	if !hasTrailingSlash(path) {
		delete(c.m, path+"/")
	}
}

// MarkNoObject records a negative entry.
func (c *Cache) MarkNoObject(path string) {
	c.Put(path, &Entry{NoObject: true})
}

// IsNoObject reports whether path is cached as missing.
func (c *Cache) IsNoObject(path string) bool {
	e, ok := c.Get(path, false)
	return ok && e.NoObject
}

// Len returns the number of entries.
func (c *Cache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.m)
}

// Clear drops everything.
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = map[string]*Entry{}
}

func hasTrailingSlash(p string) bool {
	return len(p) > 0 && p[len(p)-1] == '/'
}
