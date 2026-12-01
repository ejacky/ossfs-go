package util

import "testing"

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"0":    0,
		"1024": 1024,
		"10M":  10 << 20,
		"10m":  10 << 20,
		"1GB":  1 << 30,
		"2T":   2 << 40,
		"512K": 512 << 10,
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil {
			t.Fatalf("ParseSize(%q): %v", in, err)
		}
		if got != want {
			t.Errorf("ParseSize(%q) = %d, want %d", in, got, want)
		}
	}
	if _, err := ParseSize("abc"); err == nil {
		t.Error("expected error for abc")
	}
	if _, err := ParseSize("-1M"); err == nil {
		t.Error("expected error for negative size")
	}
}

func TestFormatSize(t *testing.T) {
	if got := FormatSize(1536); got != "1.5K" {
		t.Errorf("got %q", got)
	}
}
