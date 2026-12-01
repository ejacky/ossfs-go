package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
)

// OSSConfig configures the Aliyun OSS backend.
type OSSConfig struct {
	Endpoint      string
	Bucket        string
	Region        string
	AccessKey     string
	SecretKey     string
	SecurityToken string
	// V4 selects the OSS V4 signature ("OSS4-HMAC-SHA256"); v1 uses SigV1.
	V4 bool
	// ConnectTimeout / ReadWriteTimeout are seconds; zero means SDK default.
	ConnectTimeout   int64
	ReadWriteTimeout int64
	MaxIdleConns     int
	UserAgent        string
}

// OSSStore implements Store on top of the Aliyun Go SDK.
type OSSStore struct {
	client *oss.Client
	bucket *oss.Bucket
	cfg    OSSConfig
}

// NewOSSStore builds an OSS store. It does not perform any network I/O; call
// Check for that.
func NewOSSStore(cfg OSSConfig) (*OSSStore, error) {
	endpoint := cfg.Endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	opts := []oss.ClientOption{}
	if cfg.MaxIdleConns > 0 {
		opts = append(opts, oss.MaxConns(cfg.MaxIdleConns, cfg.MaxIdleConns, 0))
	}
	if cfg.ConnectTimeout > 0 || cfg.ReadWriteTimeout > 0 {
		opts = append(opts, oss.Timeout(cfg.ConnectTimeout, cfg.ReadWriteTimeout))
	}
	if cfg.UserAgent != "" {
		opts = append(opts, oss.UserAgent(cfg.UserAgent))
	}
	if cfg.V4 {
		if cfg.Region == "" {
			return nil, fmt.Errorf("sigv4 requires -o region=<region-id>")
		}
		opts = append(opts, oss.AuthVersion(oss.AuthV4), oss.Region(cfg.Region))
	} else {
		opts = append(opts, oss.AuthVersion(oss.AuthV1))
	}
	client, err := oss.New(endpoint, cfg.AccessKey, cfg.SecretKey, opts...)
	if err != nil {
		return nil, fmt.Errorf("create oss client: %w", err)
	}
	bucket, err := client.Bucket(cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("open bucket %q: %w", cfg.Bucket, err)
	}
	return &OSSStore{client: client, bucket: bucket, cfg: cfg}, nil
}

// String implements Store.
func (s *OSSStore) String() string {
	return fmt.Sprintf("oss(%s/%s)", s.cfg.Endpoint, s.cfg.Bucket)
}

// Check implements Store.
func (s *OSSStore) Check(ctx context.Context) error {
	ok, err := s.client.IsBucketExist(s.cfg.Bucket)
	if err != nil {
		return mapOSSError(err)
	}
	if !ok {
		return fmt.Errorf("bucket %q does not exist or is not accessible", s.cfg.Bucket)
	}
	return nil
}

// Head implements Store.
func (s *OSSStore) Head(ctx context.Context, key string) (http.Header, error) {
	h, err := s.bucket.GetObjectDetailedMeta(key, oss.WithContext(ctx))
	if err != nil {
		return nil, mapOSSError(err)
	}
	return h, nil
}

// List implements Store.
func (s *OSSStore) List(ctx context.Context, req ListRequest) (*ListResult, error) {
	opts := []oss.Option{oss.WithContext(ctx)}
	if req.Prefix != "" {
		opts = append(opts, oss.Prefix(req.Prefix))
	}
	if req.Delimiter != "" {
		opts = append(opts, oss.Delimiter(req.Delimiter))
	}
	if req.ContinuationToken != "" {
		opts = append(opts, oss.ContinuationToken(req.ContinuationToken))
	}
	if req.MaxKeys > 0 {
		opts = append(opts, oss.MaxKeys(req.MaxKeys))
	}
	res, err := s.bucket.ListObjectsV2(opts...)
	if err != nil {
		return nil, mapOSSError(err)
	}
	out := &ListResult{
		CommonPrefixes: res.CommonPrefixes,
		Next:           res.NextContinuationToken,
		Truncated:      res.IsTruncated,
	}
	for _, o := range res.Objects {
		out.Objects = append(out.Objects, Object{
			Key:          o.Key,
			Size:         o.Size,
			LastModified: o.LastModified,
			ETag:         strings.Trim(o.ETag, `"`),
		})
	}
	return out, nil
}

// Get implements Store.
func (s *OSSStore) Get(ctx context.Context, key string, off, size int64) (io.ReadCloser, error) {
	opts := []oss.Option{oss.WithContext(ctx)}
	if off > 0 || size >= 0 {
		end := int64(-1)
		if size >= 0 {
			end = off + size - 1
		}
		opts = append(opts, oss.Range(off, end))
	}
	rc, err := s.bucket.GetObject(key, opts...)
	if err != nil {
		return nil, mapOSSError(err)
	}
	return rc, nil
}

// Put implements Store.
func (s *OSSStore) Put(ctx context.Context, key string, body io.Reader, size int64, headers map[string]string) error {
	opts := []oss.Option{oss.WithContext(ctx)}
	if size >= 0 {
		opts = append(opts, oss.ContentLength(size))
	}
	opts = append(opts, optionFromHeaders(headers)...)
	if err := s.bucket.PutObject(key, body, opts...); err != nil {
		return mapOSSError(err)
	}
	return nil
}

// Copy implements Store.
func (s *OSSStore) Copy(ctx context.Context, srcKey, dstKey string, headers map[string]string) error {
	opts := []oss.Option{oss.WithContext(ctx), oss.MetadataDirective(oss.MetaReplace)}
	opts = append(opts, optionFromHeaders(headers)...)
	if _, err := s.bucket.CopyObject(srcKey, dstKey, opts...); err != nil {
		return mapOSSError(err)
	}
	return nil
}

// Delete implements Store.
func (s *OSSStore) Delete(ctx context.Context, key string) error {
	if err := s.bucket.DeleteObject(key, oss.WithContext(ctx)); err != nil {
		return mapOSSError(err)
	}
	return nil
}

// optionFromHeaders turns a header map into SDK options. Keys under
// x-oss-meta- become user metadata; Content-Type is passed through.
func optionFromHeaders(headers map[string]string) []oss.Option {
	var opts []oss.Option
	for k, v := range headers {
		lk := strings.ToLower(k)
		switch {
		case strings.HasPrefix(lk, "x-oss-meta-"):
			opts = append(opts, oss.Meta(lk[len("x-oss-meta-"):], v))
		case lk == "content-type":
			opts = append(opts, oss.ContentType(v))
		case lk == "content-md5":
			opts = append(opts, oss.ContentMD5(v))
		}
	}
	return opts
}

// mapOSSError converts SDK errors into the package sentinels.
func mapOSSError(err error) error {
	var se oss.ServiceError
	if errors.As(err, &se) {
		switch {
		case se.StatusCode == http.StatusNotFound || se.Code == "NoSuchKey" || se.Code == "NoSuchBucket":
			return fmt.Errorf("%w: %s", ErrNotExist, se.Message)
		case se.StatusCode == http.StatusForbidden || se.Code == "AccessDenied":
			return fmt.Errorf("%w: %s", ErrAccessDenied, se.Message)
		case se.StatusCode == http.StatusConflict:
			return fmt.Errorf("%w: %s", ErrAlreadyExists, se.Message)
		}
		return fmt.Errorf("oss error %d %s: %s", se.StatusCode, se.Code, se.Message)
	}
	return err
}
