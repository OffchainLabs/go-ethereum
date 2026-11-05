// Copyright 2026, Offchain Labs, Inc.
// For license information, see https://github.com/OffchainLabs/nitro/blob/master/LICENSE.md

package arbitrum

import (
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestReferenceCountIsSafeAlongsideReferenceChanges(t *testing.T) {
	disk := rawdb.NewMemoryDatabase()
	t.Cleanup(func() { disk.Close() })
	db := NewRecordingDatabase(&RecordingDatabaseConfig{}, disk, nil)
	header := &types.Header{Root: types.EmptyRootHash}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			if _, err := db.StateFor(header); err != nil {
				t.Error(err)
				return
			}
			db.Dereference(header)
		}
	}()
	for range 100 {
		db.ReferenceCount()
	}
	wg.Wait()

	if got := db.ReferenceCount(); got != 0 {
		t.Fatalf("ReferenceCount() = %d after balanced StateFor and Dereference calls, want 0", got)
	}
}
