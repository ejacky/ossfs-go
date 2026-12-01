// Package store abstracts the object storage backend.
//
// The interface is intentionally narrow: everything the VFS needs is expressible
// with head/list/get/put/copy/delete. That keeps the OSS implementation a thin
// wrapper over the Aliyun Go SDK and makes an in-memory implementation trivial
// for tests.
package store

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Sentinel errors returned by Store implementations.
var (
	ErrNotExist      = errors.New("object does not exist")
	ErrAccessDenied  = errors.New("access denied")
	ErrAlreadyExists = errors.New("object already exists")
	ErrNotSupported  = errors.New("operation not supported by this store")
)

// Object is one entry of a bucket listing.
type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
	ETag         string
}

// ListRequest is a single listing page request.
type ListRequest struct {
	Prefix            string
	Delimiter         string
	ContinuationToken string
	MaxKeys           int
}

// ListResult is a single listing page.
type ListResult struct {
	Objects        []Object
	CommonPrefixes []string
	Next           string
	Truncated      bool
}

// Store is the object backend.
type Store interface {
	// Head returns the object's headers (http.Header, canonical keys).
	Head(ctx context.Context, key string) (http.Header, error)
	// List returns one page of the bucket listing.
	List(ctx context.Context, req ListRequest) (*ListResult, error)
	// Get returns the object body for [off, off+size). size<0 means "to the end".
	Get(ctx context.Context, key string, off, size int64) (io.ReadCloser, error)
	// Put stores body with the given extra headers (already prefixed,
	// e.g. "x-oss-meta-mtime" or "Content-Type").
	Put(ctx context.Context, key string, body io.Reader, size int64, headers map[string]string) error
	// Copy copies srcKey to dstKey on the same bucket, replacing metadata.
	Copy(ctx context.Context, srcKey, dstKey string, headers map[string]string) error
	// Delete removes an object.
	Delete(ctx context.Context, key string) error
	// Check verifies that the bucket is reachable and usable.
	Check(ctx context.Context) error
	// String describes the backend for logs.
	String() string
}
