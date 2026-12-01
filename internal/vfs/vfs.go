// Package vfs implements the path based filesystem operations on top of an
// object store: stat, readdir, open/read/release. It is the Go counterpart of
// the object-facing part of ossfs' src/s3fs.cpp.
package vfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"ossfs-go/internal/meta"
	"ossfs-go/internal/options"
	"ossfs-go/internal/statcache"
	"ossfs-go/internal/store"
)

// ErrNotExist is returned for missing paths.
var ErrNotExist = store.ErrNotExist

// Entry is one directory entry.
type Entry struct {
	Name  string
	IsDir bool
	Meta  *meta.Meta
}

// Handle is an open file.
type Handle struct {
	path   string
	size   int64
	meta   *meta.Meta
	reader io.ReadCloser
	off    int64
	mu     sync.Mutex
}

// VFS implements filesystem operations.
type VFS struct {
	store store.Store
	cache *statcache.Cache
	opts  *options.Options

	uid, gid uint32
}

// New creates a VFS.
func New(st store.Store, opts *options.Options) *VFS {
	expire := time.Duration(opts.StatCacheExpire) * time.Second
	if opts.StatCacheExpire < 0 {
		expire = -1
	}
	return &VFS{
		store: st,
		cache: statcache.New(opts.StatCacheSize, expire, opts.StatCacheIntervalExpire),
		opts:  opts,
		uid:   uint32(os.Geteuid()),
		gid:   uint32(os.Getegid()),
	}
}

// Store exposes the backend (tests).
func (v *VFS) Store() store.Store { return v.store }

// Cache exposes the attribute cache (tests).
func (v *VFS) Cache() *statcache.Cache { return v.cache }

// Clean normalises a FUSE path.
func Clean(p string) string {
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cp := path.Clean(p)
	if cp == "." {
		return "/"
	}
	return cp
}

// key returns the object key for a cleaned path.
func (v *VFS) key(p string) string { return v.opts.ObjectKey(p) }

// Stat returns attributes for p, using the cache when possible.
func (v *VFS) Stat(ctx context.Context, p string) (*meta.Meta, error) {
	p = Clean(p)
	if p == "/" {
		m := &meta.Meta{Mode: 0040000 | 0755, IsDir: true, Size: 0}
		m.Mtime = time.Now()
		return m, nil
	}

	if e, ok := v.cache.Get(p, true); ok {
		if e.NoObject {
			return nil, ErrNotExist
		}
		// A listing-derived entry only knows size/mtime. Unless readdir
		// optimize is on, re-HEAD to get the real metadata (ossfs marks
		// these entries "isfake" for the same reason).
		if !e.Fake || v.opts.ReaddirOptimize {
			return e.Meta, nil
		}
	}

	key := v.key(p)
	h, err := v.store.Head(ctx, key)
	switch {
	case err == nil:
		m, err := meta.FromHeaders(h, key, meta.ParseOptions{
			Prefix:     v.opts.MetaPrefix,
			DefaultUID: v.uid,
			DefaultGID: v.gid,
		})
		if err != nil {
			return nil, err
		}
		v.cache.Put(p, &statcache.Entry{Meta: m, ETag: m.ETag, Fetched: time.Now()})
		return m, nil
	case errors.Is(err, store.ErrNotExist):
		// Not an object; maybe a directory built from key prefix.
		if isDir, err := v.isDir(ctx, p); err != nil {
			return nil, err
		} else if isDir {
			m := dirMeta()
			v.cache.Put(p, &statcache.Entry{Meta: m, Fetched: time.Now()})
			return m, nil
		}
		v.cache.MarkNoObject(p)
		return nil, ErrNotExist
	default:
		return nil, err
	}
}

func dirMeta() *meta.Meta {
	m := &meta.Meta{Mode: 0040000 | 0750, IsDir: true, Mtime: time.Now(), Ctime: time.Now(), Atime: time.Now()}
	return m
}

// isDir reports whether any object exists under p/.
func (v *VFS) isDir(ctx context.Context, p string) (bool, error) {
	prefix := v.key(p)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	res, err := v.store.List(ctx, store.ListRequest{Prefix: prefix, Delimiter: "/", MaxKeys: 1})
	if err != nil {
		return false, err
	}
	return len(res.Objects) > 0 || len(res.CommonPrefixes) > 0, nil
}

// Readdir lists directory p.
func (v *VFS) Readdir(ctx context.Context, p string) ([]Entry, error) {
	p = Clean(p)
	prefix := v.key(p)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	var out []Entry
	token := ""
	for {
		res, err := v.store.List(ctx, store.ListRequest{
			Prefix:            prefix,
			Delimiter:         "/",
			ContinuationToken: token,
			MaxKeys:           1000,
		})
		if err != nil {
			return nil, err
		}
		for _, cp := range res.CommonPrefixes {
			name := strings.TrimSuffix(cp[len(prefix):], "/")
			if name == "" {
				continue
			}
			out = append(out, Entry{Name: name, IsDir: true, Meta: dirMeta()})
		}
		for _, o := range res.Objects {
			name := o.Key[len(prefix):]
			if name == "" || strings.HasSuffix(name, "/") {
				// directory placeholder object
				if name != "" {
					out = append(out, Entry{Name: strings.TrimSuffix(name, "/"), IsDir: true, Meta: dirMeta()})
				}
				continue
			}
			m := &meta.Meta{
				Size:   o.Size,
				Mode:   0100640,
				UID:    v.uid,
				GID:    v.gid,
				Mtime:  o.LastModified,
				Ctime:  o.LastModified,
				Atime:  o.LastModified,
				ETag:   o.ETag,
				Xattrs: map[string][]byte{},
			}
			// Fill the attribute cache with this "fake" (listing derived)
			// entry; a later stat still goes to HEAD unless the cache is
			// configured to trust listings.
			v.cache.Put(path.Join(p, name), &statcache.Entry{Meta: m, ETag: o.ETag, Fake: true, Fetched: time.Now()})
			out = append(out, Entry{Name: name, Meta: m})
		}
		if !res.Truncated || res.Next == "" {
			break
		}
		token = res.Next
	}
	return out, nil
}

// Open opens p for reading. Write flags are rejected until the write path lands.
func (v *VFS) Open(ctx context.Context, p string, flags uint32) (*Handle, error) {
	p = Clean(p)
	if flags&(uint32(os.O_WRONLY)|uint32(os.O_RDWR)) != 0 {
		return nil, os.ErrPermission
	}
	m, err := v.Stat(ctx, p)
	if err != nil {
		return nil, err
	}
	if m.IsDir {
		return nil, fmt.Errorf("%s is a directory", p)
	}
	return &Handle{path: p, size: m.Size, meta: m}, nil
}

// Read reads up to len(buf) bytes at off.
func (v *VFS) Read(ctx context.Context, h *Handle, buf []byte, off int64) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if off >= h.size {
		return 0, io.EOF
	}
	want := int64(len(buf))
	if off+want > h.size {
		want = h.size - off
	}
	rc, err := v.store.Get(ctx, v.key(h.path), off, want)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	n, err := io.ReadFull(rc, buf[:want])
	if err == io.ErrUnexpectedEOF || err == io.EOF {
		return n, io.EOF
	}
	return n, err
}

// Release closes a handle.
func (v *VFS) Release(h *Handle) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reader != nil {
		_ = h.reader.Close()
		h.reader = nil
	}
}

// StatFS returns fake filesystem statistics (object stores have no capacity).
func (v *VFS) StatFS() (blocks, bfree, bavail, files, ffree uint64, bsize uint32) {
	const tb = 1 << 40
	bsize = 4096
	blocks = tb / uint64(bsize)
	bfree = blocks / 2
	bavail = bfree
	files = 1 << 32
	ffree = files / 2
	return
}
