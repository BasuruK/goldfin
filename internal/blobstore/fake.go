package blobstore

import (
	"bytes"
	"context"
	"sync"
)

// Fake is an in-memory Store for tests; CI runs no RustFS. The zero value is ready to use.
type Fake struct {
	mu      sync.Mutex
	objects map[string][]byte
}

// Put stores a copy of data.
func (f *Fake) Put(ctx context.Context, key string, data []byte) error {
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.objects == nil {
		f.objects = map[string][]byte{}
	}
	f.objects[key] = bytes.Clone(data)
	return nil
}

// Get returns a copy of the stored bytes.
func (f *Fake) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ErrUnavailable
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	if len(data) > maxReadBytes {
		return nil, errTooLarge
	}
	return bytes.Clone(data), nil
}

// Delete removes the key if it is there.
func (f *Fake) Delete(ctx context.Context, key string) error {
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	return nil
}
