package util

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// URLEncode encodes s the way ossfs does for object keys and metadata values:
// everything except unreserved characters (A-Z a-z 0-9 - _ . ~) is percent
// encoded with upper case hex digits. '/' is kept as-is because object keys are
// path-like.
func URLEncode(s string) string {
	const upperhex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~', c == '/':
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(upperhex[c>>4])
			b.WriteByte(upperhex[c&0x0f])
		}
	}
	return b.String()
}

// URLDecode is the inverse of URLEncode. Unlike net/url.QueryUnescape it keeps
// '+' as a literal plus, which is what object keys need.
func URLDecode(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("truncated escape in %q", s)
		}
		v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", fmt.Errorf("bad escape %q: %w", s[i:i+3], err)
		}
		b.WriteByte(byte(v))
		i += 2
	}
	return b.String(), nil
}

// PathEscape percent-encodes an object key for use in a URL path, keeping '/'.
func PathEscape(key string) string {
	sp := strings.Split(key, "/")
	for i, p := range sp {
		sp[i] = url.PathEscape(p)
	}
	return strings.Join(sp, "/")
}

// MD5Hex returns the lower case hex md5 of b.
func MD5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

// Base64Std encodes b with the standard base64 alphabet.
func Base64Std(b []byte) string {
	return base64Std.EncodeToString(b)
}

// Base64StdDecode decodes a standard base64 string.
func Base64StdDecode(s string) ([]byte, error) {
	return base64Std.DecodeString(s)
}
