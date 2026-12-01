// Command ossfs-go mounts an Alibaba Cloud OSS bucket as a local filesystem.
//
// It is a Go port of ossfs 1.91.x and accepts the same command line:
//
//	ossfs-go <bucket>[:/prefix] <mountpoint> -o url=<endpoint> [-o key=value ...] [-f]
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fuse"

	"ossfs-go/internal/cred"
	"ossfs-go/internal/fusefs"
	"ossfs-go/internal/logx"
	"ossfs-go/internal/options"
	"ossfs-go/internal/store"
	"ossfs-go/internal/vfs"
)

// Version identifies this implementation and the C++ version it tracks.
const Version = "0.1.0-go (ossfs 1.91.12 compatible, read-only)"

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, options.ErrHelp) {
			usage()
			return
		}
		if errors.Is(err, options.ErrVersion) {
			fmt.Println("ossfs-go", Version)
			return
		}
		logx.Errorf("%v", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`usage: ossfs-go <bucket>[:/prefix] <mountpoint> -o url=<endpoint> [options]

Common options:
  -o passwd_file=<file>      ossfs credential file (bucket:ak:sk[:token])
  -o sigv4|sigv2             request signature (default sigv4, needs -o region=)
  -o region=<region-id>      e.g. cn-hangzhou
  -o use_cache=<dir>         enable the local cache directory
  -o stat_cache_expire=<s>   attribute cache TTL, -1 disables (default 120)
  -o dbglevel=<level>        error|warn|info|dbg
  -o store=mem|oss           backend (mem is a demo/test in-memory store)
  -f                         run in foreground
`)
}

func run(args []string) error {
	opts, err := options.Parse(args)
	if err != nil {
		return err
	}

	if lvl, err := logx.ParseLevel(opts.DBGLevel); err == nil {
		logx.SetLevel(lvl)
	} else {
		logx.Warnf("ignoring bad dbglevel: %v", err)
	}
	logx.SetTimestamp(!opts.NoTimestamp)

	st, err := newStore(opts)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if err := st.Check(ctx); err != nil {
		return fmt.Errorf("check backend %s: %w", st, err)
	}

	fsv := vfs.New(st, opts)
	fs := fusefs.New(fsv, opts)

	mountOpts := &fuse.MountOptions{
		AllowOther:         hasFuseOpt(opts, "allow_other"),
		FsName:             "ossfs-go:" + opts.Bucket,
		Name:               "ossfs-go",
		Debug:              opts.Debug,
		Options:            opts.FuseOptions,
		MaxBackground:      32,
		DisableReadDirPlus: true,
	}
	srv, err := fuse.NewServer(fs, opts.Mountpoint, mountOpts)
	if err != nil {
		return fmt.Errorf("mount %s: %w", opts.Mountpoint, err)
	}

	go srv.Serve()
	if err := srv.WaitMount(); err != nil {
		return fmt.Errorf("mount %s: %w", opts.Mountpoint, err)
	}
	logx.Infof("mounted %s on %s (backend %s)", opts.Bucket, opts.Mountpoint, st)

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		s := <-sig
		logx.Infof("received %v, unmounting", s)
		_ = srv.Unmount()
	}()

	srv.Wait()
	logx.Infof("unmounted %s", opts.Mountpoint)
	return nil
}

func newStore(opts *options.Options) (store.Store, error) {
	switch opts.Store {
	case "mem":
		return store.NewMemStore(), nil
	case "oss", "":
		c, err := cred.Load(opts.Bucket, opts.PasswdFile)
		if err != nil {
			return nil, err
		}
		return store.NewOSSStore(store.OSSConfig{
			Endpoint:         opts.URL,
			Bucket:           opts.Bucket,
			Region:           opts.Region,
			AccessKey:        c.AccessKeyID,
			SecretKey:        c.AccessKeySecret,
			SecurityToken:    c.SecurityToken,
			V4:               opts.Signature == options.SigV4,
			ConnectTimeout:   opts.ConnectTimeout,
			ReadWriteTimeout: opts.ReadWriteTimeout,
			UserAgent:        "ossfs-go/" + Version,
		})
	default:
		return nil, fmt.Errorf("unknown store %q (want oss or mem)", opts.Store)
	}
}

func hasFuseOpt(opts *options.Options, name string) bool {
	for _, o := range opts.FuseOptions {
		if o == name {
			return true
		}
	}
	return false
}
