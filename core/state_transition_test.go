// Copyright 2026 The go-ethereum Authors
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

package core

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

func TestFloorDataGas(t *testing.T) {
	addr1 := common.HexToAddress("0x1111111111111111111111111111111111111111")
	addr2 := common.HexToAddress("0x2222222222222222222222222222222222222222")
	key1 := common.HexToHash("0xaa")
	key2 := common.HexToHash("0xbb")

	tests := []struct {
		name       string
		amsterdam  bool
		data       []byte
		accessList types.AccessList
		want       uint64
	}{
		{
			name: "pre-amsterdam/empty",
			want: params.TxGas,
		},
		{
			name: "pre-amsterdam/zero-bytes-only",
			data: bytes.Repeat([]byte{0x00}, 100),
			// 100 zero tokens * 10 cost = 1000
			want: params.TxGas + 100*params.TxCostFloorPerToken,
		},
		{
			name: "pre-amsterdam/non-zero-bytes-only",
			data: bytes.Repeat([]byte{0xff}, 100),
			// 100 nz * 4 tokens * 10 cost = 4000
			want: params.TxGas + 100*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken,
		},
		{
			name: "pre-amsterdam/mixed",
			data: append(bytes.Repeat([]byte{0x00}, 50), bytes.Repeat([]byte{0xff}, 50)...),
			// 50 zero + 50*4 nz = 250 tokens * 10 = 2500
			want: params.TxGas + (50+50*params.TxTokenPerNonZeroByte)*params.TxCostFloorPerToken,
		},
		{
			name: "pre-amsterdam/access-list-ignored",
			data: bytes.Repeat([]byte{0xff}, 10),
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1, key2}},
			},
			// pre-amsterdam: floor calculation does not include access list
			want: params.TxGas + 10*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken,
		},
		{
			name:      "amsterdam/empty",
			amsterdam: true,
			// EIP-2780 anchors the floor to the reduced base cost.
			want: params.TxBaseCost2780,
		},
		{
			name:      "amsterdam/data-only",
			amsterdam: true,
			data:      bytes.Repeat([]byte{0x00}, 1024),
			// post-amsterdam: every byte = 4 tokens regardless of value
			want: params.TxBaseCost2780 + 1024*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
		{
			name:      "amsterdam/data-non-zero",
			amsterdam: true,
			data:      bytes.Repeat([]byte{0xff}, 1024),
			// same as zero data post-amsterdam
			want: params.TxBaseCost2780 + 1024*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
		{
			name:      "amsterdam/access-list-addresses-only",
			amsterdam: true,
			accessList: types.AccessList{
				{Address: addr1},
				{Address: addr2},
			},
			// 2 * 20 bytes * 4 tokens/byte * 16 cost/token
			want: params.TxBaseCost2780 + 2*common.AddressLength*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
		{
			name:      "amsterdam/access-list-with-storage-keys",
			amsterdam: true,
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1, key2}},
			},
			// 1 addr * 20 * 4 + 2 keys * 32 * 4 = 80 + 256 = 336 tokens * 16
			want: params.TxBaseCost2780 + (1*common.AddressLength+2*common.HashLength)*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
		{
			name:      "amsterdam/mixed",
			amsterdam: true,
			data:      bytes.Repeat([]byte{0xff}, 100),
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1}},
				{Address: addr2, StorageKeys: []common.Hash{key1, key2}},
			},
			// data: 100*4 = 400; addrs: 2*20*4 = 160; keys: 3*32*4 = 384; total = 944 * 16
			want: params.TxBaseCost2780 + (100*params.TxTokenPerNonZeroByte+2*common.AddressLength*params.TxTokenPerNonZeroByte+3*common.HashLength*params.TxTokenPerNonZeroByte)*params.TxCostFloorPerToken7976,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules := params.Rules{IsAmsterdam: tt.amsterdam, IsEIP2780: tt.amsterdam, IsEIP7976: tt.amsterdam, IsEIP7981: tt.amsterdam}
			got, err := FloorDataGas(rules, addr1, &addr1, new(uint256.Int), tt.data, tt.accessList)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("gas mismatch: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestIntrinsicGas(t *testing.T) {
	addr1 := common.HexToAddress("0x1111111111111111111111111111111111111111")
	addr2 := common.HexToAddress("0x2222222222222222222222222222222222222222")
	key1 := common.HexToHash("0xaa")
	key2 := common.HexToHash("0xbb")

	const (
		amsterdamAddressCost    = uint64(common.AddressLength) * params.TxCostFloorPerToken7976 * params.TxTokenPerNonZeroByte // 1280
		amsterdamStorageKeyCost = uint64(common.HashLength) * params.TxCostFloorPerToken7976 * params.TxTokenPerNonZeroByte    // 2048
	)

	tests := []struct {
		name        string
		data        []byte
		accessList  types.AccessList
		authList    []types.SetCodeAuthorization
		creation    bool
		isHomestead bool
		isEIP2028   bool
		isEIP3860   bool
		isAmsterdam bool
		value       *uint256.Int
		want        uint64
	}{
		{
			name: "frontier/empty-call",
			want: params.TxGas,
		},
		{
			name:        "frontier/contract-creation-pre-homestead",
			creation:    true,
			isHomestead: false,
			// pre-homestead, contract creation still uses TxGas
			want: params.TxGas,
		},
		{
			name:        "homestead/contract-creation",
			creation:    true,
			isHomestead: true,
			want:        params.TxGasContractCreation,
		},
		{
			name: "frontier/non-zero-data",
			data: bytes.Repeat([]byte{0xff}, 100),
			// 100 nz bytes * 68 (frontier)
			want: params.TxGas + 100*params.TxDataNonZeroGasFrontier,
		},
		{
			name:      "istanbul/non-zero-data",
			data:      bytes.Repeat([]byte{0xff}, 100),
			isEIP2028: true,
			// 100 nz bytes * 16 (post-EIP2028)
			want: params.TxGas + 100*params.TxDataNonZeroGasEIP2028,
		},
		{
			name:      "istanbul/zero-data",
			data:      bytes.Repeat([]byte{0x00}, 100),
			isEIP2028: true,
			// 100 zero bytes * 4
			want: params.TxGas + 100*params.TxDataZeroGas,
		},
		{
			name:      "istanbul/mixed-data",
			data:      append(bytes.Repeat([]byte{0x00}, 50), bytes.Repeat([]byte{0xff}, 50)...),
			isEIP2028: true,
			want:      params.TxGas + 50*params.TxDataZeroGas + 50*params.TxDataNonZeroGasEIP2028,
		},
		{
			name:        "shanghai/init-code-word-gas",
			data:        bytes.Repeat([]byte{0x00}, 64), // 2 words
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isEIP3860:   true,
			// TxGasContractCreation + 64 zero bytes * 4 + 2 words * 2
			want: params.TxGasContractCreation + 64*params.TxDataZeroGas + 2*params.InitCodeWordGas,
		},
		{
			name:        "shanghai/init-code-non-multiple-of-32",
			data:        bytes.Repeat([]byte{0x00}, 33), // 2 words (rounded up)
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isEIP3860:   true,
			want:        params.TxGasContractCreation + 33*params.TxDataZeroGas + 2*params.InitCodeWordGas,
		},
		{
			name: "berlin/access-list",
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1, key2}},
				{Address: addr2, StorageKeys: []common.Hash{key1}},
			},
			isEIP2028: true,
			// 2 addrs * 2400 + 3 keys * 1900
			want: params.TxGas + 2*params.TxAccessListAddressGas + 3*params.TxAccessListStorageKeyGas,
		},
		{
			name: "amsterdam/access-list-extra-cost",
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1, key2}},
				{Address: addr2, StorageKeys: []common.Hash{key1}},
			},
			isEIP2028:   true,
			isAmsterdam: true,
			// EIP-2780: zero-value call base is TxBaseCost + ColdAccountAccess
			// (15,000); the recipient touch is charged at the cold rate
			// unconditionally at the intrinsic phase. Plus base access-list
			// charge + EIP-7981 extra.
			want: params.TxBaseCost2780 + params.ColdAccountAccessAmsterdam +
				2*params.TxAccessListAddressGasAmsterdam + 3*params.TxAccessListStorageKeyGasAmsterdam +
				2*amsterdamAddressCost + 3*amsterdamStorageKeyCost,
		},
		{
			name: "prague/auth-list",
			authList: []types.SetCodeAuthorization{
				{Address: addr1},
				{Address: addr2},
				{Address: addr1},
			},
			isEIP2028: true,
			// 3 auths * 25000 (pre-Amsterdam: CallNewAccountGas per auth tuple)
			want: params.TxGas + 3*params.CallNewAccountGas,
		},
		{
			name:        "amsterdam/contract-creation-empty",
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isAmsterdam: true,
			// EIP-2780: creation execution gas is TxBaseCost + CreateAccess (23,000);
			// the new-account state charge is applied at runtime.
			want: params.TxBaseCost2780 + params.CreateAccessAmsterdam,
		},
		{
			name:        "amsterdam/contract-creation-init-code",
			data:        bytes.Repeat([]byte{0x00}, 64), // 2 words of init code
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isEIP3860:   true, // Shanghai gates init-code word gas
			isAmsterdam: true,
			want: params.TxBaseCost2780 + params.CreateAccessAmsterdam +
				64*params.TxDataZeroGas + 2*params.InitCodeWordGas,
		},
		{
			name: "amsterdam/contract-creation-with-access-list",
			data: bytes.Repeat([]byte{0xff}, 32), // 1 word of non-zero init code
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1}},
			},
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isEIP3860:   true,
			isAmsterdam: true,
			want: params.TxBaseCost2780 + params.CreateAccessAmsterdam +
				32*params.TxDataNonZeroGasEIP2028 + 1*params.InitCodeWordGas +
				1*params.TxAccessListAddressGasAmsterdam + 1*params.TxAccessListStorageKeyGasAmsterdam +
				1*amsterdamAddressCost + 1*amsterdamStorageKeyCost,
		},
		{
			name: "amsterdam/combined",
			data: bytes.Repeat([]byte{0xff}, 100),
			accessList: types.AccessList{
				{Address: addr1, StorageKeys: []common.Hash{key1}},
			},
			authList: []types.SetCodeAuthorization{
				{Address: addr2},
			},
			isEIP2028:   true,
			isAmsterdam: true,
			// EIP-2780: the recipient touch and the per-authorization authority
			// access (priced into ExecutionPerAuthBaseCost) are both charged at the
			// cold rate unconditionally at the intrinsic phase; the account leaf
			// and indicator bytes are charged at runtime.
			want: params.TxBaseCost2780 + params.ColdAccountAccessAmsterdam +
				100*params.TxDataNonZeroGasEIP2028 +
				1*params.TxAccessListAddressGasAmsterdam + 1*params.TxAccessListStorageKeyGasAmsterdam +
				1*amsterdamAddressCost + 1*amsterdamStorageKeyCost +
				1*params.ExecutionPerAuthBaseCost,
		},
		{
			name:        "amsterdam/value-transfer-call",
			isEIP2028:   true,
			isAmsterdam: true,
			value:       uint256.NewInt(1),
			// EIP-2780: TxBaseCost + ColdAccountAccess + TransferLogCost + TxValueCost = 21,000.
			want: params.TxBaseCost2780 + params.ColdAccountAccessAmsterdam +
				params.TxValueCost2780,
		},
		{
			name:        "amsterdam/value-bearing-contract-creation",
			creation:    true,
			isHomestead: true,
			isEIP2028:   true,
			isAmsterdam: true,
			value:       uint256.NewInt(1),
			// EIP-2780: TxBaseCost + CreateAccess + TransferLogCost = 24,756;
			// the new-account state charge is applied at runtime.
			want: params.TxBaseCost2780 + params.CreateAccessAmsterdam,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules := params.Rules{
				IsHomestead: tt.isHomestead,
				IsIstanbul:  tt.isEIP2028,
				IsShanghai:  tt.isEIP3860,
				IsAmsterdam: tt.isAmsterdam,
				IsEIP2780:   tt.isAmsterdam,
				IsEIP7981:   tt.isAmsterdam,
				IsEIP8038:   tt.isAmsterdam,
			}
			var to *common.Address
			if !tt.creation {
				to = &addr1
			}
			got, err := IntrinsicGas(tt.data, tt.accessList, tt.authList,
				common.Address{}, to, tt.value, rules)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("gas mismatch: got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestMessageRunContextPredicates pins down the predicate matrix for every
// MessageRunContext constructor. The split between messageSequencingMode
// (filterable) and messageDelayedSequencingMode (not filterable) is the whole
// point of this type, so a regression that e.g. makes IsSequencing return true
// for a delayed context would silently break censorship-resistance for Stylus
// page-limit filtering in arbos/programs/api.go.
func TestMessageRunContextPredicates(t *testing.T) {
	type predicates struct {
		isCommitMode              bool
		isSequencing              bool
		isDelayedSequencing       bool
		isExecutedOnChain         bool
		isGasEstimation           bool
		isEthcall                 bool
		isRecording               bool
		isNonMutating             bool
		expectedMetric            string
		expectNonEmptyWasmTargets bool
		expectedCacheTag          uint32
	}

	tests := []struct {
		name string
		ctx  *MessageRunContext
		want predicates
	}{
		{
			name: "commit",
			ctx:  NewMessageCommitContext(nil),
			want: predicates{
				isCommitMode:              true,
				isExecutedOnChain:         true,
				expectedMetric:            "commit_runmode",
				expectNonEmptyWasmTargets: true,
				expectedCacheTag:          1,
			},
		},
		{
			name: "sequencing",
			ctx:  NewMessageSequencingContext(nil),
			want: predicates{
				isCommitMode:              true,
				isSequencing:              true,
				isExecutedOnChain:         true,
				expectedMetric:            "sequencing_runmode",
				expectNonEmptyWasmTargets: true,
				expectedCacheTag:          1,
			},
		},
		{
			name: "delayed_sequencing",
			ctx:  NewMessageDelayedSequencingContext(nil),
			want: predicates{
				isCommitMode:              true,
				isDelayedSequencing:       true,
				isExecutedOnChain:         true,
				expectedMetric:            "delayed_sequencing_runmode",
				expectNonEmptyWasmTargets: true,
				expectedCacheTag:          1,
			},
		},
		{
			name: "replay",
			ctx:  NewMessageReplayContext(),
			want: predicates{
				isExecutedOnChain:         true,
				expectedMetric:            "replay_runmode",
				expectNonEmptyWasmTargets: true,
			},
		},
		{
			name: "recording",
			ctx:  NewMessageRecordingContext(nil),
			want: predicates{
				isExecutedOnChain:         true,
				isRecording:               true,
				expectedMetric:            "recording_runmode",
				expectNonEmptyWasmTargets: true,
			},
		},
		{
			name: "ethcall",
			ctx:  NewMessageEthcallContext(),
			want: predicates{
				isEthcall:                 true,
				isNonMutating:             true,
				expectedMetric:            "eth_call_runmode",
				expectNonEmptyWasmTargets: true,
			},
		},
		{
			name: "gas_estimation",
			ctx:  NewMessageGasEstimationContext(),
			want: predicates{
				isGasEstimation:           true,
				isNonMutating:             true,
				expectedMetric:            "gas_estimation_runmode",
				expectNonEmptyWasmTargets: true,
			},
		},
	}

	metricNames := make(map[string]struct{}, len(tests))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ctx.IsCommitMode(); got != tt.want.isCommitMode {
				t.Errorf("IsCommitMode() = %v, want %v", got, tt.want.isCommitMode)
			}
			if got := tt.ctx.IsSequencing(); got != tt.want.isSequencing {
				t.Errorf("IsSequencing() = %v, want %v", got, tt.want.isSequencing)
			}
			if got := tt.ctx.IsDelayedSequencing(); got != tt.want.isDelayedSequencing {
				t.Errorf("IsDelayedSequencing() = %v, want %v", got, tt.want.isDelayedSequencing)
			}
			if got := tt.ctx.IsExecutedOnChain(); got != tt.want.isExecutedOnChain {
				t.Errorf("IsExecutedOnChain() = %v, want %v", got, tt.want.isExecutedOnChain)
			}
			if got := tt.ctx.IsGasEstimation(); got != tt.want.isGasEstimation {
				t.Errorf("IsGasEstimation() = %v, want %v", got, tt.want.isGasEstimation)
			}
			if got := tt.ctx.IsEthcall(); got != tt.want.isEthcall {
				t.Errorf("IsEthcall() = %v, want %v", got, tt.want.isEthcall)
			}
			if got := tt.ctx.IsRecording(); got != tt.want.isRecording {
				t.Errorf("IsRecording() = %v, want %v", got, tt.want.isRecording)
			}
			if got := tt.ctx.IsNonMutating(); got != tt.want.isNonMutating {
				t.Errorf("IsNonMutating() = %v, want %v", got, tt.want.isNonMutating)
			}
			if got := tt.ctx.RunModeMetricName(); got != tt.want.expectedMetric {
				t.Errorf("RunModeMetricName() = %q, want %q", got, tt.want.expectedMetric)
			}
			if got := tt.ctx.WasmCacheTag(); got != tt.want.expectedCacheTag {
				t.Errorf("WasmCacheTag() = %d, want %d", got, tt.want.expectedCacheTag)
			}
			if gotNonEmpty := len(tt.ctx.WasmTargets()) > 0; gotNonEmpty != tt.want.expectNonEmptyWasmTargets {
				t.Errorf("len(WasmTargets()) non-empty = %v, want %v", gotNonEmpty, tt.want.expectNonEmptyWasmTargets)
			}

			if _, dup := metricNames[tt.want.expectedMetric]; dup {
				t.Errorf("duplicate RunModeMetricName: %q", tt.want.expectedMetric)
			}
			metricNames[tt.want.expectedMetric] = struct{}{}
		})
	}

	// Mutual exclusion: a sequencing context must not also be a delayed-sequencing
	// context, and vice versa. This is the invariant that api.go's FilterTx guard
	// relies on.
	seq := NewMessageSequencingContext(nil)
	del := NewMessageDelayedSequencingContext(nil)
	if seq.IsDelayedSequencing() {
		t.Error("NewMessageSequencingContext must not satisfy IsDelayedSequencing")
	}
	if del.IsSequencing() {
		t.Error("NewMessageDelayedSequencingContext must not satisfy IsSequencing")
	}
}

// endTxNowHook ends the state transition immediately from StartTxHook while
// reporting nonzero gas, mimicking Arbitrum's submit-retryable path.
type endTxNowHook struct {
	vm.DefaultTxProcessor
	gas uint64
}

func (h endTxNowHook) StartTxHook() (bool, uint64, error, []byte) {
	return true, h.gas, nil, nil
}

// TestEndTxNowGasPoolAccounting checks that gas reported by an endTxNow
// transaction (e.g. an Arbitrum retryable submission) is accounted for
// consistently in the block gas pool: gp.Used() feeds ProcessResult.GasUsed
// (validated against header.GasUsed in ValidateState) and gp.CumulativeUsed()
// feeds receipt.CumulativeGasUsed, so both must include the hook's gas.
func TestEndTxNowGasPoolAccounting(t *testing.T) {
	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	header := &types.Header{
		Difficulty: common.Big0,
		Number:     common.Big0,
		BaseFee:    common.Big0,
	}
	evm := vm.NewEVM(NewEVMBlockContext(header, nil, &common.Address{}), statedb, params.TestChainConfig, vm.Config{})

	const hookGas = 50_000
	evm.ProcessingHook = endTxNowHook{gas: hookGas}

	to := common.HexToAddress("0x000000000000000000000000000000000000aaaa")
	msg := &Message{
		From:      params.SystemAddress,
		To:        &to,
		Value:     common.U2560,
		GasLimit:  1_000_000,
		GasPrice:  common.U2560,
		GasFeeCap: common.U2560,
		GasTipCap: common.U2560,
	}
	gp := NewGasPool(30_000_000)

	res, err := ApplyMessage(evm, msg, gp)
	if err != nil {
		t.Fatalf("failed to apply message: %v", err)
	}
	if res.UsedGas != hookGas {
		t.Errorf("result.UsedGas = %v, want %v", res.UsedGas, hookGas)
	}
	if gp.CumulativeUsed() != hookGas {
		t.Errorf("gp.CumulativeUsed() = %v, want %v", gp.CumulativeUsed(), hookGas)
	}
	if gp.Used() != hookGas {
		t.Errorf("gp.Used() = %v, want %v (endTxNow gas missing from pool accounting)", gp.Used(), hookGas)
	}
}
