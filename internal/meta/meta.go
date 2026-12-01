// Package meta maps OSS object headers to POSIX attributes, mirroring ossfs
// 1.x (src/metaheader.cpp). Objects carry their POSIX metadata in
// x-oss-meta-* headers, so a bucket written by ossfs is readable by this
// implementation and vice versa.
package meta

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"ossfs-go/internal/util"
)

// Meta is the POSIX view of one object.
type Meta struct {
	Size    int64
	Mode    uint32 // includes the S_IF* type bits
	UID     uint32
	GID     uint32
	Mtime   time.Time
	Ctime   time.Time
	Atime   time.Time
	ETag    string
	CRC64   string
	Symlink string            // target, empty for regular files
	Xattrs  map[string][]byte // extended attributes
	IsDir   bool
}

// ParseOptions controls header decoding.
type ParseOptions struct {
	// Prefix is the object header prefix: "x-oss-meta-" on OSS,
	// "x-amz-meta-" on S3 emulators.
	Prefix string
	// DefaultUID/DefaultGID are used when the object carries no uid/gid
	// (ossfs falls back to the mounting process' ids).
	DefaultUID uint32
	DefaultGID uint32
	// Now is the clock used when a required timestamp header is missing.
	Now time.Time
}

// FromHeaders decodes an object's headers. key is the object key; a trailing
// '/' marks a directory placeholder.
func FromHeaders(h http.Header, key string, o ParseOptions) (*Meta, error) {
	if o.Prefix == "" {
		o.Prefix = "x-oss-meta-"
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	m := &Meta{
		UID:    o.DefaultUID,
		GID:    o.DefaultGID,
		Xattrs: map[string][]byte{},
	}

	if v := h.Get("Content-Length"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("bad Content-Length %q: %w", v, err)
		}
		m.Size = n
	}
	m.ETag = strings.Trim(h.Get("ETag"), "\"")
	m.CRC64 = h.Get("x-oss-hash-crc64ecma")

	lastModified := o.Now
	if v := h.Get("Last-Modified"); v != "" {
		if t, err := http.ParseTime(v); err == nil {
			lastModified = t
		}
	}

	mode, isS3sync := decodeRawMode(h, o.Prefix, key)
	if u := h.Get(o.Prefix + "uid"); u != "" {
		m.UID = parseUint(u, o.DefaultUID)
	}
	if g := h.Get(o.Prefix + "gid"); g != "" {
		m.GID = parseUint(g, o.DefaultGID)
	}

	if target := h.Get(o.Prefix + "symlink-target"); target != "" {
		m.Symlink = target
		if mode&typeMask == 0 {
			mode = modeSymlink | 0777
		}
	}

	if mode&typeMask == 0 {
		if isS3sync {
			// s3sync stores permissions only; treat as regular file.
			mode |= modeRegular
		} else if isDirKey(key, h) {
			mode |= modeDir
		} else {
			mode |= modeRegular
		}
	}
	m.Mode = mode
	m.IsDir = mode&typeMask == modeDir

	m.Mtime = getTime(h, o.Prefix+"mtime", lastModified)
	m.Ctime = getTime(h, o.Prefix+"ctime", lastModified)
	m.Atime = getTime(h, o.Prefix+"atime", lastModified)

	if raw := h.Get(o.Prefix + "xattr"); raw != "" {
		xs, err := DecodeXattrs(raw)
		if err != nil {
			return nil, err
		}
		m.Xattrs = xs
	}
	return m, nil
}

const (
	typeMask    = 0170000
	modeDir     = 0040000
	modeRegular = 0100000
	modeSymlink = 0120000
)

func decodeRawMode(h http.Header, prefix, key string) (uint32, bool) {
	if v := h.Get(prefix + "mode"); v != "" {
		n, err := strconv.ParseUint(strings.TrimSpace(v), 8, 32)
		if err == nil {
			return uint32(n), false
		}
	}
	if v := h.Get(prefix + "permissions"); v != "" { // s3sync
		n, err := strconv.ParseUint(strings.TrimSpace(v), 8, 32)
		if err == nil {
			return uint32(n), true
		}
	}
	if v := h.Get(prefix + "goog-reserved-posix-mode"); v != "" { // GCS
		n, err := strconv.ParseUint(strings.TrimSpace(v), 8, 32)
		if err == nil {
			return uint32(n), false
		}
	}
	if strings.HasSuffix(key, "/") {
		return 0750, false
	}
	return 0640, false
}

// isDirKey decides whether an object key denotes a directory placeholder.
func isDirKey(key string, h http.Header) bool {
	if strings.HasSuffix(key, "/") {
		ct := h.Get("Content-Type")
		if i := strings.IndexByte(ct, ';'); i >= 0 {
			ct = ct[:i]
		}
		switch strings.TrimSpace(ct) {
		case "application/x-directory", "httpd/unix-directory":
			return true
		case "", "binary/octet-stream", "application/octet-stream":
			return true
		}
		return false
	}
	return false
}

func getTime(h http.Header, header string, fallback time.Time) time.Time {
	v := h.Get(header)
	if v == "" {
		return fallback
	}
	sec, nsec := parseTimespec(v)
	if sec <= 0 {
		return fallback
	}
	return time.Unix(sec, nsec)
}

// parseTimespec parses "1700000000.123456789" the way ossfs does: the integer
// part is seconds and the fractional digits are nanoseconds (truncated).
func parseTimespec(s string) (int64, int64) {
	ish, fsh, ok := strings.Cut(strings.TrimSpace(s), ".")
	sec, err := strconv.ParseInt(ish, 10, 64)
	if err != nil {
		return 0, 0
	}
	if !ok || fsh == "" {
		return sec, 0
	}
	// ns digits: "1" -> 100ms, "123456789" -> 123456789ns
	if len(fsh) > 9 {
		fsh = fsh[:9]
	}
	for len(fsh) < 9 {
		fsh += "0"
	}
	nsec, err := strconv.ParseInt(fsh, 10, 64)
	if err != nil {
		return sec, 0
	}
	return sec, nsec
}

func parseUint(s string, def uint32) uint32 {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 0, 32)
	if err != nil {
		return def
	}
	return uint32(n)
}

// Headers renders the POSIX metadata as object headers (without the request
// specific headers such as Content-Type).
func (m *Meta) Headers(prefix string) map[string]string {
	if prefix == "" {
		prefix = "x-oss-meta-"
	}
	out := map[string]string{
		prefix + "uid":   strconv.FormatUint(uint64(m.UID), 10),
		prefix + "gid":   strconv.FormatUint(uint64(m.GID), 10),
		prefix + "mode":  strconv.FormatUint(uint64(m.Mode), 8),
		prefix + "mtime": strconv.FormatInt(m.Mtime.Unix(), 10),
		prefix + "ctime": strconv.FormatInt(m.Ctime.Unix(), 10),
		prefix + "atime": strconv.FormatInt(m.Atime.Unix(), 10),
	}
	if m.Symlink != "" {
		out[prefix+"symlink-target"] = m.Symlink
	}
	if len(m.Xattrs) > 0 {
		out[prefix+"xattr"] = EncodeXattrs(m.Xattrs)
	}
	return out
}

// FormatMode renders an octal mode for logs.
func FormatMode(mode uint32) string {
	return fmt.Sprintf("%04o", mode&07777)
}

// DirKey normalises a FUSE path into an object key directory prefix.
func DirKey(p string) string {
	return path.Clean("/"+p) + "/"
}

// EncodeXattrs renders xattrs the ossfs way: a URL encoded JSON object whose
// values are base64.
func EncodeXattrs(xs map[string][]byte) string {
	enc := make(map[string]string, len(xs))
	for k, v := range xs {
		enc[k] = util.Base64Std(v)
	}
	// Keys must be sorted for a stable header value.
	keys := make([]string, 0, len(enc))
	for k := range enc {
		keys = append(keys, k)
	}
	sortStrings(keys)

	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(k))
		b.WriteByte(':')
		b.WriteString(strconv.Quote(enc[k]))
	}
	b.WriteByte('}')
	return util.URLEncode(b.String())
}

// DecodeXattrs is the inverse of EncodeXattrs.
func DecodeXattrs(s string) (map[string][]byte, error) {
	raw, err := util.URLDecode(s)
	if err != nil {
		return nil, fmt.Errorf("decode xattr header: %w", err)
	}
	var enc map[string]string
	if err := json.Unmarshal([]byte(raw), &enc); err != nil {
		return nil, fmt.Errorf("parse xattr json: %w", err)
	}
	out := make(map[string][]byte, len(enc))
	for k, v := range enc {
		dec, err := util.Base64StdDecode(v)
		if err != nil {
			return nil, fmt.Errorf("decode xattr %q: %w", k, err)
		}
		out[k] = dec
	}
	return out, nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
