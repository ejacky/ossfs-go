package store

import (
	"context"
	"errors"
	"io"
	"testing"
)

func readAll(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMemStorePutGetHead(t *testing.T) {
	ctx := context.Background()
	ms := NewMemStore()
	if err := ms.PutBytes("a/b.txt", []byte("hello"), map[string]string{"x-oss-meta-mode": "100644"}); err != nil {
		t.Fatal(err)
	}
	h, err := ms.Head(ctx, "a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Get("x-oss-meta-mode"); got != "100644" {
		t.Errorf("header=%q", got)
	}
	rc, err := ms.Get(ctx, "a/b.txt", 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, rc); got != "hello" {
		t.Errorf("body=%q", got)
	}
	rc, err = ms.Get(ctx, "a/b.txt", 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, rc); got != "ell" {
		t.Errorf("range body=%q", got)
	}
	if _, err := ms.Head(ctx, "missing"); !errors.Is(err, ErrNotExist) {
		t.Errorf("expected ErrNotExist, got %v", err)
	}
}

func TestMemStoreListDelimiter(t *testing.T) {
	ctx := context.Background()
	ms := NewMemStore()
	for _, k := range []string{"dir/a", "dir/b", "dir/sub/c", "top"} {
		if err := ms.PutBytes(k, []byte("x"), nil); err != nil {
			t.Fatal(err)
		}
	}
	res, err := ms.List(ctx, ListRequest{Prefix: "dir/", Delimiter: "/", MaxKeys: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Objects) != 2 {
		t.Fatalf("objects=%+v", res.Objects)
	}
	if len(res.CommonPrefixes) != 1 || res.CommonPrefixes[0] != "dir/sub/" {
		t.Fatalf("prefixes=%v", res.CommonPrefixes)
	}
}

func TestMemStoreCopyDelete(t *testing.T) {
	ctx := context.Background()
	ms := NewMemStore()
	if err := ms.PutBytes("src", []byte("data"), nil); err != nil {
		t.Fatal(err)
	}
	if err := ms.Copy(ctx, "src", "dst", map[string]string{"x-oss-meta-uid": "1"}); err != nil {
		t.Fatal(err)
	}
	h, err := ms.Head(ctx, "dst")
	if err != nil {
		t.Fatal(err)
	}
	if h.Get("x-oss-meta-uid") != "1" {
		t.Errorf("uid header missing: %v", h)
	}
	if err := ms.Delete(ctx, "src"); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Head(ctx, "src"); !errors.Is(err, ErrNotExist) {
		t.Errorf("expected ErrNotExist")
	}
	if ms.ObjectCount() != 1 {
		t.Errorf("count=%d", ms.ObjectCount())
	}
}
