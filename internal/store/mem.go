package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// MemStore is an in-memory Store used by unit tests and by the
// "-o store=mem" demo mode (mount without any cloud backend).
type MemStore struct {
	mu      sync.RWMutex
	objects map[string]*memObject
}

type memObject struct {
	data    []byte
	headers http.Header
	etag    string
	mtime   time.Time
}

// NewMemStore returns an empty in-memory store.
func NewMemStore() *MemStore {
	return &MemStore{objects: map[string]*memObject{}}
}

func (m *MemStore) String() string { return "mem" }

// Check always succeeds.
func (m *MemStore) Check(context.Context) error { return nil }

// Head implements Store.
func (m *MemStore) Head(_ context.Context, key string) (http.Header, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	o, ok := m.objects[key]
	if !ok {
		return nil, ErrNotExist
	}
	h := o.headers.Clone()
	h.Set("Content-Length", fmt.Sprint(len(o.data)))
	h.Set("ETag", `"`+o.etag+`"`)
	h.Set("Last-Modified", o.mtime.UTC().Format(http.TimeFormat))
	return h, nil
}

// List implements Store.
func (m *MemStore) List(_ context.Context, req ListRequest) (*ListResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	keys := make([]string, 0, len(m.objects))
	for k := range m.objects {
		if strings.HasPrefix(k, req.Prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	res := &ListResult{}
	seenPrefix := map[string]bool{}
	max := req.MaxKeys
	if max <= 0 {
		max = 1000
	}
	for _, k := range keys {
		if req.ContinuationToken != "" && k <= req.ContinuationToken {
			continue
		}
		if len(res.Objects)+len(res.CommonPrefixes) >= max {
			res.Truncated = true
			res.Next = k
			break
		}
		if req.Delimiter != "" {
			rest := k[len(req.Prefix):]
			if i := strings.Index(rest, req.Delimiter); i >= 0 {
				cp := req.Prefix + rest[:i+len(req.Delimiter)]
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					res.CommonPrefixes = append(res.CommonPrefixes, cp)
				}
				continue
			}
		}
		o := m.objects[k]
		res.Objects = append(res.Objects, Object{
			Key:          k,
			Size:         int64(len(o.data)),
			LastModified: o.mtime,
			ETag:         o.etag,
		})
	}
	return res, nil
}

// Get implements Store.
func (m *MemStore) Get(_ context.Context, key string, off, size int64) (io.ReadCloser, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	o, ok := m.objects[key]
	if !ok {
		return nil, ErrNotExist
	}
	data := o.data
	if off < 0 {
		off = 0
	}
	if off > int64(len(data)) {
		off = int64(len(data))
	}
	end := int64(len(data))
	if size >= 0 && off+size < end {
		end = off + size
	}
	return io.NopCloser(bytes.NewReader(data[off:end])), nil
}

// Put implements Store.
func (m *MemStore) Put(_ context.Context, key string, body io.Reader, size int64, headers map[string]string) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if size >= 0 && int64(len(data)) != size {
		return fmt.Errorf("size mismatch: declared %d, read %d", size, len(data))
	}
	h := http.Header{}
	for k, v := range headers {
		h.Set(k, v)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = &memObject{
		data:    data,
		headers: h,
		etag:    fmt.Sprintf("mem-%d", len(m.objects)+1),
		mtime:   time.Now(),
	}
	return nil
}

// Copy implements Store.
func (m *MemStore) Copy(_ context.Context, srcKey, dstKey string, headers map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	src, ok := m.objects[srcKey]
	if !ok {
		return ErrNotExist
	}
	h := http.Header{}
	for k, v := range headers {
		h.Set(k, v)
	}
	dst := &memObject{data: append([]byte(nil), src.data...), headers: h, mtime: time.Now()}
	dst.etag = fmt.Sprintf("mem-%d", len(m.objects)+1)
	m.objects[dstKey] = dst
	return nil
}

// Delete implements Store.
func (m *MemStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.objects[key]; !ok {
		return ErrNotExist
	}
	delete(m.objects, key)
	return nil
}

// PutBytes is a test helper that stores b with the given metadata headers.
func (m *MemStore) PutBytes(key string, b []byte, headers map[string]string) error {
	return m.Put(context.Background(), key, bytes.NewReader(b), int64(len(b)), headers)
}

// ObjectCount returns the number of stored objects (tests).
func (m *MemStore) ObjectCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.objects)
}
