package pagecache

import (
	"reflect"
	"testing"
)

func states(p *PageList) []Page {
	out := []Page{}
	for _, pg := range p.Pages() {
		out = append(out, Page{Off: pg.Off, Size: pg.Size, Loaded: pg.Loaded, Modified: pg.Modified})
	}
	return out
}

func TestNewAndUnloaded(t *testing.T) {
	p := New(100, false)
	if p.Size() != 100 || p.IsLoaded(0, 0) || p.UnloadedSize() != 100 {
		t.Fatalf("unexpected initial state: %+v", states(p))
	}
	if len(p.Pages()) != 1 {
		t.Fatalf("pages=%v", states(p))
	}
}

func TestMarkModifiedSplitsAndMerges(t *testing.T) {
	p := New(100, true)
	p.MarkModified(10, 20)
	want := []Page{
		{Off: 0, Size: 10, Loaded: true},
		{Off: 10, Size: 20, Loaded: true, Modified: true},
		{Off: 30, Size: 70, Loaded: true},
	}
	if got := states(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	// Extend the dirty range to the left and to the right; must merge.
	p.MarkModified(5, 5)
	p.MarkModified(30, 10)
	want = []Page{
		{Off: 0, Size: 5, Loaded: true},
		{Off: 5, Size: 35, Loaded: true, Modified: true},
		{Off: 40, Size: 60, Loaded: true},
	}
	if got := states(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestMarkLoadedKeepsModified(t *testing.T) {
	p := New(100, false)
	p.MarkModified(10, 10)
	p.MarkLoaded(0, 50)
	if !p.IsLoaded(0, 50) {
		t.Fatal("expected loaded")
	}
	if p.BytesModified() != 10 {
		t.Fatalf("modified=%d", p.BytesModified())
	}
}

func TestClearModified(t *testing.T) {
	p := New(100, true)
	p.MarkModified(0, 100)
	p.ClearModified()
	if p.IsModified() || p.BytesModified() != 0 {
		t.Fatal("expected clean")
	}
	if len(p.Pages()) != 1 || !p.Pages()[0].Loaded {
		t.Fatalf("pages not merged: %+v", states(p))
	}
}

func TestResizeGrowShrink(t *testing.T) {
	p := New(100, true)
	p.MarkModified(90, 10)
	p.Resize(200)
	if p.Size() != 200 || p.UnloadedSize() != 100 {
		t.Fatalf("grow: size=%d unloaded=%d", p.Size(), p.UnloadedSize())
	}
	p.MarkModified(150, 50)
	p.Resize(120)
	if p.Size() != 120 {
		t.Fatalf("size=%d", p.Size())
	}
	for _, pg := range p.Pages() {
		if pg.Off+pg.Size > 120 {
			t.Fatalf("page beyond size: %+v", pg)
		}
	}
	if p.BytesModified() != 10 {
		t.Fatalf("modified after shrink=%d", p.BytesModified())
	}
}

func TestFindUnloaded(t *testing.T) {
	p := New(100, false)
	p.MarkLoaded(20, 30)
	got, ok := p.FindUnloaded(0, 100)
	if !ok || got.Off != 0 || got.Size != 20 {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
	got, ok = p.FindUnloaded(25, 10)
	if ok {
		t.Fatalf("expected no unloaded range inside loaded region, got %+v", got)
	}
	got, ok = p.FindUnloaded(40, 20)
	if !ok || got.Off != 50 || got.Size != 10 {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestMarkUnloaded(t *testing.T) {
	p := New(100, true)
	p.MarkModified(0, 50)
	p.MarkUnloaded(10, 10)
	if p.IsLoaded(10, 10) {
		t.Fatal("expected unloaded")
	}
	if p.UnloadedSize() != 10 {
		t.Fatalf("unloaded=%d", p.UnloadedSize())
	}
}
