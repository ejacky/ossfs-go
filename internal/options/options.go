// Package options parses the ossfs-compatible command line:
//
//	ossfs-go <bucket>[:/prefix] <mountpoint> -o key=value[,key=value] ... [-f] [-d]
//
// Only the options that ossfs 1.x documents are understood; unknown -o keys are
// reported and ignored so that mounts from older scripts keep working.
package options

import (
	"fmt"
	"strconv"
	"strings"
)

// SignatureVersion selects the OSS request signature.
type SignatureVersion string

const (
	SigV1 SignatureVersion = "sigv2"
	SigV4 SignatureVersion = "sigv4"
)

// Defaults mirror ossfs 1.91 defaults where they matter for compatibility.
const (
	DefaultMultipartSize      = 10 << 20
	DefaultMultipartThreshold = 25 << 20
	DefaultSinglepartCopy     = 512 << 20
	DefaultMaxParallel        = 5
	DefaultMaxMultiReq        = 20
	DefaultRetries            = 5
	DefaultConnectTimeout     = 300
	DefaultReadWriteTimeout   = 60
	DefaultStatCacheExpire    = 120
	DefaultStatCacheSize      = 10000
	DefaultMetaPrefix         = "x-oss-meta-"
)

// Options is the parsed mount configuration.
type Options struct {
	Bucket       string
	BucketPrefix string // object key prefix inside the bucket, relative to "/"
	Mountpoint   string

	URL          string
	Region       string
	PasswdFile   string
	PublicBucket bool

	Signature SignatureVersion

	CacheDir        string // -o use_cache=<dir>; empty means no disk cache
	UseXattr        bool
	Unsigned        bool // -o enable_unsigned_payload
	ReaddirOptimize bool

	StatCacheExpire         int64 // seconds; -1 disables expiry
	StatCacheIntervalExpire bool
	StatCacheSize           int

	MultipartSize       int64
	MultipartThreshold  int64
	SinglepartCopyLimit int64
	MaxParallelCount    int
	MaxMultiReq         int
	Retries             int
	ConnectTimeout      int64
	ReadWriteTimeout    int64

	DBGLevel    string
	NoTimestamp bool
	Foreground  bool
	Debug       bool

	UID   *uint32
	GID   *uint32
	Umask *uint32

	// MetaPrefix is the object header prefix used for POSIX metadata.
	// Real OSS uses x-oss-meta-; S3 emulators need x-amz-meta-.
	MetaPrefix string

	// Store selects the backend: "oss" (default) or "mem" (tests/demo).
	Store string

	// FuseOptions are passed through to the FUSE mount.
	FuseOptions []string
}

// Default returns Options with ossfs-compatible defaults.
func Default() *Options {
	return &Options{
		Signature:           SigV4,
		StatCacheExpire:     DefaultStatCacheExpire,
		StatCacheSize:       DefaultStatCacheSize,
		MultipartSize:       DefaultMultipartSize,
		MultipartThreshold:  DefaultMultipartThreshold,
		SinglepartCopyLimit: DefaultSinglepartCopy,
		MaxParallelCount:    DefaultMaxParallel,
		MaxMultiReq:         DefaultMaxMultiReq,
		Retries:             DefaultRetries,
		ConnectTimeout:      DefaultConnectTimeout,
		ReadWriteTimeout:    DefaultReadWriteTimeout,
		MetaPrefix:          DefaultMetaPrefix,
		Store:               "oss",
		DBGLevel:            "warn",
	}
}

// Parse parses command line arguments (without the program name).
func Parse(args []string) (*Options, error) {
	o := Default()
	var positional []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			return nil, ErrHelp
		case a == "-V" || a == "--version":
			return nil, ErrVersion
		case a == "-f":
			o.Foreground = true
		case a == "-d":
			o.Debug = true
			o.Foreground = true
		case a == "-s":
			// single threaded (ossfs option); accepted and ignored: go-fuse
			// handles concurrency itself.
		case a == "-o" || strings.HasPrefix(a, "-o"):
			var spec string
			if a == "-o" {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("-o requires an argument")
				}
				i++
				spec = args[i]
			} else {
				spec = a[2:]
			}
			if err := o.parseMountSpec(spec); err != nil {
				return nil, err
			}
		case strings.HasPrefix(a, "-"):
			// Unknown top-level flag: keep going, ossfs prints a warning too.
			continue
		default:
			positional = append(positional, a)
		}
	}

	if len(positional) < 2 {
		return nil, fmt.Errorf("usage: ossfs-go <bucket>[:/prefix] <mountpoint> -o url=<endpoint> [-o key=value ...]")
	}
	bucket, prefix, err := splitBucket(positional[0])
	if err != nil {
		return nil, err
	}
	o.Bucket = bucket
	o.BucketPrefix = prefix
	o.Mountpoint = positional[1]

	if o.URL == "" && o.Store == "oss" {
		return nil, fmt.Errorf("missing -o url=<oss endpoint>")
	}

	return o, nil
}

// ErrHelp and ErrVersion are sentinels returned by Parse.
var (
	ErrHelp    = fmt.Errorf("help requested")
	ErrVersion = fmt.Errorf("version requested")
)

// splitBucket splits "bucket" or "bucket:/prefix" into bucket and prefix.
func splitBucket(s string) (string, string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", fmt.Errorf("empty bucket name")
	}
	if i := strings.Index(s, ":"); i >= 0 {
		bucket := s[:i]
		prefix := strings.TrimPrefix(s[i+1:], "/")
		if bucket == "" {
			return "", "", fmt.Errorf("bad bucket spec %q", s)
		}
		return bucket, prefix, nil
	}
	return s, "", nil
}

func (o *Options) parseMountSpec(spec string) error {
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, val, hasVal := strings.Cut(item, "=")
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if err := o.set(key, val, hasVal); err != nil {
			return err
		}
	}
	return nil
}

func (o *Options) set(key, val string, hasVal bool) error {
	boolVal := func(def bool) bool {
		if !hasVal {
			return true
		}
		switch strings.ToLower(val) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
		return def
	}
	intVal := func() (int64, error) {
		if !hasVal {
			return 0, fmt.Errorf("option %q needs a value", key)
		}
		return strconv.ParseInt(val, 10, 64)
	}

	switch key {
	case "url":
		o.URL = val
	case "region":
		o.Region = val
	case "passwd_file":
		o.PasswdFile = val
	case "public_bucket":
		o.PublicBucket = boolVal(true)
	case "sigv2":
		o.Signature = SigV1
	case "sigv4":
		o.Signature = SigV4
	case "use_cache":
		o.CacheDir = val
	case "use_xattr":
		o.UseXattr = boolVal(true)
	case "enable_unsigned_payload":
		o.Unsigned = boolVal(true)
	case "readdir_optimize":
		o.ReaddirOptimize = boolVal(true)
	case "stat_cache_expire":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.StatCacheExpire = v
	case "stat_cache_interval_expire":
		o.StatCacheIntervalExpire = boolVal(true)
	case "stat_cache_size", "max_stat_cache_size":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.StatCacheSize = int(v)
	case "multipart_size":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.MultipartSize = v * 1024 * 1024
	case "multipart_threshold":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.MultipartThreshold = v
	case "max_parallel_count":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.MaxParallelCount = int(v)
	case "max_multireq":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.MaxMultiReq = int(v)
	case "retries":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.Retries = int(v)
	case "connect_timeout":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.ConnectTimeout = v
	case "readwrite_timeout":
		v, err := intVal()
		if err != nil {
			return err
		}
		o.ReadWriteTimeout = v
	case "dbglevel":
		o.DBGLevel = val
	case "no_time_stamp_msg":
		o.NoTimestamp = boolVal(true)
	case "uid":
		v, err := intVal()
		if err != nil {
			return err
		}
		u := uint32(v)
		o.UID = &u
	case "gid":
		v, err := intVal()
		if err != nil {
			return err
		}
		g := uint32(v)
		o.GID = &g
	case "umask":
		v, err := strconv.ParseUint(val, 8, 32)
		if err != nil {
			return fmt.Errorf("bad umask %q: %w", val, err)
		}
		u := uint32(v)
		o.Umask = &u
	case "allow_other":
		o.FuseOptions = append(o.FuseOptions, "allow_other")
	case "nonempty":
		o.FuseOptions = append(o.FuseOptions, "nonempty")
	case "kernel_cache":
		o.FuseOptions = append(o.FuseOptions, "kernel_cache")
	case "auto_cache":
		o.FuseOptions = append(o.FuseOptions, "auto_cache")
	case "default_permissions":
		o.FuseOptions = append(o.FuseOptions, "default_permissions")
	case "direct_io":
		o.FuseOptions = append(o.FuseOptions, "direct_io")
	case "meta_prefix":
		o.MetaPrefix = val
	case "store":
		o.Store = val
	default:
		// Unknown ossfs option: ignore, matching ossfs' tolerance for
		// options it does not know after they were forwarded to FUSE.
	}
	return nil
}

// CacheEnabled reports whether a disk cache directory was configured.
func (o *Options) CacheEnabled() bool { return o.CacheDir != "" }

// ObjectKey joins the bucket prefix with a FUSE path ("/" -> prefix + "/").
func (o *Options) ObjectKey(path string) string {
	p := strings.TrimPrefix(path, "/")
	switch {
	case o.BucketPrefix == "":
		return p
	case p == "":
		return strings.TrimPrefix(o.BucketPrefix, "/") + "/"
	default:
		return strings.TrimPrefix(o.BucketPrefix, "/") + "/" + p
	}
}
