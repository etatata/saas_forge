// Package port contains provider-neutral storage facts and capabilities.
package port

import "context"

type Receipt struct {
	SHA256 string
	Size   int64
}

type Location struct {
	Provider, BackendID, Bucket, Region, Key string
}

type WriteGuard func(context.Context) error

type Remote interface {
	Provider() string
	Location(string) (Location, error)
	PutNew(context.Context, string, []byte, ...WriteGuard) (Receipt, error)
	Get(context.Context, string) ([]byte, Receipt, error)
	Delete(context.Context, string) error
	Probe(context.Context) error
}
