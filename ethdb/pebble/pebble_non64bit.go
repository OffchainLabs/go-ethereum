//go:build !((arm64 || amd64) && !openbsd)

// Package pebble is a no-op on platforms where the pebble engine does not
// build (32-bit, wasm, OpenBSD). The stubs keep node and cmd/geth compiling
// there, and every entry point reports that pebble is unavailable.
package pebble

import (
	"errors"

	"github.com/ethereum/go-ethereum/ethdb"
)

var errUnsupported = errors.New("pebble is not supported on this platform")

func New(file string, cache int, handles int, namespace string, readonly bool, extraOptions *ExtraOptions) (ethdb.Database, error) {
	return nil, errUnsupported
}

func NewV1(file string, cache int, handles int, namespace string, readonly bool, extraOptions *ExtraOptions) (ethdb.Database, error) {
	return nil, errUnsupported
}

func PeekFormatVersion(file string) (bool, uint64, error) {
	return false, 0, errUnsupported
}

func NeedsV1(file string) bool {
	return false
}

func Upgrade(file string, extraOptions *ExtraOptions) error {
	return errUnsupported
}
