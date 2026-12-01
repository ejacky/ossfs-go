package vfs

import (
	"context"
	"errors"
	"testing"

	"ossfs-go/internal/options"
	"ossfs-go/internal/store"
)

func newTestVFS(t *testing.T) (*VFS, *store.MemStore) {
	t.Helper()
	ms := store.NewMemStore()
	if err := ms.PutBytes("dir/a.txt", []byte("aaa"), map[string]string{
		"x-oss-meta-mode": "100600",
		"x-oss-meta-uid":  "7",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.PutBytes("dir/b.txt", []byte("bb"), map[string]string{
		"x-oss-meta-mode": "100755",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.PutBytes("dir/", nil, map[string]string{
		"x-oss-meta-mode": "40750",
	}); err != nil {
		t.Fatal(err)
	}
	opts := options.Default()
	opts.Store = "mem"
	return New(ms, opts), ms
}

func TestStatFilesAndDirs(t *testing.T) {
	v, _ := newTestVFS(t)
	ctx := context.Background()

	m, err := v.Stat(ctx, "/dir/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if m.Mode != 0100600 || m.UID != 7 || m.Size != 3 {
		t.Fatalf("unexpected meta: mode=%o uid=%d size=%d", m.Mode, m.UID, m.Size)
	}

	m, err = v.Stat(ctx, "/dir")
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsDir {
		t.Fatalf("expected directory, got mode=%o", m.Mode)
	}

	m, err = v.Stat(ctx, "/")
	if err != nil || !m.IsDir {
		t.Fatalf("root stat: %v %+v", err, m)
	}

	if _, err := v.Stat(ctx, "/nope"); !errors.Is(err, ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}
}

func TestReaddir(t *testing.T) {
	v, _ := newTestVFS(t)
	entries, err := v.Readdir(context.Background(), "/dir")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	// The "dir/" placeholder object must not show up as a child.
	if len(entries) != 2 || !names["a.txt"] || !names["b.txt"] {
		t.Fatalf("entries=%v", names)
	}
}

// TestFakeStatIsRefreshed makes sure a listing-derived (fake) entry does not
// shadow real metadata: after Readdir, a Stat must still report the object's
// own mode.
func TestFakeStatIsRefreshed(t *testing.T) {
	v, _ := newTestVFS(t)
	ctx := context.Background()
	if _, err := v.Readdir(ctx, "/dir"); err != nil {
		t.Fatal(err)
	}
	m, err := v.Stat(ctx, "/dir/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if m.Mode != 0100600 || m.UID != 7 {
		t.Fatalf("fake entry leaked: mode=%o uid=%d", m.Mode, m.UID)
	}
}

func TestReaddirOptimizeTrustsListing(t *testing.T) {
	v, _ := newTestVFS(t)
	v.opts.ReaddirOptimize = true
	ctx := context.Background()
	if _, err := v.Readdir(ctx, "/dir"); err != nil {
		t.Fatal(err)
	}
	m, err := v.Stat(ctx, "/dir/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	// With readdir_optimize the listing-derived defaults are accepted.
	if m.Mode != 0100640 {
		t.Fatalf("expected listing default mode, got %o", m.Mode)
	}
}

func TestReadRange(t *testing.T) {
	v, _ := newTestVFS(t)
	ctx := context.Background()
	h, err := v.Open(ctx, "/dir/a.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Release(h)
	buf := make([]byte, 2)
	n, err := v.Read(ctx, h, buf, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || string(buf[:n]) != "aa" {
		t.Fatalf("n=%d data=%q", n, buf[:n])
	}
}

func TestOpenWriteRejected(t *testing.T) {
	v, _ := newTestVFS(t)
	if _, err := v.Open(context.Background(), "/dir/a.txt", 1); err == nil {
		t.Fatal("expected write open to fail")
	}
}
