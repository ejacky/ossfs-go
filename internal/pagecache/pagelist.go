// Package pagecache implements the dirty-range tracking used by the write path.
//
// A PageList is a sorted, gap-free list of pages covering [0, Size). Each page
// records whether its data has been loaded into the local cache file and whether
// it has been modified since. This is a Go port of src/fdcache_page.cpp.
package pagecache

import "sort"

// Page is one range of the file.
type Page struct {
	Off      int64
	Size     int64
	Loaded   bool
	Modified bool
}

// PageList tracks which parts of a file are resident and dirty.
type PageList struct {
	pages []Page
	size  int64
}

// New returns a PageList covering [0, size) with the given initial state.
func New(size int64, loaded bool) *PageList {
	p := &PageList{size: size}
	if size > 0 {
		p.pages = []Page{{Off: 0, Size: size, Loaded: loaded}}
	}
	return p
}

// Size returns the file size tracked by the list.
func (p *PageList) Size() int64 { return p.size }

// Resize changes the tracked size. Growing adds unloaded pages; shrinking drops
// modified information beyond the new end (the caller is expected to have
// flushed what it needs).
func (p *PageList) Resize(size int64) {
	if size == p.size {
		return
	}
	if size <= 0 {
		p.pages = nil
		p.size = 0
		return
	}
	if size > p.size {
		p.pages = append(p.pages, Page{Off: p.size, Size: size - p.size})
		p.size = size
		p.compress()
		return
	}
	// shrink
	var out []Page
	for _, pg := range p.pages {
		if pg.Off >= size {
			break
		}
		if pg.Off+pg.Size > size {
			pg.Size = size - pg.Off
		}
		out = append(out, pg)
	}
	p.pages = out
	p.size = size
	p.compress()
}

// Pages returns a copy of the page list.
func (p *PageList) Pages() []Page {
	out := make([]Page, len(p.pages))
	copy(out, p.pages)
	return out
}

// MarkLoaded marks [off, off+size) as resident, keeping the dirty bit.
func (p *PageList) MarkLoaded(off, size int64) {
	p.apply(off, size, func(pg Page) Page { pg.Loaded = true; return pg })
}

// MarkModified marks [off, off+size) as resident and dirty.
func (p *PageList) MarkModified(off, size int64) {
	p.apply(off, size, func(pg Page) Page { pg.Loaded, pg.Modified = true, true; return pg })
}

// MarkUnloaded drops residency and dirtiness for [off, off+size).
func (p *PageList) MarkUnloaded(off, size int64) {
	p.apply(off, size, func(pg Page) Page { pg.Loaded, pg.Modified = false, false; return pg })
}

// apply rewrites the overlapping pages with fn and merges neighbours.
func (p *PageList) apply(off, size int64, fn func(Page) Page) {
	if size <= 0 || p.size == 0 {
		return
	}
	if off < 0 {
		off = 0
	}
	end := off + size
	if end > p.size {
		end = p.size
	}
	if off >= end {
		return
	}

	out := make([]Page, 0, len(p.pages)+2)
	for _, pg := range p.pages {
		pgEnd := pg.Off + pg.Size
		if pgEnd <= off || pg.Off >= end {
			out = append(out, pg)
			continue
		}
		if pg.Off < off {
			out = append(out, Page{Off: pg.Off, Size: off - pg.Off, Loaded: pg.Loaded, Modified: pg.Modified})
		}
		ovStart, ovEnd := max64(pg.Off, off), min64(pgEnd, end)
		mid := fn(Page{Off: ovStart, Size: ovEnd - ovStart, Loaded: pg.Loaded, Modified: pg.Modified})
		out = append(out, mid)
		if pgEnd > end {
			out = append(out, Page{Off: end, Size: pgEnd - end, Loaded: pg.Loaded, Modified: pg.Modified})
		}
	}
	p.pages = out
	p.compress()
}

// compress merges adjacent pages in the same state.
func (p *PageList) compress() {
	if len(p.pages) < 2 {
		return
	}
	out := p.pages[:1]
	for _, pg := range p.pages[1:] {
		last := &out[len(out)-1]
		if last.Loaded == pg.Loaded && last.Modified == pg.Modified {
			last.Size += pg.Size
			continue
		}
		out = append(out, pg)
	}
	p.pages = out
}

// IsLoaded reports whether [off, off+size) is fully resident. size<=0 checks
// to the end of the file.
func (p *PageList) IsLoaded(off, size int64) bool {
	if size <= 0 {
		size = p.size - off
	}
	if off < 0 || size <= 0 || off+size > p.size {
		return false
	}
	end := off + size
	for _, pg := range p.pages {
		pgEnd := pg.Off + pg.Size
		if pgEnd <= off || pg.Off >= end {
			continue
		}
		if !pg.Loaded {
			return false
		}
	}
	return true
}

// IsModified reports whether any part of the file is dirty.
func (p *PageList) IsModified() bool {
	for _, pg := range p.pages {
		if pg.Modified {
			return true
		}
	}
	return false
}

// BytesModified returns the number of dirty bytes.
func (p *PageList) BytesModified() int64 {
	var n int64
	for _, pg := range p.pages {
		if pg.Modified {
			n += pg.Size
		}
	}
	return n
}

// ClearModified marks everything clean.
func (p *PageList) ClearModified() {
	for i := range p.pages {
		p.pages[i].Modified = false
	}
	p.compress()
}

// ModifiedRanges returns the dirty ranges in file order.
func (p *PageList) ModifiedRanges() []Page {
	var out []Page
	for _, pg := range p.pages {
		if pg.Modified {
			out = append(out, pg)
		}
	}
	return out
}

// Unloaded returns the ranges that still need to be read from the backend.
func (p *PageList) Unloaded() []Page {
	var out []Page
	for _, pg := range p.pages {
		if !pg.Loaded {
			out = append(out, pg)
		}
	}
	return out
}

// UnloadedSize returns the number of bytes not yet resident.
func (p *PageList) UnloadedSize() int64 {
	var n int64
	for _, pg := range p.pages {
		if !pg.Loaded {
			n += pg.Size
		}
	}
	return n
}

// FindUnloaded returns the first unloaded range intersecting [off, off+size).
func (p *PageList) FindUnloaded(off, size int64) (Page, bool) {
	end := off + size
	if size <= 0 {
		end = p.size
	}
	for _, pg := range p.pages {
		if pg.Loaded {
			continue
		}
		s, e := max64(pg.Off, off), min64(pg.Off+pg.Size, end)
		if s < e {
			return Page{Off: s, Size: e - s}, true
		}
	}
	return Page{}, false
}

// SortPages sorts pages by offset (helpers for callers building ranges).
func SortPages(pages []Page) {
	sort.Slice(pages, func(i, j int) bool { return pages[i].Off < pages[j].Off })
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
