package params

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/params/forks"
)

func TestArbitrumAmsterdamRules(t *testing.T) {
	arbitrum := &ChainConfig{
		LondonBlock:         big.NewInt(0),
		ArbitrumChainParams: ArbitrumChainParams{EnableArbOS: true},
	}
	vanillaAmsterdam := *MergedTestChainConfig
	vanillaAmsterdam.AmsterdamTime = newUint64(0)
	vanillaOsaka := *MergedTestChainConfig

	num := big.NewInt(1)
	excludedRules := func(r Rules) []bool {
		return []bool{r.IsEIP2780, r.IsEIP7843, r.IsEIP7928, r.IsEIP7976, r.IsEIP7981, r.IsEIP8037, r.IsEIP8038, r.IsEIP8282}
	}
	excludedMethods := func(c *ChainConfig, arbosVersion uint64) []bool {
		return []bool{
			c.IsEIP2780(num, 0, arbosVersion),
			c.IsEIP7843(num, 0, arbosVersion),
			c.IsEIP7928(num, 0, arbosVersion),
			c.IsEIP8037(num, 0, arbosVersion),
			c.IsEIP8282(num, 0, arbosVersion),
		}
	}
	allEqual := func(flags []bool, want bool) bool {
		for _, flag := range flags {
			if flag != want {
				return false
			}
		}
		return true
	}

	tests := []struct {
		name          string
		config        *ChainConfig
		arbosVersion  uint64
		wantAmsterdam bool
		wantExcluded  bool
	}{
		{name: "arbitrum below ArbOS 70", config: arbitrum, arbosVersion: ArbosVersion_Amsterdam - 1},
		{name: "arbitrum at ArbOS 70", config: arbitrum, arbosVersion: ArbosVersion_Amsterdam, wantAmsterdam: true},
		{name: "vanilla amsterdam", config: &vanillaAmsterdam, wantAmsterdam: true, wantExcluded: true},
		{name: "vanilla osaka", config: &vanillaOsaka},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rules := test.config.Rules(num, true, 0, test.arbosVersion)
			if rules.IsAmsterdam != test.wantAmsterdam {
				t.Fatalf("IsAmsterdam: got %v, want %v", rules.IsAmsterdam, test.wantAmsterdam)
			}
			if !allEqual(excludedRules(rules), test.wantExcluded) {
				t.Fatalf("excluded EIP rules: got %+v, want all %v", rules, test.wantExcluded)
			}
			if !allEqual(excludedMethods(test.config, test.arbosVersion), test.wantExcluded) {
				t.Fatalf("excluded EIP methods: want all %v", test.wantExcluded)
			}
			if rules.IsEIP8037 != rules.IsEIP8038 {
				t.Fatalf("IsEIP8037 (%v) and IsEIP8038 (%v) must be equal", rules.IsEIP8037, rules.IsEIP8038)
			}
		})
	}

	t.Run("arbitrum fork identity at ArbOS 70", func(t *testing.T) {
		rules := arbitrum.Rules(num, true, 0, ArbosVersion_Amsterdam)
		if !rules.IsOsaka {
			t.Fatal("Osaka is not active")
		}
		if fork := arbitrum.LatestFork(0, ArbosVersion_Amsterdam); fork != forks.Amsterdam {
			t.Fatalf("LatestFork: got %v, want %v", fork, forks.Amsterdam)
		}
		if ts := arbitrum.Timestamp(forks.Amsterdam); ts == nil || *ts != 0 {
			t.Fatalf("Timestamp(Amsterdam): got %v, want 0", ts)
		}
	})
}
