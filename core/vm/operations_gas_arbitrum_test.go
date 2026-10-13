package vm

import (
	"errors"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

func newArbitrumAmsterdamTestEVM(t *testing.T, arbosVersion uint64) (*EVM, *stateReadRecordingStateDB) {
	t.Helper()

	innerStateDB, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	stateDB := &stateReadRecordingStateDB{StateDB: innerStateDB}
	random := common.Hash{}
	blockCtx := BlockContext{
		CanTransfer:      func(StateDB, common.Address, *uint256.Int) bool { return true },
		Transfer:         func(StateDB, common.Address, common.Address, *uint256.Int, *params.Rules) {},
		BlockNumber:      big.NewInt(1),
		Random:           &random,
		ArbOSVersion:     arbosVersion,
		CostPerStateByte: params.CostPerStateByte,
	}
	chainConfig := *params.TestChainConfig
	chainConfig.ArbitrumChainParams = params.ArbitrumChainParams{
		EnableArbOS:         true,
		InitialArbOSVersion: arbosVersion,
	}
	evm := NewEVM(blockCtx, stateDB, &chainConfig, Config{})
	if !evm.chainRules.IsArbitrum {
		t.Fatal("expected Arbitrum chain rules")
	}
	wantAmsterdam := arbosVersion >= params.ArbosVersion_Amsterdam
	if evm.chainRules.IsAmsterdam != wantAmsterdam {
		t.Fatalf("unexpected Amsterdam rule at ArbOS %d: got %v, want %v", arbosVersion, evm.chainRules.IsAmsterdam, wantAmsterdam)
	}
	return evm, stateDB
}

// gasBreakdown makes expected gas values readable in tables without hiding
// their numeric values behind protocol constants.
type gasBreakdown struct {
	computation   uint64
	storageRead   uint64
	storageWrite  uint64
	storageGrowth uint64
	stateGas      uint64 // EIP-8037 state-creation side channel
}

func (g gasBreakdown) gasCosts() GasCosts {
	return GasCosts{
		ExecutionGas: g.computation + g.storageRead + g.storageWrite + g.storageGrowth,
		StateGas:     g.stateGas,
	}
}

func TestArbitrumAmsterdamGasFailureOrdering(t *testing.T) {
	var (
		caller          = common.Address{1}
		contractAddress = common.Address{2}
		targetAddress   = common.Address{3}
		slot            = common.Hash{4}
	)
	type expectation struct {
		gas   GasCosts
		err   error
		reads []stateRead
	}
	tests := []struct {
		name    string
		gasFunc gasFunc
		setup   func(*EVM, *stateReadRecordingStateDB, *Contract, *Stack)
		pre     expectation
		post    expectation
	}{
		{
			name:    "read-only legacy SSTORE",
			gasFunc: gasSStore,
			setup: func(evm *EVM, _ *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(slot.Bytes()))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: params.SstoreResetGas},
				reads: []stateRead{{method: "GetStateAndCommittedState", address: contractAddress}},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only EIP-2200 SSTORE",
			gasFunc: gasSStoreEIP2200,
			setup: func(evm *EVM, _ *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(slot.Bytes()))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: params.SloadGasEIP2200},
				reads: []stateRead{{method: "GetStateAndCommittedState", address: contractAddress}},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only EIP-2929 SSTORE",
			gasFunc: gasSStoreEIP2929,
			setup: func(evm *EVM, stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stateDB.AddSlotToAccessList(contractAddress, slot)
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(slot.Bytes()))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: params.WarmStorageReadCostEIP2929},
				reads: []stateRead{{method: "GetStateAndCommittedState", address: contractAddress}},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only CALL with value",
			gasFunc: gasCall,
			setup: func(evm *EVM, stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: params.CallValueTransferGas},
				reads: []stateRead{{method: "Empty", address: targetAddress}},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only legacy SELFDESTRUCT",
			gasFunc: gasSelfdestruct,
			setup: func(evm *EVM, _ *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
			},
			pre: expectation{
				gas: GasCosts{ExecutionGas: params.SelfdestructGasEIP150},
				reads: []stateRead{
					{method: "Empty", address: targetAddress},
					{method: "GetBalance", address: contractAddress},
					{method: "HasSelfDestructed", address: contractAddress},
				},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only EIP-2929 SELFDESTRUCT",
			gasFunc: gasSelfdestructEIP2929,
			setup: func(evm *EVM, stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
			},
			pre: expectation{
				reads: []stateRead{
					{method: "Empty", address: targetAddress},
					{method: "GetBalance", address: contractAddress},
					{method: "HasSelfDestructed", address: contractAddress},
				},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "read-only EIP-7702 CALL with value",
			gasFunc: gasCallEIP7702,
			setup: func(evm *EVM, stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				evm.readOnly = true
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				gas: GasCosts{ExecutionGas: params.CallValueTransferGas},
				reads: []stateRead{
					{method: "Empty", address: targetAddress},
					{method: "GetCode", address: targetAddress},
				},
			},
			post: expectation{err: ErrWriteProtection},
		},
		{
			name:    "gas-starved CALL",
			gasFunc: gasCall,
			setup: func(_ *EVM, stateDB *stateReadRecordingStateDB, contract *Contract, stack *Stack) {
				contract.Gas = NewGasBudget(params.CallValueTransferGas-1, 0)
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: params.CallValueTransferGas},
				reads: []stateRead{{method: "Empty", address: targetAddress}},
			},
			post: expectation{err: ErrOutOfGas},
		},
		{
			name:    "gas-starved EIP-2929 SELFDESTRUCT",
			gasFunc: gasSelfdestructEIP2929,
			setup: func(_ *EVM, _ *stateReadRecordingStateDB, contract *Contract, stack *Stack) {
				contract.Gas = NewGasBudget(params.ColdAccountAccessCostEIP2929-1, 0)
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
			},
			pre: expectation{
				gas: GasCosts{ExecutionGas: params.ColdAccountAccessCostEIP2929},
				reads: []stateRead{
					{method: "Empty", address: targetAddress},
					{method: "GetBalance", address: contractAddress},
					{method: "HasSelfDestructed", address: contractAddress},
				},
			},
			post: expectation{err: ErrOutOfGas},
		},
		{
			name: "gas-starved EIP-7702 resolution",
			gasFunc: makeCallVariantGasCallEIP7702(func(*EVM, *Contract, *Stack, *Memory, uint64) (uint64, error) {
				return 1, nil
			}, params.ColdAccountAccessCostEIP2929),
			setup: func(_ *EVM, stateDB *stateReadRecordingStateDB, contract *Contract, stack *Stack) {
				contract.Gas = GasBudget{}
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				gas:   GasCosts{ExecutionGas: 1},
				reads: []stateRead{{method: "GetCode", address: targetAddress}},
			},
			post: expectation{err: ErrOutOfGas},
		},
		{
			name: "EIP-7702 intrinsic error compensation",
			gasFunc: makeCallVariantGasCallEIP7702(func(*EVM, *Contract, *Stack, *Memory, uint64) (uint64, error) {
				return 0, ErrGasUintOverflow
			}, params.ColdAccountAccessCostEIP2929),
			setup: func(_ *EVM, stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				err:   ErrGasUintOverflow,
				reads: []stateRead{{method: "GetCode", address: targetAddress}},
			},
			post: expectation{err: ErrGasUintOverflow},
		},
	}
	forks := []struct {
		name         string
		arbosVersion uint64
		post         bool
	}{
		{name: "ArbOS 69", arbosVersion: params.ArbosVersion_Amsterdam - 1},
		{name: "ArbOS 70", arbosVersion: params.ArbosVersion_Amsterdam, post: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, fork := range forks {
				t.Run(fork.name, func(t *testing.T) {
					evm, stateDB := newArbitrumAmsterdamTestEVM(t, fork.arbosVersion)
					stateDB.CreateAccount(contractAddress)
					contract := NewContract(caller, contractAddress, new(uint256.Int), NewGasBudget(100_000, 0), nil)
					stack := newStackForTesting()
					test.setup(evm, stateDB, contract, stack)
					stateDB.reads = nil

					gotGas, gotErr := test.gasFunc(evm, contract, stack, NewMemory(), 0)
					want := test.pre
					if fork.post {
						want = test.post
					}
					if want.err == nil {
						if gotErr != nil {
							t.Fatalf("unexpected error: got %v, want nil", gotErr)
						}
					} else if !errors.Is(gotErr, want.err) {
						t.Fatalf("unexpected error: got %v, want %v", gotErr, want.err)
					}
					if gotGas != want.gas {
						t.Fatalf("unexpected gas: got %v, want %v", gotGas, want.gas)
					}
					if !reflect.DeepEqual(stateDB.reads, want.reads) {
						t.Fatalf("unexpected state reads: got %#v, want %#v", stateDB.reads, want.reads)
					}
				})
			}
		})
	}
}

func TestArbitrumAmsterdamGasSuccess(t *testing.T) {
	var (
		caller          = common.Address{1}
		contractAddress = common.Address{2}
		targetAddress   = common.Address{3}
		slot            = common.Hash{4}
	)
	tests := []struct {
		name      string
		opcode    OpCode
		setup     func(*stateReadRecordingStateDB, *Contract, *Stack)
		pre       gasBreakdown
		post      gasBreakdown
		wantReads []stateRead
		postReads []stateRead // overrides wantReads post-Amsterdam when set
	}{
		{
			name:   "warm SSTORE creates slot",
			opcode: SSTORE,
			setup: func(stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				stateDB.AddSlotToAccessList(contractAddress, slot)
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(slot.Bytes()))
			},
			pre: gasBreakdown{
				storageGrowth: 20_000, // SstoreSetGasEIP2200
			},
			post: gasBreakdown{
				// EIP-8037 moves slot creation to the state-gas side channel.
				computation:  params.WarmStorageAccessAmsterdam,                    // 100
				storageWrite: params.StorageWriteAmsterdam,                         // 10,000
				stateGas:     params.StorageCreationSize * params.CostPerStateByte, // 97,920
			},
			wantReads: []stateRead{{method: "GetStateAndCommittedState", address: contractAddress}},
		},
		{
			name:   "warm CALL transfers value",
			opcode: CALL,
			setup: func(stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int)) // Request no forwarded gas.
			},
			pre: gasBreakdown{
				computation: 9_000, // CallValueTransferGas
			},
			post: gasBreakdown{
				computation: params.CallValueTransferAmsterdam, // 10,300
			},
			wantReads: []stateRead{
				{method: "Empty", address: targetAddress},
				{method: "GetCode", address: targetAddress},
			},
			// EIP-8037 checks delegation before the new-account state charge.
			postReads: []stateRead{
				{method: "GetCode", address: targetAddress},
				{method: "Empty", address: targetAddress},
			},
		},
		{
			name:   "cold CALL transfers value and creates account",
			opcode: CALL,
			setup: func(_ *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				stack.push(uint256.NewInt(1))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int)) // Request no forwarded gas.
			},
			pre: gasBreakdown{
				computation:   9_000,  // CallValueTransferGas
				storageRead:   2_500,  // ColdAccountAccessCostEIP2929 - WarmStorageReadCostEIP2929
				storageGrowth: 25_000, // CallNewAccountGas
			},
			post: gasBreakdown{
				// EIP-8038 drops CallNewAccountGas; the account-creation state
				// gas is charged directly against the contract budget by the
				// gas function and is not part of its returned cost.
				computation: params.CallValueTransferAmsterdam,                                     // 10,300
				storageRead: params.ColdAccountAccessAmsterdam - params.WarmStorageReadCostEIP2929, // 2,900
			},
			wantReads: []stateRead{
				{method: "Empty", address: targetAddress},
				{method: "GetCode", address: targetAddress},
			},
			// EIP-8037 checks delegation before the new-account state charge.
			postReads: []stateRead{
				{method: "GetCode", address: targetAddress},
				{method: "Empty", address: targetAddress},
			},
		},
		{
			name:   "cold SELFDESTRUCT creates beneficiary",
			opcode: SELFDESTRUCT,
			setup: func(stateDB *stateReadRecordingStateDB, _ *Contract, stack *Stack) {
				stateDB.AddBalance(contractAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
			},
			pre: gasBreakdown{
				storageRead:   2_600,  // ColdAccountAccessCostEIP2929
				storageGrowth: 25_000, // CreateBySelfdestructGas
			},
			post: gasBreakdown{
				// EIP-8037 moves beneficiary creation to the state-gas side channel.
				storageRead:  params.ColdAccountAccessAmsterdam,                    // 3,000
				storageWrite: params.AccountWriteAmsterdam,                         // 8,000
				stateGas:     params.AccountCreationSize * params.CostPerStateByte, // 183,600
			},
			wantReads: []stateRead{
				{method: "Empty", address: targetAddress},
				{method: "GetBalance", address: contractAddress},
			},
		},
	}
	forks := []struct {
		name         string
		arbosVersion uint64
		post         bool
	}{
		{name: "ArbOS 69", arbosVersion: params.ArbosVersion_Amsterdam - 1},
		{name: "ArbOS 70", arbosVersion: params.ArbosVersion_Amsterdam, post: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, fork := range forks {
				t.Run(fork.name, func(t *testing.T) {
					evm, stateDB := newArbitrumAmsterdamTestEVM(t, fork.arbosVersion)
					stateDB.CreateAccount(contractAddress)
					// Large enough for the EIP-8037 account-creation state gas
					// (183,600) that the CALL gas function charges directly
					// against the contract budget.
					contract := NewContract(caller, contractAddress, new(uint256.Int), NewGasBudget(300_000, 0), nil)
					stack := newStackForTesting()
					test.setup(stateDB, contract, stack)
					stateDB.reads = nil

					gotGas, err := evm.table[test.opcode].dynamicGas(evm, contract, stack, NewMemory(), 0)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					want, wantReads := test.pre, test.wantReads
					if fork.post {
						want = test.post
						if test.postReads != nil {
							wantReads = test.postReads
						}
					}
					if wantGas := want.gasCosts(); gotGas != wantGas {
						t.Fatalf("unexpected gas: got %v, want %v", gotGas, wantGas)
					}
					if !reflect.DeepEqual(stateDB.reads, wantReads) {
						t.Fatalf("unexpected state reads: got %#v, want %#v", stateDB.reads, wantReads)
					}
				})
			}
		})
	}
}

func callWithValueCode(target common.Address, callGas uint16) []byte {
	code := []byte{
		byte(PUSH1), 0, // return size
		byte(PUSH1), 0, // return offset
		byte(PUSH1), 0, // input size
		byte(PUSH1), 0, // input offset
		byte(PUSH1), 1, // value
		byte(PUSH20),
	}
	code = append(code, target.Bytes()...)
	return append(code,
		byte(PUSH2), byte(callGas>>8), byte(callGas),
		byte(CALL), byte(STOP),
	)
}

func TestArbitrumAmsterdamCallFailureOrdering(t *testing.T) {
	var (
		caller          = common.Address{1}
		contractAddress = common.Address{2}
		targetAddress   = common.Address{3}
		slot            = common.Hash{}
	)
	const defaultGasLimit = uint64(100_000)
	type expectation struct {
		err         error
		errContains string
		reads       []stateRead
	}
	tests := []struct {
		name         string
		code         []byte
		gasLimit     uint64
		static       bool
		prepare      func(*stateReadRecordingStateDB)
		relevantRead func(stateRead) bool
		pre          expectation
		post         expectation
	}{
		{
			name: "read-only SSTORE",
			code: []byte{
				byte(PUSH1), 0,
				byte(PUSH1), 0,
				byte(SSTORE),
				byte(STOP),
			},
			gasLimit: defaultGasLimit,
			static:   true,
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.AddSlotToAccessList(contractAddress, slot)
			},
			relevantRead: func(read stateRead) bool {
				return read.method == "GetStateAndCommittedState" && read.address == contractAddress
			},
			pre: expectation{
				err:         ErrWriteProtection,
				errContains: ErrWriteProtection.Error(),
				reads:       []stateRead{{method: "GetStateAndCommittedState", address: contractAddress}},
			},
			post: expectation{err: ErrOutOfGas, errContains: ErrWriteProtection.Error()},
		},
		{
			name:     "read-only CALL with value",
			code:     callWithValueCode(targetAddress, 0),
			gasLimit: defaultGasLimit,
			static:   true,
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
			},
			relevantRead: func(read stateRead) bool { return read.address == targetAddress },
			pre: expectation{
				err:         ErrWriteProtection,
				errContains: ErrWriteProtection.Error(),
				reads: []stateRead{
					{method: "Empty", address: targetAddress},
					{method: "GetCode", address: targetAddress},
				},
			},
			post: expectation{err: ErrOutOfGas, errContains: ErrWriteProtection.Error()},
		},
		{
			name:     "read-only SELFDESTRUCT",
			code:     append(append([]byte{byte(PUSH20)}, targetAddress.Bytes()...), byte(SELFDESTRUCT)),
			gasLimit: defaultGasLimit,
			static:   true,
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
			},
			relevantRead: func(read stateRead) bool {
				return read.method == "Empty" && read.address == targetAddress
			},
			pre: expectation{
				err:         ErrWriteProtection,
				errContains: ErrWriteProtection.Error(),
				reads:       []stateRead{{method: "Empty", address: targetAddress}},
			},
			post: expectation{err: ErrOutOfGas, errContains: ErrWriteProtection.Error()},
		},
		{
			name: "gas-starved CALL",
			code: callWithValueCode(targetAddress, 0),
			// Seven PUSH instructions and the warm CALL constant cost leave one
			// less gas than the value-transfer intrinsic cost.
			gasLimit: params.CallValueTransferGas - 1 + 7*GasFastestStep + params.WarmStorageReadCostEIP2929,
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
			},
			relevantRead: func(read stateRead) bool { return read.address == targetAddress },
			pre: expectation{err: ErrOutOfGas, reads: []stateRead{
				{method: "Empty", address: targetAddress},
				{method: "GetCode", address: targetAddress},
			}},
			post: expectation{err: ErrOutOfGas},
		},
	}
	forks := []struct {
		name         string
		arbosVersion uint64
		post         bool
	}{
		{name: "ArbOS 69", arbosVersion: params.ArbosVersion_Amsterdam - 1},
		{name: "ArbOS 70", arbosVersion: params.ArbosVersion_Amsterdam, post: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, fork := range forks {
				t.Run(fork.name, func(t *testing.T) {
					evm, stateDB := newArbitrumAmsterdamTestEVM(t, fork.arbosVersion)
					stateDB.CreateAccount(caller)
					stateDB.CreateAccount(contractAddress)
					stateDB.SetCode(contractAddress, test.code, tracing.CodeChangeUnspecified)
					stateDB.AddBalance(contractAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
					test.prepare(stateDB)
					stateDB.reads = nil

					var (
						leftOverGas GasBudget
						err         error
					)
					if test.static {
						_, leftOverGas, err = evm.StaticCall(caller, contractAddress, nil, NewGasBudget(test.gasLimit, 0))
					} else {
						_, leftOverGas, err = evm.Call(caller, contractAddress, nil, NewGasBudget(test.gasLimit, 0), new(uint256.Int))
					}
					want := test.pre
					if fork.post {
						want = test.post
					}
					if !errors.Is(err, want.err) {
						t.Fatalf("unexpected error: got %v, want %v", err, want.err)
					}
					if want.errContains != "" && !strings.Contains(err.Error(), want.errContains) {
						t.Fatalf("unexpected error text: got %q, want it to contain %q", err, want.errContains)
					}
					if leftOverGas.ExecutionGas != 0 {
						t.Fatalf("unexpected leftover gas: got %d, want 0", leftOverGas.ExecutionGas)
					}
					var relevantReads []stateRead
					for _, read := range stateDB.reads {
						if test.relevantRead(read) {
							relevantReads = append(relevantReads, read)
						}
					}
					if !reflect.DeepEqual(relevantReads, want.reads) {
						t.Fatalf("unexpected relevant state reads: got %#v, want %#v (all reads: %#v)", relevantReads, want.reads, stateDB.reads)
					}
				})
			}
		})
	}
}

func TestArbitrumAmsterdamCallSuccess(t *testing.T) {
	var (
		caller          = common.Address{1}
		contractAddress = common.Address{2}
		targetAddress   = common.Address{3}
		slot            = common.Hash{}
	)
	// Large enough to cover EIP-8037 state gas spilling into regular gas when
	// the call starts with an empty state-gas reservoir.
	const gasLimit = uint64(200_000)
	tests := []struct {
		name    string
		code    []byte
		prepare func(*stateReadRecordingStateDB)
		pre     gasBreakdown
		post    gasBreakdown
		verify  func(*testing.T, *stateReadRecordingStateDB)
	}{
		{
			name: "SSTORE creates warm slot",
			code: []byte{
				byte(PUSH1), 1,
				byte(PUSH1), 0,
				byte(SSTORE),
				byte(STOP),
			},
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.AddSlotToAccessList(contractAddress, slot)
			},
			pre: gasBreakdown{
				computation:   6,      // Two PUSH instructions at 3 gas each.
				storageGrowth: 20_000, // SSTORE zero-to-nonzero cost.
			},
			post: gasBreakdown{
				// EIP-8037 moves slot creation to the state-gas side channel.
				computation:  6 + params.WarmStorageAccessAmsterdam,                // Two PUSH instructions at 3 gas each + warm slot access.
				storageWrite: params.StorageWriteAmsterdam,                         // 10,000
				stateGas:     params.StorageCreationSize * params.CostPerStateByte, // 97,920
			},
			verify: func(t *testing.T, stateDB *stateReadRecordingStateDB) {
				if got := stateDB.GetState(contractAddress, slot); got != common.HexToHash("0x01") {
					t.Fatalf("unexpected stored value: got %v, want 0x01", got)
				}
			},
		},
		{
			name: "CALL transfers value to warm account",
			code: callWithValueCode(targetAddress, 0),
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
			},
			pre: gasBreakdown{
				// Seven PUSHes (21) + warm CALL (100) + value transfer (9,000)
				// - the unused CALL stipend returned by the empty callee (2,300).
				computation: 6_821,
			},
			post: gasBreakdown{
				// Seven PUSHes (21) + warm CALL (100) + value transfer (10,300)
				// - the unused CALL stipend returned by the empty callee (2,300).
				computation: 21 + 100 + params.CallValueTransferAmsterdam - params.CallStipend,
			},
		},
		{
			name: "SELFDESTRUCT uses warm existing beneficiary",
			code: append(append([]byte{byte(PUSH20)}, targetAddress.Bytes()...), byte(SELFDESTRUCT)),
			prepare: func(stateDB *stateReadRecordingStateDB) {
				stateDB.CreateAccount(targetAddress)
				stateDB.AddBalance(targetAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				stateDB.AddAddressToAccessList(targetAddress)
			},
			pre: gasBreakdown{
				computation:  103,   // PUSH (3) + warm part of SELFDESTRUCT (100).
				storageWrite: 4_900, // Remaining SELFDESTRUCT base cost.
			},
			post: gasBreakdown{
				computation:  103,   // PUSH (3) + warm part of SELFDESTRUCT (100).
				storageWrite: 4_900, // Remaining SELFDESTRUCT base cost.
			},
		},
	}
	forks := []struct {
		name         string
		arbosVersion uint64
		post         bool
	}{
		{name: "ArbOS 69", arbosVersion: params.ArbosVersion_Amsterdam - 1},
		{name: "ArbOS 70", arbosVersion: params.ArbosVersion_Amsterdam, post: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, fork := range forks {
				t.Run(fork.name, func(t *testing.T) {
					evm, stateDB := newArbitrumAmsterdamTestEVM(t, fork.arbosVersion)
					stateDB.CreateAccount(caller)
					stateDB.CreateAccount(contractAddress)
					stateDB.SetCode(contractAddress, test.code, tracing.CodeChangeUnspecified)
					stateDB.AddBalance(contractAddress, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
					test.prepare(stateDB)

					_, leftOverGas, err := evm.Call(caller, contractAddress, nil, NewGasBudget(gasLimit, 0), new(uint256.Int))
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					want := test.pre
					if fork.post {
						want = test.post
					}
					wantGas := want.gasCosts()
					// State gas spills into regular gas since the call's state
					// reservoir starts empty.
					if wantLeft := gasLimit - wantGas.ExecutionGas - wantGas.StateGas; leftOverGas.ExecutionGas != wantLeft {
						t.Fatalf("unexpected leftover gas: got %d, want %d", leftOverGas, wantLeft)
					}
					if test.verify != nil {
						test.verify(t, stateDB)
					}
				})
			}
		})
	}
}

// CALL gas function test
