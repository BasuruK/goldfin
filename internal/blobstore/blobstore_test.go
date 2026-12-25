package blobstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BasuruK/goldfin/internal/blobstore"
)

const (
	accessKey = "sentinel-access"
	readLimit = 64 << 20
)

// stubRustFS answers as RustFS 1.1.0 was recorded to: 404 NoSuchKey for a missing key, 204 for any delete.
func stubRustFS(t *testing.T) blobstore.Store {
	t.Helper()
	objects := &blobstore.Fake{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, inBucket := strings.CutPrefix(r.URL.Path, "/documents/")
		if !inBucket || !strings.Contains(r.Header.Get("Authorization"), "Credential="+accessKey+"/") {
			t.Errorf("unsigned or outside the bucket: %s %s", r.Method, r.URL.Path)
		}
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			_ = objects.Put(r.Context(), key, data)
		case http.MethodGet:
			data, err := objects.Get(r.Context(), key)
			if err != nil {
				s3Error(w, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
				return
			}
			_, _ = io.Copy(w, bytes.NewReader(data))
		case http.MethodDelete:
			_ = objects.Delete(r.Context(), key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(server.Close)
	return newStore(t, server.URL)
}

func s3Error(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>%s</Message></Error>", code, message)
}

func newStore(t *testing.T, endpoint string) *blobstore.S3 {
	t.Helper()
	store, err := blobstore.New(blobstore.Config{Endpoint: endpoint, Bucket: "documents", AccessKey: accessKey, SecretKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestStoreKeepsBytesUntilDeleted(t *testing.T) {
	t.Run("RustFS", func(t *testing.T) { keepsBytesUntilDeleted(t, stubRustFS(t)) })
	t.Run("fake", func(t *testing.T) { keepsBytesUntilDeleted(t, &blobstore.Fake{}) })
}

func keepsBytesUntilDeleted(t *testing.T, store blobstore.Store) {
	t.Helper()
	ctx := context.Background()
	data := []byte("first")

	if err := store.Put(ctx, "doc", data); err != nil {
		t.Fatal(err)
	}
	data[0] = 'X'
	got, err := store.Get(ctx, "doc")
	if err != nil || !bytes.Equal(got, []byte("first")) {
		t.Fatalf("got %q, %v; want the bytes as they were put", got, err)
	}
	got[0] = 'Y'
	if again, _ := store.Get(ctx, "doc"); string(again) != "first" {
		t.Fatalf("got %q after changing a returned slice", again)
	}

	for range 2 {
		if err := store.Delete(ctx, "doc"); err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
	if _, err := store.Get(ctx, "doc"); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestFailuresAreToldApartFromAMissingKey(t *testing.T) {
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// A server that echoes the key, as some S3 errors do.
		s3Error(w, http.StatusForbidden, "InvalidAccessKeyId", accessKey+" does not exist")
	}))
	t.Cleanup(refusing.Close)
	noBucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s3Error(w, http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist")
	}))
	t.Cleanup(noBucket.Close)
	gone := httptest.NewServer(nil)
	gone.Close()

	ctx := context.Background()
	for name, endpoint := range map[string]string{"refused": refusing.URL, "no bucket": noBucket.URL, "unreachable": gone.URL} {
		t.Run(name, func(t *testing.T) {
			store := newStore(t, endpoint)
			_, getErr := store.Get(ctx, "doc")
			for op, err := range map[string]error{"put": store.Put(ctx, "doc", []byte("x")), "get": getErr, "delete": store.Delete(ctx, "doc")} {
				if !errors.Is(err, blobstore.ErrUnavailable) || errors.Is(err, blobstore.ErrNotFound) {
					t.Fatalf("%s: got %v, want ErrUnavailable", op, err)
				}
				if strings.Contains(err.Error(), accessKey) {
					t.Fatalf("%s: the access key is in the error: %v", op, err)
				}
			}
		})
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/elsewhere" {
					http.Redirect(w, r, "/elsewhere", status)
				}
			}))
			t.Cleanup(server.Close)
			store := newStore(t, server.URL)

			ctx := context.Background()
			for op, err := range map[string]error{"put": store.Put(ctx, "doc", []byte("x")), "delete": store.Delete(ctx, "doc")} {
				if !errors.Is(err, blobstore.ErrUnavailable) {
					t.Errorf("%s: got %v, want ErrUnavailable", op, err)
				}
			}
		})
	}
}

func TestGetRefusesMoreThanTheReadLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/documents/"))
		_, _ = w.Write(make([]byte, size))
	}))
	t.Cleanup(server.Close)
	store := newStore(t, server.URL)

	if data, err := store.Get(context.Background(), strconv.Itoa(readLimit)); err != nil || len(data) != readLimit {
		t.Fatalf("at the limit: %d bytes, %v", len(data), err)
	}
	if data, err := store.Get(context.Background(), strconv.Itoa(readLimit+1)); !errors.Is(err, blobstore.ErrUnavailable) || data != nil {
		t.Fatalf("over the limit: %d bytes, %v; want ErrUnavailable and no bytes", len(data), err)
	}
}

func TestFakeRefusesMoreThanTheReadLimit(t *testing.T) {
	ctx := context.Background()
	store := &blobstore.Fake{}
	for size, refused := range map[int]bool{readLimit: false, readLimit + 1: true} {
		if err := store.Put(ctx, "doc", make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		data, err := store.Get(ctx, "doc")
		if refused != errors.Is(err, blobstore.ErrUnavailable) || refused != (data == nil) {
			t.Fatalf("%d bytes stored: got %d bytes, %v", size, len(data), err)
		}
	}
}

func TestAnOversizedErrorResponseIsCutOff(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.Copy(w, bytes.NewReader(make([]byte, readLimit+1)))
	}))
	t.Cleanup(server.Close)
	store := newStore(t, server.URL)

	ctx := context.Background()
	_, getErr := store.Get(ctx, "doc")
	for op, err := range map[string]error{"put": store.Put(ctx, "doc", []byte("x")), "get": getErr, "delete": store.Delete(ctx, "doc")} {
		if !errors.Is(err, blobstore.ErrUnavailable) || !strings.Contains(err.Error(), "read limit") {
			t.Errorf("%s: got %v, want the read limit", op, err)
		}
	}
}

func TestACancelledCallFailsAndChangesNothing(t *testing.T) {
	for name, store := range map[string]blobstore.Store{"RustFS": stubRustFS(t), "fake": &blobstore.Fake{}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if err := store.Put(ctx, "doc", []byte("kept")); err != nil {
				t.Fatal(err)
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()

			_, getErr := store.Get(cancelled, "doc")
			for op, err := range map[string]error{"put": store.Put(cancelled, "doc", []byte("new")), "get": getErr, "delete": store.Delete(cancelled, "doc")} {
				if !errors.Is(err, blobstore.ErrUnavailable) {
					t.Errorf("%s: got %v, want ErrUnavailable", op, err)
				}
			}
			if got, err := store.Get(ctx, "doc"); string(got) != "kept" {
				t.Errorf("got %q, %v after cancelled calls", got, err)
			}
		})
	}
}

func TestGetRefusesACutOffBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("abc"))
	}))
	t.Cleanup(server.Close)

	data, err := newStore(t, server.URL).Get(context.Background(), "doc")
	if !errors.Is(err, blobstore.ErrUnavailable) || data != nil {
		t.Fatalf("got %q, %v; want ErrUnavailable and no bytes", data, err)
	}
}

func TestACallIsSentOnce(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		s3Error(w, http.StatusServiceUnavailable, "SlowDown", "busy")
	}))
	t.Cleanup(server.Close)

	_, _ = newStore(t, server.URL).Get(context.Background(), "doc")
	if got := requests.Load(); got != 1 {
		t.Fatalf("sent %d times, want 1", got)
	}
}

func TestEnsureBucketCreatesTheBucket(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "Credential="+accessKey+"/") {
			t.Error("unsigned")
		}
		requests = append(requests, r.Method+" "+r.URL.Path)
		// RustFS 1.1.0 was recorded to answer a first create and a repeat alike.
		w.Header().Set("Location", "/documents")
	}))
	t.Cleanup(server.Close)
	store := newStore(t, server.URL)

	for range 2 {
		if err := store.EnsureBucket(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"PUT /documents", "PUT /documents"}; !slices.Equal(requests, want) {
		t.Fatalf("sent %v, want %v", requests, want)
	}
}

func TestEnsureBucketFailsWithoutNamingAKey(t *testing.T) {
	// The replies RustFS 1.1.0 was recorded to give a wrong access key and a wrong secret key.
	for code, message := range map[string]string{
		"InvalidAccessKeyId":    "The Access Key Id you provided does not exist in our records.",
		"SignatureDoesNotMatch": "The request signature we calculated does not match the signature you provided.",
	} {
		t.Run(code, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				s3Error(w, http.StatusForbidden, code, accessKey+": "+message)
			}))
			t.Cleanup(server.Close)

			err := newStore(t, server.URL).EnsureBucket(context.Background())
			if !errors.Is(err, blobstore.ErrUnavailable) || strings.Contains(err.Error(), accessKey) {
				t.Fatalf("got %v, want ErrUnavailable without the access key", err)
			}
		})
	}
}

func TestNewRefusesIncompleteSettings(t *testing.T) {
	valid := blobstore.Config{Endpoint: "http://rustfs:9000", Bucket: "documents", AccessKey: accessKey, SecretKey: "secret"}
	for name, spoil := range map[string]func(*blobstore.Config){
		"no endpoint":   func(c *blobstore.Config) { c.Endpoint = "" },
		"no scheme":     func(c *blobstore.Config) { c.Endpoint = "rustfs:9000" },
		"not a web URL": func(c *blobstore.Config) { c.Endpoint = "ftp://rustfs:9000" },
		"no host":       func(c *blobstore.Config) { c.Endpoint = "http://" },
		"unparseable":   func(c *blobstore.Config) { c.Endpoint = "http://[::1" },
		"no bucket":     func(c *blobstore.Config) { c.Bucket = "" },
		"no access key": func(c *blobstore.Config) { c.AccessKey = "" },
		"no secret key": func(c *blobstore.Config) { c.SecretKey = "" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := valid
			spoil(&cfg)
			if _, err := blobstore.New(cfg); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	valid.Endpoint = "https://store.example"
	if _, err := blobstore.New(valid); err != nil {
		t.Fatalf("https: %v", err)
	}
}
