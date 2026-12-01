//go:build linux

// Package fusefs_test contains a real mount test. It needs /dev/fuse and
// fusermount(3), so it only runs on Linux (inside WSL2 for this project):
//
//	go test ./internal/fusefs -run TestMountReadOnly -v
package fusefs_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"

	"ossfs-go/internal/fusefs"
	"ossfs-go/internal/options"
	"ossfs-go/internal/store"
	"ossfs-go/internal/vfs"
)

func TestMountReadOnly(t *testing.T) {
	ms := store.NewMemStore()
	if err := ms.PutBytes("hello.txt", []byte("hello world"), map[string]string{
		"x-oss-meta-mode":  "100644",
		"x-oss-meta-mtime": "1700000000",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.PutBytes("dir/nested.txt", []byte("nested"), map[string]string{
		"x-oss-meta-mode": "100600",
	}); err != nil {
		t.Fatal(err)
	}

	opts := options.Default()
	opts.Store = "mem"
	opts.StatCacheExpire = 1

	v := vfs.New(ms, opts)
	fs := fusefs.New(v, opts)

	mnt := t.TempDir()
	srv, err := fuse.NewServer(fs, mnt, &fuse.MountOptions{
		FsName:             "ossfs-go-test",
		DisableReadDirPlus: true,
		Name:               "ossfs-go",
		MaxBackground:      8,
	})
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	go srv.Serve()
	if err := srv.WaitMount(); err != nil {
		t.Fatalf("waitmount: %v", err)
	}
	defer func() {
		_ = srv.Unmount()
		srv.Wait()
	}()

	// give the kernel a moment
	time.Sleep(50 * time.Millisecond)

	got, err := os.ReadFile(filepath.Join(mnt, "hello.txt"))
	if err != nil {
		t.Fatalf("read hello.txt: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("content=%q", got)
	}

	st, err := os.Stat(filepath.Join(mnt, "hello.txt"))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if st.Size() != int64(len("hello world")) {
		t.Errorf("size=%d", st.Size())
	}

	entries, err := os.ReadDir(mnt)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	if !names["hello.txt"] || !names["dir"] {
		t.Fatalf("entries=%v", names)
	}

	sub, err := os.ReadFile(filepath.Join(mnt, "dir", "nested.txt"))
	if err != nil {
		t.Fatalf("read nested: %v", err)
	}
	if string(sub) != "nested" {
		t.Fatalf("nested content=%q", sub)
	}

	// Writes must fail until the write path lands.
	if err := os.WriteFile(filepath.Join(mnt, "new.txt"), []byte("x"), 0644); err == nil {
		t.Fatal("expected write to fail")
	}
}
