package vm

import (
	"math/big"
	"reflect"
	"testing"

	"github.com/ethereum/go-ethereum/params"
)

func gasFuncPointer(f gasFunc) uintptr {
	return reflect.ValueOf(f).Pointer()
}

func TestArbitrumAmsterdamInstructionSet(t *testing.T) {
	for _, op := range []OpCode{DUPN, SWAPN, EXCHANGE} {
		if arbitrumAmsterdamInstructionSet[op].undefined {
			t.Errorf("%v is undefined in the Arbitrum Amsterdam set", op)
		}
		if !osakaInstructionSet[op].undefined {
			t.Errorf("%v is defined in the Osaka set", op)
		}
	}
	if !arbitrumAmsterdamInstructionSet[SLOTNUM].undefined {
		t.Error("SLOTNUM is defined in the Arbitrum Amsterdam set")
	}
	if amsterdamInstructionSet[SLOTNUM].undefined {
		t.Error("SLOTNUM is undefined in the Amsterdam set")
	}

	// The EIP-8037/8038 gas schedule is not part of the Arbitrum set.
	stateOps := []OpCode{SLOAD, SSTORE, CALL, CALLCODE, DELEGATECALL, STATICCALL, BALANCE, EXTCODESIZE, EXTCODEHASH, EXTCODECOPY, SELFDESTRUCT, CREATE, CREATE2}
	for _, op := range stateOps {
		got, want := arbitrumAmsterdamInstructionSet[op], osakaInstructionSet[op]
		if got.constantGas != want.constantGas {
			t.Errorf("%v constant gas: got %d, want Osaka's %d", op, got.constantGas, want.constantGas)
		}
		if gasFuncPointer(got.dynamicGas) != gasFuncPointer(want.dynamicGas) {
			t.Errorf("%v dynamic gas function differs from Osaka's", op)
		}
	}
	if gasFuncPointer(amsterdamInstructionSet[SLOAD].dynamicGas) == gasFuncPointer(osakaInstructionSet[SLOAD].dynamicGas) {
		t.Error("the Amsterdam set keeps Osaka's SLOAD gas function")
	}
}

func TestArbitrumAmsterdamLookupInstructionSet(t *testing.T) {
	arbitrum := &params.ChainConfig{
		LondonBlock:         big.NewInt(0),
		ArbitrumChainParams: params.ArbitrumChainParams{EnableArbOS: true},
	}
	rulesAt := func(arbosVersion uint64) params.Rules {
		return arbitrum.Rules(big.NewInt(1), true, 0, arbosVersion)
	}
	before, err := LookupInstructionSet(rulesAt(params.ArbosVersion_Amsterdam - 1))
	if err != nil {
		t.Fatal(err)
	}
	after, err := LookupInstructionSet(rulesAt(params.ArbosVersion_Amsterdam))
	if err != nil {
		t.Fatal(err)
	}
	if !before[EXCHANGE].undefined || after[EXCHANGE].undefined {
		t.Fatal("EXCHANGE must be enabled exactly at ArbOS 70")
	}
	if !after[SLOTNUM].undefined {
		t.Fatal("SLOTNUM is defined on Arbitrum")
	}

	vanilla := *params.MergedTestChainConfig
	vanilla.AmsterdamTime = new(uint64)
	upstream, err := LookupInstructionSet(vanilla.Rules(big.NewInt(1), true, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if upstream[SLOTNUM].undefined {
		t.Fatal("SLOTNUM is undefined on a non-Arbitrum Amsterdam chain")
	}
}
