// Copyright 2024 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

//go:build (arm64 || amd64) && !openbsd

package pebble

import (
	"encoding/binary"
	"math"

	"github.com/ethereum/go-ethereum/ethdb"
)

// The max size of internal pebble batch is limited by the uint32 offsets.
// Pebble limits the size to MaxUint32 (just short of 4GB) so that the exclusive
// end of an allocation fits in uint32.
// On 32-bit systems, slices are naturally limited to MaxInt (just short of
// 2GB).
// see: cockroachdb/pebble.maxBatchSize
const maxBatchSize = min(math.MaxUint32, math.MaxInt) // MaxUint32 on 64-bit platform, MaxInt on 32-bit platform

// checkBatchSet reports ethdb.ErrBatchTooLarge when appending a Set record for
// key and value to a batch currently holding batchLen bytes would reach
// maxBatchSize, where pebble.Batch.grow panics instead of returning an error.
// The size increase mirrors cockroachdb/pebble.Batch.prepareDeferredKeyValueRecord:
// 1 byte for the entry kind, MaxVarintLen32 each for the key and value length
// encodings, plus the key and value themselves. The accounting is identical in
// pebble v1 and v2.
func checkBatchSet(batchLen int, key, value []byte) error {
	sizeIncrease := 1 + uint64(2*binary.MaxVarintLen32) + uint64(len(key)) + uint64(len(value))
	if uint64(batchLen)+sizeIncrease >= maxBatchSize {
		return ethdb.ErrBatchTooLarge
	}
	return nil
}

// checkBatchDelete is the Delete counterpart of checkBatchSet, mirroring
// cockroachdb/pebble.Batch.prepareDeferredKeyRecord: 1 byte for the entry kind,
// MaxVarintLen32 for the key length encoding, plus the key.
func checkBatchDelete(batchLen int, key []byte) error {
	sizeIncrease := 1 + uint64(binary.MaxVarintLen32) + uint64(len(key))
	if uint64(batchLen)+sizeIncrease >= maxBatchSize {
		return ethdb.ErrBatchTooLarge
	}
	return nil
}
