// Copyright 2026, Offchain Labs, Inc.
// For license information, see https://github.com/OffchainLabs/nitro/blob/master/LICENSE.md

package types

import (
	"encoding/binary"
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/params"
)

// arbHeader builds a minimally-valid arbitrum header for
// DeserializeHeaderExtraInformation: Difficulty == 1, len(Extra) == 32,
// MixDigest encoding the supplied ArbOS version. baseFee may be a zero,
// positive, or nil *big.Int (the last to test the initial guard).
func arbHeader(t *testing.T, arbosVersion uint64, baseFee *big.Int, time uint64) *Header {
	t.Helper()
	mix := common.Hash{}
	binary.BigEndian.PutUint64(mix[16:24], arbosVersion)
	return &Header{
		Difficulty: new(big.Int).Set(common.Big1),
		Extra:      make([]byte, 32),
		MixDigest:  mix,
		BaseFee:    baseFee,
		Time:       time,
	}
}

// Mutates package-global legacyZeroBaseFeeUntil and restores it on cleanup;
// callers must not use t.Parallel() (concurrent prev/Store/Cleanup would race).
func withLegacyZeroBaseFeeUntil(t *testing.T, ts uint64) {
	t.Helper()
	prev := legacyZeroBaseFeeUntil.Load()
	legacyZeroBaseFeeUntil.Store(ts)
	t.Cleanup(func() { legacyZeroBaseFeeUntil.Store(prev) })
}

func TestDeserializeHeaderExtraInformation(t *testing.T) {
	cases := []struct {
		name         string
		legacyUntil  uint64
		arbosVersion uint64
		baseFee      *big.Int
		time         uint64
		wantEmpty    bool // true => expect HeaderInfo{}; false => expect ArbOSFormatVersion == arbosVersion
	}{
		{
			name:         "default (guard disabled): zero basefee at v40 parses normally",
			legacyUntil:  0,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      big.NewInt(0),
			time:         1_000,
			wantEmpty:    false,
		},
		{
			name:         "legacy mode: zero basefee at v40 below cutoff is non-arbitrum",
			legacyUntil:  1_000_000,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      big.NewInt(0),
			time:         500_000,
			wantEmpty:    true,
		},
		{
			name:         "legacy mode: zero basefee at pre-v40 below cutoff is non-arbitrum",
			legacyUntil:  1_000_000,
			arbosVersion: params.ArbosVersion_11,
			baseFee:      big.NewInt(0),
			time:         500_000,
			wantEmpty:    true,
		},
		{
			name:         "legacy mode boundary: time == cutoff parses normally (strict <)",
			legacyUntil:  500,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      big.NewInt(0),
			time:         500,
			wantEmpty:    false,
		},
		{
			name:         "legacy mode: ArbOS>40 bypasses the gate",
			legacyUntil:  math.MaxUint64,
			arbosVersion: params.ArbosVersion_41,
			baseFee:      big.NewInt(0),
			time:         500,
			wantEmpty:    false,
		},
		{
			name:         "legacy mode: non-zero basefee bypasses the gate",
			legacyUntil:  math.MaxUint64,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      big.NewInt(1),
			time:         500,
			wantEmpty:    false,
		},
		{
			name:         "legacy mode: post-upgrade timestamp parses normally",
			legacyUntil:  1_000_000,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      big.NewInt(0),
			time:         1_500_000,
			wantEmpty:    false,
		},
		{
			name:         "nil basefee always returns empty HeaderInfo",
			legacyUntil:  math.MaxUint64,
			arbosVersion: params.ArbosVersion_40,
			baseFee:      nil,
			time:         500,
			wantEmpty:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withLegacyZeroBaseFeeUntil(t, tc.legacyUntil)
			h := arbHeader(t, tc.arbosVersion, tc.baseFee, tc.time)
			got := DeserializeHeaderExtraInformation(h)
			if tc.wantEmpty {
				if got != (HeaderInfo{}) {
					t.Fatalf("want empty HeaderInfo, got %+v", got)
				}
				return
			}
			if got.ArbOSFormatVersion != tc.arbosVersion {
				t.Fatalf("want ArbOSFormatVersion=%d, got %+v", tc.arbosVersion, got)
			}
		})
	}
}

func TestRulesForHeader(t *testing.T) {
	arbConfig := &params.ChainConfig{
		LondonBlock:         new(big.Int),
		ArbitrumChainParams: params.ArbitrumChainParams{EnableArbOS: true},
	}
	vanillaConfig := &params.ChainConfig{
		LondonBlock:  new(big.Int),
		ShanghaiTime: new(uint64),
		CancunTime:   new(uint64),
	}

	t.Run("arbitrum header is post-merge at every ArbOS version", func(t *testing.T) {
		withLegacyZeroBaseFeeUntil(t, 0)
		for _, version := range []uint64{params.ArbosVersion_11, params.ArbosVersion_20, params.ArbosVersion_Amsterdam} {
			h := arbHeader(t, version, big.NewInt(1), 1_000)
			h.Number = big.NewInt(10)
			got := RulesForHeader(arbConfig, h)
			want := arbConfig.Rules(h.Number, true, h.Time, version)
			if got != want {
				t.Fatalf("version %d: got %+v, want %+v", version, got, want)
			}
			if !got.IsMerge || got.ArbOSVersion != version {
				t.Fatalf("version %d: want IsMerge with ArbOSVersion=%d, got %+v", version, version, got)
			}
			if got.IsCancun != (version >= params.ArbosVersion_20) || got.IsAmsterdam != (version >= params.ArbosVersion_Amsterdam) {
				t.Fatalf("version %d: fork flags not ArbOS-gated: %+v", version, got)
			}
			if got.IsEIP2780 || got.IsEIP7843 || got.IsEIP7928 || got.IsEIP7976 || got.IsEIP7981 || got.IsEIP8037 || got.IsEIP8038 || got.IsEIP8282 {
				t.Fatalf("version %d: Amsterdam EIPs Arbitrum does not adopt are enabled: %+v", version, got)
			}
		}
	})

	t.Run("vanilla header follows difficulty", func(t *testing.T) {
		for _, difficulty := range []int64{0, 2} {
			h := &Header{Number: big.NewInt(10), Difficulty: big.NewInt(difficulty), Time: 1_000}
			got := RulesForHeader(vanillaConfig, h)
			want := vanillaConfig.Rules(h.Number, difficulty == 0, h.Time, 0)
			if got != want {
				t.Fatalf("difficulty %d: got %+v, want %+v", difficulty, got, want)
			}
			if got.IsMerge != (difficulty == 0) || got.ArbOSVersion != 0 {
				t.Fatalf("difficulty %d: unexpected rules %+v", difficulty, got)
			}
		}
	})

	t.Run("legacy zero-basefee header is pre-merge unless the version is supplied", func(t *testing.T) {
		withLegacyZeroBaseFeeUntil(t, math.MaxUint64)
		h := arbHeader(t, params.ArbosVersion_40, big.NewInt(0), 1_000)
		h.Number = big.NewInt(10)
		if got := RulesForHeader(arbConfig, h); got.IsMerge || got.ArbOSVersion != 0 {
			t.Fatalf("want pre-merge rules with ArbOSVersion=0, got %+v", got)
		}
		got := RulesForHeaderWithArbOSVersion(arbConfig, h, params.ArbosVersion_40)
		if !got.IsMerge || got.ArbOSVersion != params.ArbosVersion_40 || !got.IsPrague {
			t.Fatalf("want post-merge Prague rules at ArbOS 40, got %+v", got)
		}
	})
}
