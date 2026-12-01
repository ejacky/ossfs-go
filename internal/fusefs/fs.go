// Package fusefs adapts the path based VFS to go-fuse's RawFileSystem.
//
// FUSE 3 requests carry inode numbers rather than paths, so this package keeps
// an inode -> path table (see inode.go) and does all real work through vfs.VFS.
// Only the read path is implemented so far; mutating callbacks return EROFS
// until the write path lands.
package fusefs

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"

	"ossfs-go/internal/meta"
	"ossfs-go/internal/options"
	"ossfs-go/internal/vfs"
)

// FuseFS is the FUSE filesystem implementation.
type FuseFS struct {
	fuse.RawFileSystem

	v      *vfs.VFS
	inodes *inodeTable
	opts   *options.Options
	srv    *fuse.Server

	mu      sync.Mutex
	handles map[uint64]*vfs.Handle
	nextFh  atomic.Uint64

	ttl time.Duration
}

// New creates the filesystem.
func New(v *vfs.VFS, opts *options.Options) *FuseFS {
	ttl := time.Second
	if opts.StatCacheExpire > 0 {
		ttl = time.Duration(opts.StatCacheExpire) * time.Second
	}
	return &FuseFS{
		RawFileSystem: fuse.NewDefaultRawFileSystem(),
		v:             v,
		inodes:        newInodeTable(),
		opts:          opts,
		handles:       map[uint64]*vfs.Handle{},
		ttl:           ttl,
	}
}

// String implements RawFileSystem.
func (f *FuseFS) String() string { return "ossfs-go" }

// Init implements RawFileSystem.
func (f *FuseFS) Init(srv *fuse.Server) { f.srv = srv }

// Server returns the FUSE server (used for unmounting from signal handlers).
func (f *FuseFS) Server() *fuse.Server { return f.srv }

// InodeCount exposes the inode table size (tests).
func (f *FuseFS) InodeCount() int { return f.inodes.Len() }

func (f *FuseFS) pathOf(ino uint64) (string, error) {
	p, ok := f.inodes.Path(ino)
	if !ok {
		return "", errStaleInode
	}
	return p, nil
}

var errStaleInode = errors.New("stale inode")

func statusOf(err error) fuse.Status {
	switch {
	case err == nil:
		return fuse.OK
	case errors.Is(err, vfs.ErrNotExist):
		return fuse.ENOENT
	case errors.Is(err, os.ErrPermission):
		return fuse.EACCES
	case errors.Is(err, errStaleInode):
		return fuse.ENOENT
	case errors.Is(err, context.Canceled):
		return fuse.EINTR
	default:
		return fuse.EIO
	}
}

// Lookup implements RawFileSystem.
func (f *FuseFS) Lookup(cancel <-chan struct{}, header *fuse.InHeader, name string, out *fuse.EntryOut) fuse.Status {
	parent, err := f.pathOf(header.NodeId)
	if err != nil {
		return statusOf(err)
	}
	p := path.Join(parent, name)
	m, err := f.v.Stat(context.Background(), p)
	if err != nil {
		return statusOf(err)
	}
	ino := f.inodes.Inode(p)
	out.NodeId = ino
	out.Generation = 1
	out.SetEntryTimeout(f.ttl)
	out.SetAttrTimeout(f.ttl)
	fillAttr(m, ino, &out.Attr)
	return fuse.OK
}

// Forget implements RawFileSystem.
func (f *FuseFS) Forget(nodeid, nlookup uint64) { f.inodes.Forget(nodeid, nlookup) }

// GetAttr implements RawFileSystem.
func (f *FuseFS) GetAttr(cancel <-chan struct{}, input *fuse.GetAttrIn, out *fuse.AttrOut) fuse.Status {
	p, err := f.pathOf(input.NodeId)
	if err != nil {
		return statusOf(err)
	}
	m, err := f.v.Stat(context.Background(), p)
	if err != nil {
		return statusOf(err)
	}
	out.SetTimeout(f.ttl)
	fillAttr(m, input.NodeId, &out.Attr)
	return fuse.OK
}

// Open implements RawFileSystem.
func (f *FuseFS) Open(cancel <-chan struct{}, input *fuse.OpenIn, out *fuse.OpenOut) fuse.Status {
	if input.Flags&(uint32(os.O_WRONLY)|uint32(os.O_RDWR)) != 0 {
		return fuse.EROFS
	}
	p, err := f.pathOf(input.NodeId)
	if err != nil {
		return statusOf(err)
	}
	h, err := f.v.Open(context.Background(), p, input.Flags)
	if err != nil {
		return statusOf(err)
	}
	fh := f.nextFh.Add(1)
	f.mu.Lock()
	f.handles[fh] = h
	f.mu.Unlock()
	out.Fh = fh
	out.OpenFlags = fuse.FOPEN_KEEP_CACHE
	return fuse.OK
}

// Read implements RawFileSystem.
func (f *FuseFS) Read(cancel <-chan struct{}, input *fuse.ReadIn, buf []byte) (fuse.ReadResult, fuse.Status) {
	f.mu.Lock()
	h, ok := f.handles[input.Fh]
	f.mu.Unlock()
	if !ok {
		return nil, fuse.EBADF
	}
	n, err := f.v.Read(context.Background(), h, buf, int64(input.Offset))
	if n == 0 && err != nil && !errors.Is(err, io.EOF) {
		return nil, statusOf(err)
	}
	return fuse.ReadResultData(buf[:n]), fuse.OK
}

// Release implements RawFileSystem.
func (f *FuseFS) Release(cancel <-chan struct{}, input *fuse.ReleaseIn) {
	f.mu.Lock()
	h := f.handles[input.Fh]
	delete(f.handles, input.Fh)
	f.mu.Unlock()
	if h != nil {
		f.v.Release(h)
	}
}

// OpenDir implements RawFileSystem.
func (f *FuseFS) OpenDir(cancel <-chan struct{}, input *fuse.OpenIn, out *fuse.OpenOut) fuse.Status {
	p, err := f.pathOf(input.NodeId)
	if err != nil {
		return statusOf(err)
	}
	m, err := f.v.Stat(context.Background(), p)
	if err != nil {
		return statusOf(err)
	}
	if !m.IsDir {
		return fuse.ENOTDIR
	}
	out.OpenFlags = fuse.FOPEN_KEEP_CACHE
	return fuse.OK
}

// ReadDir implements RawFileSystem.
func (f *FuseFS) ReadDir(cancel <-chan struct{}, input *fuse.ReadIn, out *fuse.DirEntryList) fuse.Status {
	p, err := f.pathOf(input.NodeId)
	if err != nil {
		return statusOf(err)
	}
	entries, err := f.v.Readdir(context.Background(), p)
	if err != nil {
		return statusOf(err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })

	start := int(input.Offset)
	for i := start; i < len(entries); i++ {
		e := entries[i]
		child := path.Join(p, e.Name)
		ino := f.inodes.Inode(child)
		mode := uint32(e.Meta.Mode & 0170000)
		if e.IsDir {
			mode = 0040000
		} else {
			mode = 0100000
		}
		if !out.AddDirEntry(fuse.DirEntry{Name: e.Name, Ino: ino, Mode: mode, Off: uint64(i + 1)}) {
			return fuse.OK
		}
	}
	return fuse.OK
}

// ReleaseDir implements RawFileSystem.
func (f *FuseFS) ReleaseDir(input *fuse.ReleaseIn) {}

// StatFs implements RawFileSystem.
func (f *FuseFS) StatFs(cancel <-chan struct{}, input *fuse.InHeader, out *fuse.StatfsOut) fuse.Status {
	blocks, bfree, bavail, files, ffree, bsize := f.v.StatFS()
	out.Blocks = blocks
	out.Bfree = bfree
	out.Bavail = bavail
	out.Files = files
	out.Ffree = ffree
	out.Bsize = bsize
	out.Frsize = bsize
	out.NameLen = 255
	return fuse.OK
}

// Access implements RawFileSystem.
func (f *FuseFS) Access(cancel <-chan struct{}, input *fuse.AccessIn) fuse.Status {
	p, err := f.pathOf(input.NodeId)
	if err != nil {
		return statusOf(err)
	}
	m, err := f.v.Stat(context.Background(), p)
	if err != nil {
		return statusOf(err)
	}
	mask := input.Mask
	if mask == 0 {
		return fuse.OK
	}
	perm := m.Mode & 0777
	want := uint32(0)
	if mask&fuse.R_OK != 0 {
		want |= 4
	}
	if mask&fuse.W_OK != 0 {
		want |= 2
	}
	if mask&fuse.X_OK != 0 {
		want |= 1
	}
	if perm&want == want {
		return fuse.OK
	}
	return fuse.EACCES
}

// Readlink implements RawFileSystem.
func (f *FuseFS) Readlink(cancel <-chan struct{}, header *fuse.InHeader) ([]byte, fuse.Status) {
	p, err := f.pathOf(header.NodeId)
	if err != nil {
		return nil, statusOf(err)
	}
	m, err := f.v.Stat(context.Background(), p)
	if err != nil {
		return nil, statusOf(err)
	}
	if m.Symlink == "" {
		return nil, fuse.EINVAL
	}
	return []byte(m.Symlink), fuse.OK
}

// fillAttr converts meta.Meta into a fuse.Attr.
func fillAttr(m *meta.Meta, ino uint64, out *fuse.Attr) {
	out.Ino = ino
	out.Size = uint64(m.Size)
	out.Blocks = uint64(m.Size/512 + 1)
	out.Mode = m.Mode
	if m.IsDir {
		out.Nlink = 2
	} else {
		out.Nlink = 1
	}
	out.Uid = m.UID
	out.Gid = m.GID
	out.Atime = uint64(m.Atime.Unix())
	out.Atimensec = uint32(m.Atime.Nanosecond())
	out.Mtime = uint64(m.Mtime.Unix())
	out.Mtimensec = uint32(m.Mtime.Nanosecond())
	out.Ctime = uint64(m.Ctime.Unix())
	out.Ctimensec = uint32(m.Ctime.Nanosecond())
	out.Blksize = 4096
}
