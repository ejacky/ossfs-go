package fusefs

import (
	"sync"
)

// inodeTable maps FUSE node ids to paths.
//
// ossfs 1.x is path based (FUSE 2 style), while go-fuse speaks the inode based
// protocol. The table restores path semantics: every inode carries its path and
// the kernel's nodeid is a handle onto it. Renaming rewrites the affected paths.
type inodeTable struct {
	mu     sync.RWMutex
	pathOf map[uint64]string
	inoOf  map[string]uint64
	refs   map[uint64]uint32
	next   uint64
}

const rootInode uint64 = 1

func newInodeTable() *inodeTable {
	return &inodeTable{
		pathOf: map[uint64]string{rootInode: "/"},
		inoOf:  map[string]uint64{"/": rootInode},
		refs:   map[uint64]uint32{rootInode: 1},
		next:   rootInode + 1,
	}
}

// Inode returns the node id for path, allocating one if needed.
func (t *inodeTable) Inode(path string) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ino, ok := t.inoOf[path]; ok {
		return ino
	}
	ino := t.next
	t.next++
	t.pathOf[ino] = path
	t.inoOf[path] = ino
	t.refs[ino] = 1
	return ino
}

// Path returns the path of ino.
func (t *inodeTable) Path(ino uint64) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	p, ok := t.pathOf[ino]
	return p, ok
}

// Forget drops one kernel reference.
func (t *inodeTable) Forget(ino uint64, n uint64) {
	if ino == rootInode {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	refs, ok := t.refs[ino]
	if !ok {
		return
	}
	if uint64(refs) <= n {
		delete(t.refs, ino)
		if p, ok := t.pathOf[ino]; ok {
			delete(t.inoOf, p)
		}
		delete(t.pathOf, ino)
		return
	}
	t.refs[ino] = refs - uint32(n)
}

// Rename moves the paths of ino and all its descendants from oldPath to
// newPath.
func (t *inodeTable) Rename(oldPath, newPath string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for ino, p := range t.pathOf {
		if p == oldPath {
			delete(t.inoOf, p)
			delete(t.pathOf, ino)
			t.pathOf[ino] = newPath
			t.inoOf[newPath] = ino
			continue
		}
		if len(p) > len(oldPath) && p[:len(oldPath)] == oldPath && p[len(oldPath)] == '/' {
			np := newPath + p[len(oldPath):]
			delete(t.inoOf, p)
			t.pathOf[ino] = np
			t.inoOf[np] = ino
		}
	}
}

// Drop removes path from the table (after unlink).
func (t *inodeTable) Drop(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ino, ok := t.inoOf[path]; ok {
		delete(t.inoOf, path)
		delete(t.pathOf, ino)
		delete(t.refs, ino)
	}
}

// Len returns the number of tracked inodes.
func (t *inodeTable) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.pathOf)
}
