package statcache

import (
	"testing"
	"time"

	"ossfs-go/internal/meta"
)

func entry(name string) *Entry {
	return &Entry{Meta: &meta.Meta{Size: int64(len(name))}}
}

func TestCacheHitAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(10, time.Minute, false)
	c.SetClock(func() time.Time { return now })

	c.Put("/a", entry("a"))
	if _, ok := c.Get("/a", false); !ok {
		t.Fatal("expected hit")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := c.Get("/a", false); ok {
		t.Fatal("expected expiry")
	}
}

func TestIntervalExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(10, time.Minute, true)
	c.SetClock(func() time.Time { return now })
	c.Put("/a", entry("a"))

	for i := 0; i < 5; i++ {
		now = now.Add(30 * time.Second)
		if _, ok := c.Get("/a", false); !ok {
			t.Fatalf("interval mode should keep entry alive at %v", now)
		}
	}
}

func TestDirOvercheck(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(10, time.Minute, false)
	c.SetClock(func() time.Time { return now })
	c.Put("/dir/", entry("dir"))
	if _, ok := c.Get("/dir", true); !ok {
		t.Fatal("overcheck should find the directory entry")
	}
	if _, ok := c.Get("/dir", false); ok {
		t.Fatal("exact lookup must not match the directory form")
	}
}

func TestNegativeCache(t *testing.T) {
	now := time.Unix(1000, 0)
	c := New(10, time.Minute, false)
	c.SetClock(func() time.Time { return now })
	c.MarkNoObject("/missing")
	if !c.IsNoObject("/missing") {
		t.Fatal("expected negative hit")
	}
	if c.IsNoObject("/other") {
		t.Fatal("unexpected negative hit")
	}
}

func TestEvictionKeepsNoTruncate(t *testing.T) {
	c := New(2, -1, false)
	pinned := entry("pinned")
	pinned.NoTruncate = true
	c.Put("/pinned", pinned)
	c.Put("/a", entry("a"))
	c.Put("/b", entry("b"))
	if _, ok := c.Get("/pinned", false); !ok {
		t.Fatal("NoTruncate entry was evicted")
	}
	if c.Len() > 2 {
		t.Fatalf("cache over size: %d", c.Len())
	}
}

func TestDelete(t *testing.T) {
	c := New(10, -1, false)
	c.Put("/a", entry("a"))
	c.Delete("/a")
	if _, ok := c.Get("/a", false); ok {
		t.Fatal("expected miss after delete")
	}
}
