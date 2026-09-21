// Copyright 2025 The go-ethereum Authors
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
	"testing"

	pebblev2 "github.com/cockroachdb/pebble/v2"
)

// effectiveTargetFileSizes runs the translated levels through pebble v2's
// defaulting, which is what Open applies before using the options.
func effectiveTargetFileSizes(t *testing.T, configured []ExtraLevelOptions) [7]int64 {
	t.Helper()
	levels, targetFileSizes, err := translateLevels(configured)
	if err != nil {
		t.Fatal(err)
	}
	opt := &pebblev2.Options{Levels: levels, TargetFileSizes: targetFileSizes}
	opt.EnsureDefaults()
	return opt.TargetFileSizes
}

func TestTranslateLevelsTargetFileSizes(t *testing.T) {
	const mb = 1024 * 1024

	t.Run("trailing levels double", func(t *testing.T) {
		got := effectiveTargetFileSizes(t, []ExtraLevelOptions{
			{TargetFileSize: 2 * mb},
			{TargetFileSize: 4 * mb},
			{TargetFileSize: 8 * mb},
		})
		want := [7]int64{2 * mb, 4 * mb, 8 * mb, 16 * mb, 32 * mb, 64 * mb, 128 * mb}
		if got != want {
			t.Fatalf("target file sizes mismatch: got %v, want %v", got, want)
		}
	})

	t.Run("fully configured levels are kept", func(t *testing.T) {
		configured := make([]ExtraLevelOptions, 7)
		for i := range configured {
			configured[i].TargetFileSize = 16 * mb
		}
		got := effectiveTargetFileSizes(t, configured)
		want := [7]int64{16 * mb, 16 * mb, 16 * mb, 16 * mb, 16 * mb, 16 * mb, 16 * mb}
		if got != want {
			t.Fatalf("target file sizes mismatch: got %v, want %v", got, want)
		}
	})

	t.Run("too many levels", func(t *testing.T) {
		if _, _, err := translateLevels(make([]ExtraLevelOptions, 8)); err == nil {
			t.Fatal("expected an error for more than 7 levels")
		}
	})
}

func TestTranslateLevelsBlockOptionsAndFilters(t *testing.T) {
	levels, _, err := translateLevels([]ExtraLevelOptions{
		{BlockSize: 1024, IndexBlockSize: 2048, TargetFileSize: 1},
		{BlockSize: 4096, IndexBlockSize: 8192, TargetFileSize: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if levels[0].FilterPolicy == pebblev2.NoFilterPolicy {
		t.Fatal("level 0 must keep its bloom filter")
	}
	for i := 1; i < len(levels); i++ {
		if levels[i].BlockSize != 4096 || levels[i].IndexBlockSize != 8192 {
			t.Fatalf("level %d block options not inherited from the last configured level: %+v", i, levels[i])
		}
		if levels[i].FilterPolicy != pebblev2.NoFilterPolicy {
			t.Fatalf("level %d must not use a bloom filter", i)
		}
	}
}
