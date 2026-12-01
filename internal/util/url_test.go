package util

import "testing"

func TestURLEncodeDecode(t *testing.T) {
	cases := []string{
		"plain",
		"/a/b/c.txt",
		"中文 file.txt",
		`{"xattr-1":"dmFsdWU="}`,
		"a+b c%",
	}
	for _, in := range cases {
		enc := URLEncode(in)
		got, err := URLDecode(enc)
		if err != nil {
			t.Fatalf("decode(%q): %v", enc, err)
		}
		if got != in {
			t.Errorf("roundtrip %q -> %q -> %q", in, enc, got)
		}
	}
}

func TestURLEncodeKeepsSlash(t *testing.T) {
	if got := URLEncode("a/b c"); got != "a/b%20c" {
		t.Errorf("got %q", got)
	}
	if got := URLEncode(`{"k":"v"}`); got != "%7B%22k%22%3A%22v%22%7D" {
		t.Errorf("got %q", got)
	}
}

func TestURLDecodeBadEscape(t *testing.T) {
	if _, err := URLDecode("%zz"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := URLDecode("%4"); err == nil {
		t.Fatal("expected truncated escape error")
	}
}
