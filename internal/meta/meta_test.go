package meta

import (
	"net/http"
	"testing"
	"time"
)

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

func TestFromHeadersFile(t *testing.T) {
	h := hdr(
		"Content-Length", "1234",
		"Last-Modified", "Tue, 01 Dec 2026 10:00:00 GMT",
		"ETag", `"abc"`,
		"x-oss-meta-mtime", "1700000000.123456789",
		"x-oss-meta-ctime", "1700000001",
		"x-oss-meta-atime", "1700000002",
		"x-oss-meta-uid", "1000",
		"x-oss-meta-gid", "1000",
		"x-oss-meta-mode", "100644",
	)
	m, err := FromHeaders(h, "a.txt", ParseOptions{Prefix: "x-oss-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Size != 1234 || m.IsDir {
		t.Fatalf("size=%d isdir=%v", m.Size, m.IsDir)
	}
	if m.Mode != 0100644 {
		t.Errorf("mode=%o", m.Mode)
	}
	if m.UID != 1000 || m.GID != 1000 {
		t.Errorf("uid/gid=%d/%d", m.UID, m.GID)
	}
	if got := m.Mtime.Unix(); got != 1700000000 {
		t.Errorf("mtime=%d", got)
	}
	if got := m.Mtime.Nanosecond(); got != 123456789 {
		t.Errorf("mtime nsec=%d", got)
	}
	if m.ETag != "abc" {
		t.Errorf("etag=%q", m.ETag)
	}
}

func TestFromHeadersDefaults(t *testing.T) {
	// Object created by another tool: no mode header, no trailing slash.
	m, err := FromHeaders(hdr("Content-Length", "10"), "file.bin", ParseOptions{Prefix: "x-oss-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Mode != 0100640 {
		t.Errorf("default file mode=%o, want 100640", m.Mode)
	}
	// Directory placeholder.
	m, err = FromHeaders(hdr("Content-Length", "0"), "dir/", ParseOptions{Prefix: "x-oss-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsDir || m.Mode != 0040750 {
		t.Errorf("dir mode=%o isdir=%v, want 40750 true", m.Mode, m.IsDir)
	}
}

func TestFromHeadersSymlink(t *testing.T) {
	m, err := FromHeaders(hdr(
		"Content-Length", "0",
		"x-oss-meta-symlink-target", "/target/path",
	), "link", ParseOptions{Prefix: "x-oss-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Symlink != "/target/path" {
		t.Fatalf("symlink=%q", m.Symlink)
	}
	if m.Mode&0170000 != 0120000 {
		t.Errorf("mode=%o, want symlink type", m.Mode)
	}
}

func TestFromHeadersAmazonPrefix(t *testing.T) {
	m, err := FromHeaders(hdr(
		"Content-Length", "3",
		"x-amz-meta-mode", "100600",
		"x-amz-meta-mtime", "1700000000",
	), "k", ParseOptions{Prefix: "x-amz-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Mode != 0100600 {
		t.Errorf("mode=%o", m.Mode)
	}
}

func TestXattrRoundtrip(t *testing.T) {
	xs := map[string][]byte{
		"user.one": []byte("hello"),
		"user.two": {0x00, 0x01, 0xff},
	}
	enc := EncodeXattrs(xs)
	got, err := DecodeXattrs(enc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got["user.one"]) != "hello" || len(got["user.two"]) != 3 {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
}

func TestHeadersRoundtrip(t *testing.T) {
	m := &Meta{
		Size:    1,
		Mode:    0100644,
		UID:     0,
		GID:     0,
		Mtime:   time.Unix(1700000000, 0),
		Ctime:   time.Unix(1700000001, 0),
		Atime:   time.Unix(1700000002, 0),
		Symlink: "/x",
		Xattrs:  map[string][]byte{"user.a": []byte("b")},
	}
	h := m.Headers("x-oss-meta-")
	m2, err := FromHeaders(http.Header{
		"Content-Length":            {"1"},
		"X-Oss-Meta-Mtime":          {h["x-oss-meta-mtime"]},
		"X-Oss-Meta-Ctime":          {h["x-oss-meta-ctime"]},
		"X-Oss-Meta-Atime":          {h["x-oss-meta-atime"]},
		"X-Oss-Meta-Uid":            {h["x-oss-meta-uid"]},
		"X-Oss-Meta-Gid":            {h["x-oss-meta-gid"]},
		"X-Oss-Meta-Mode":           {h["x-oss-meta-mode"]},
		"X-Oss-Meta-Symlink-Target": {h["x-oss-meta-symlink-target"]},
		"X-Oss-Meta-Xattr":          {h["x-oss-meta-xattr"]},
	}, "k", ParseOptions{Prefix: "x-oss-meta-"})
	if err != nil {
		t.Fatal(err)
	}
	if m2.Mode != m.Mode || m2.Symlink != m.Symlink || string(m2.Xattrs["user.a"]) != "b" {
		t.Fatalf("roundtrip mismatch: %+v", m2)
	}
}
