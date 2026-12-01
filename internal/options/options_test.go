package options

import (
	"errors"
	"testing"
)

// TestParseV1CommandLine mirrors the invocation the ossfs 1.x integration tests
// use, plus the options they rely on.
func TestParseV1CommandLine(t *testing.T) {
	args := []string{
		"bucket:/data", "/mnt/ossfs",
		"-o", "url=https://oss-cn-hangzhou.aliyuncs.com",
		"-o", "use_xattr=1",
		"-o", "enable_unsigned_payload",
		"-o", "passwd_file=passwd-ossfs",
		"-o", "stat_cache_expire=1",
		"-o", "stat_cache_interval_expire=1",
		"-o", "dbglevel=info",
		"-o", "no_time_stamp_msg",
		"-o", "retries=3",
		"-o", "region=cn-hangzhou",
		"-o", "sigv4",
		"-f",
	}
	o, err := Parse(args)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if o.Bucket != "bucket" || o.BucketPrefix != "data" {
		t.Errorf("bucket=%q prefix=%q", o.Bucket, o.BucketPrefix)
	}
	if o.Mountpoint != "/mnt/ossfs" {
		t.Errorf("mountpoint=%q", o.Mountpoint)
	}
	if o.URL != "https://oss-cn-hangzhou.aliyuncs.com" || o.Region != "cn-hangzhou" {
		t.Errorf("url=%q region=%q", o.URL, o.Region)
	}
	if !o.UseXattr || !o.Unsigned || !o.StatCacheIntervalExpire || !o.NoTimestamp || !o.Foreground {
		t.Errorf("boolean options not parsed: %+v", o)
	}
	if o.StatCacheExpire != 1 || o.Retries != 3 {
		t.Errorf("numeric options: expire=%d retries=%d", o.StatCacheExpire, o.Retries)
	}
	if o.Signature != SigV4 {
		t.Errorf("signature=%v", o.Signature)
	}
	if o.PasswdFile != "passwd-ossfs" {
		t.Errorf("passwd_file=%q", o.PasswdFile)
	}
}

func TestParseCommaSeparated(t *testing.T) {
	o, err := Parse([]string{"b", "/mnt", "-o", "url=http://127.0.0.1:8080,use_cache=/tmp/c,dbglevel=dbg"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if o.URL != "http://127.0.0.1:8080" || o.CacheDir != "/tmp/c" || o.DBGLevel != "dbg" {
		t.Errorf("unexpected: %+v", o)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]string{"b"}); err == nil {
		t.Error("expected error for missing mountpoint")
	}
	if _, err := Parse([]string{"b", "/mnt", "-o", "url=http://x"}); err != nil {
		t.Errorf("unexpected: %v", err)
	}
	if _, err := Parse([]string{"b", "/mnt", "-o", "store=mem"}); err != nil {
		t.Errorf("mem store must not require url: %v", err)
	}
	if _, err := Parse([]string{"-h"}); !errors.Is(err, ErrHelp) {
		t.Errorf("expected ErrHelp, got %v", err)
	}
}

func TestObjectKey(t *testing.T) {
	o := Default()
	o.BucketPrefix = "data"
	cases := map[string]string{
		"/":          "data/",
		"/a.txt":     "data/a.txt",
		"/dir/b.txt": "data/dir/b.txt",
	}
	for in, want := range cases {
		if got := o.ObjectKey(in); got != want {
			t.Errorf("ObjectKey(%q) = %q, want %q", in, got, want)
		}
	}
	o.BucketPrefix = ""
	if got := o.ObjectKey("/a"); got != "a" {
		t.Errorf("got %q", got)
	}
}
