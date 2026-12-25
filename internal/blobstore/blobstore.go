// Package blobstore keeps Document bytes by key (ADR 0017).
package blobstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

var (
	// ErrNotFound means no bytes are stored under the key.
	ErrNotFound = errors.New("blob store: no bytes under this key")
	// ErrUnavailable covers every other failure: the store is unreachable or refused the request.
	ErrUnavailable = errors.New("blob store: request failed")

	errTooLarge = fmt.Errorf("%w: a response exceeded the read limit", ErrUnavailable)
)

const (
	requestTimeout = time.Minute
	// maxReadBytes caps any response body, well above the 30 MB Document limit (ADR 0017).
	maxReadBytes = 64 << 20
)

// cappedTransport limits every response body, including error bodies the SDK reads whole.
type cappedTransport struct{}

func (cappedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		resp.Body = http.MaxBytesReader(nil, resp.Body, maxReadBytes)
	}
	return resp, err
}

// Store keeps bytes by key. Deleting a missing key succeeds, so a delete can be repeated.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Config says where the store is and how to sign requests to it.
type Config struct{ Endpoint, Bucket, AccessKey, SecretKey string }

// S3 is a Store over one bucket of an S3-compatible service (RustFS).
type S3 struct {
	client *s3.Client
	bucket string
}

// New checks the settings without contacting the store.
func New(cfg Config) (*S3, error) {
	// An empty endpoint would make the SDK send Documents to AWS.
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" {
		return nil, errors.New("blob store: the endpoint must be an http or https URL")
	}
	if cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("blob store: the bucket, access key and secret key are required")
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(cfg.Endpoint),
		UsePathStyle: true,
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		HTTPClient: &http.Client{
			Transport: cappedTransport{},
			Timeout:   requestTimeout,
			// Following a redirect can turn a put or delete into a GET that answers 200 and reports success.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		// ponytail: one attempt; add retries when a passing RustFS error fails a Document.
		RetryMaxAttempts: 1,
	})
	return &S3{client: client, bucket: cfg.Bucket}, nil
}

// EnsureBucket creates the bucket if it is missing. RustFS answers success for one we already own.
func (s *S3) EnsureBucket(ctx context.Context) error {
	_, err := s.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &s.bucket})
	return collapse(err)
}

// Put stores data under key, replacing what was there.
func (s *S3) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: &key, Body: bytes.NewReader(data)})
	return collapse(err)
}

// Get returns the bytes under key, or ErrNotFound.
func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, collapse(err)
	}
	defer func() { _ = out.Body.Close() }()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, collapse(err)
	}
	return data, nil
}

// Delete removes key. The service answers success for a key that is not there.
func (s *S3) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	return collapse(err)
}

// collapse replaces SDK errors, whose text is the server's and may name the access key.
func collapse(err error) error {
	var missing *types.NoSuchKey
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &missing):
		return ErrNotFound
	case errors.As(err, &tooLarge):
		return errTooLarge
	default:
		return ErrUnavailable
	}
}
