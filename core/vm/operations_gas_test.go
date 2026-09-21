package vm

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/arbitrum/multigas"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

type GasSStoreFuncTestCase struct {
	name             string            // descriptive name for the test case
	slotInAccessList bool              // whether the slot is in the access list
	originalValue    common.Hash       // committed state value
	currentValue     common.Hash       // current state value (may differ from original)
	newValue         common.Hash       // value to set
	refundValue      uint64            // initial refund value to add (if any)
	expectedMultiGas multigas.MultiGas // expected multi gas after the operation
	expectedRefund   uint64            // expected refund after the operation, if any
}

func testGasSStoreFuncFuncWithCases(t *testing.T, config *params.ChainConfig, gasSStoreFunc gasFunc, testCases []GasSStoreFuncTestCase) {
	t.Helper()

	slotKey := common.HexToHash("0x01")
	contractGas := uint64(100000)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			blockCtx := BlockContext{
				BlockNumber: big.NewInt(0), // ensures block 0 is passed into Rules()
			}

			evm := NewEVM(blockCtx, stateDb, config, Config{})

			caller := common.Address{}
			contractAddr := common.Address{1}
			contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

			stack := newStackForTesting()
			mem := NewMemory()

			if tc.slotInAccessList {
				stateDb.AddSlotToAccessList(contractAddr, slotKey)
			}

			// Set up state and stack
			if tc.originalValue != (common.Hash{}) {
				stateDb.SetState(contractAddr, slotKey, tc.originalValue)
				stateDb.Commit(0, false, false)
			}

			stateDb.SetState(contractAddr, slotKey, tc.currentValue)

			stack.push(new(uint256.Int).SetBytes(tc.newValue.Bytes())) // y (value)
			stack.push(new(uint256.Int).SetBytes(slotKey.Bytes()))     // x (slot)

			if tc.refundValue > 0 {
				stateDb.AddRefund(tc.refundValue)
			}

			multiGas, err := gasSStoreFunc(evm, contract, stack, mem, 0)

			if err != nil {
				t.Fatalf("Unexpected error for test case %s: %v", tc.name, err)
			}

			if multiGas != tc.expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d for test case: %s",
					tc.expectedMultiGas, multiGas, tc.name)
			}

			if stateDb.GetRefund() != tc.expectedRefund {
				t.Errorf("Expected refund %d, got %d for test case: %s",
					tc.expectedRefund, stateDb.GetRefund(), tc.name)
			}
		})
	}
}

// Modern (Berlin, EIP-2929) SSTORE gas function test with access list
func TestMakeGasSStoreFunc(t *testing.T) {
	testCases := []GasSStoreFuncTestCase{
		// NOOP cases (current == value)
		{
			name:             "noop - cold slot access",
			slotInAccessList: false,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessRead, Amount: params.ColdSloadCostEIP2929},
				multigas.Pair{Kind: multigas.ResourceKindComputation, Amount: params.WarmStorageReadCostEIP2929},
			),
		},
		{
			name:             "noop - warm slot access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
		},
		// Cases where original == current
		{
			name:             "create slot - warm slot access",
			slotInAccessList: true,
			originalValue:    common.Hash{},
			currentValue:     common.Hash{},
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageGrowthGas(params.SstoreSetGasEIP2200),
		},
		{
			name:             "delete slot - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreResetGasEIP2200 - params.ColdSloadCostEIP2929),
			expectedRefund:   params.SstoreClearsScheduleRefundEIP2200,
		},
		{
			name:             "update slot - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x5678"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreResetGasEIP2200 - params.ColdSloadCostEIP2929),
		},
		// Dirty update cases (original != current)
		{
			name:             "dirty update - recreate slot - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.Hash{}, // was deleted in current tx
			newValue:         common.HexToHash("0x5678"),
			refundValue:      params.SstoreClearsScheduleRefundEIP2200,
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
		},
		{
			name:             "dirty update - delete slot - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"), // was changed in current tx
			newValue:         common.Hash{},              // delete
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
			expectedRefund:   params.SstoreClearsScheduleRefundEIP2200,
		},
		{
			name:             "dirty update - change non-zero to different non-zero - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"),
			newValue:         common.HexToHash("0x9abc"),
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
		},
		// Reset to original cases (original == value but original != current)
		{
			name:             "reset to original empty slot - warm access",
			slotInAccessList: true,
			originalValue:    common.Hash{},
			currentValue:     common.HexToHash("0x1234"), // was created in current tx
			newValue:         common.Hash{},              // back to original empty
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
			expectedRefund:   params.SstoreSetGasEIP2200 - params.WarmStorageReadCostEIP2929,
		},
		{
			name:             "reset to original existing slot - warm access",
			slotInAccessList: true,
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"), // was changed in current tx
			newValue:         common.HexToHash("0x1234"), // back to original value
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
			expectedRefund:   (params.SstoreResetGasEIP2200 - params.ColdSloadCostEIP2929) - params.WarmStorageReadCostEIP2929,
		},
		{
			name:             "dirty update - create from nothing - warm access",
			slotInAccessList: true,
			originalValue:    common.Hash{},
			currentValue:     common.HexToHash("0x1234"), // was created in current tx
			newValue:         common.HexToHash("0x5678"), // change to different value
			expectedMultiGas: multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
		},
	}

	gasSStoreFunc := makeGasSStoreFunc(params.SstoreClearsScheduleRefundEIP2200)
	testGasSStoreFuncFuncWithCases(t, params.TestChainConfig, gasSStoreFunc, testCases)
}

// Istanbul (EIP-2200) SSTORE gas function test
func TestGasSStoreFuncEip2200(t *testing.T) {
	testCases := []GasSStoreFuncTestCase{
		// (1) NOOP
		{
			name:             "noop (1)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageAccessReadGas(params.SloadGasEIP2200),
		},
		// (2.1.1) Create slot from 0
		{
			name:             "create slot (2.1.1)",
			originalValue:    common.Hash{},
			currentValue:     common.Hash{},
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageGrowthGas(params.SstoreSetGasEIP2200),
		},
		// (2.1.2b) Delete existing slot (refund)
		{
			name:             "delete slot (2.1.2b)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreResetGasEIP2200),
			expectedRefund:   params.SstoreClearsScheduleRefundEIP2200,
		},
		// (2.1.2) Write existing value (no refund)
		{
			name:             "write existing slot (2.1.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x5678"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreResetGasEIP2200),
		},
		// (2.2.1.2) Delete dirty slot
		{
			name:             "delete slot (2.2.1.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SloadGasEIP2200),
			expectedRefund:   params.SstoreClearsScheduleRefundEIP2200,
		},
		// (2.2.1.1) Recreate dirty slot
		{
			name:             "recreate slot (2.2.1.1)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.Hash{},
			newValue:         common.HexToHash("0x5678"),
			refundValue:      params.SstoreClearsScheduleRefundEIP2200,
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SloadGasEIP2200),
		},
		// (2.2.2.1) Reset to original empty slot
		{
			name:             "reset to original inexistent slot (2.2.2.1)",
			originalValue:    common.Hash{},
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SloadGasEIP2200),
			expectedRefund:   params.SstoreSetGasEIP2200 - params.SloadGasEIP2200,
		},
		// (2.2.2.2) Reset to original value
		{
			name:             "reset to original existing slot (2.2.2.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"),
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SloadGasEIP2200),
			expectedRefund:   params.SstoreResetGasEIP2200 - params.SloadGasEIP2200,
		},
		// (2.2) Generic dirty update
		{
			name:             "dirty update (2.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"),
			newValue:         common.HexToHash("0x9abc"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SloadGasEIP2200),
		},
	}

	testGasSStoreFuncFuncWithCases(t, params.TestChainConfig, gasSStoreEIP2200, testCases)
}

// Constantinople (EIP-1283) SSTORE gas function test
func TestGasSStoreFuncEip1283(t *testing.T) {
	testCases := []GasSStoreFuncTestCase{
		// NOOP cases (current == value)
		{
			name:             "noop (1)",
			slotInAccessList: false, // No access list in EIP-1283
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageAccessReadGas(params.NetSstoreNoopGas),
		},
		// Cases where original == current
		{
			name:             "create slot (2.1.1)",
			originalValue:    common.Hash{},
			currentValue:     common.Hash{},
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageGrowthGas(params.NetSstoreInitGas),
		},
		{
			name:             "delete slot (2.1.2b)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreCleanGas),
			expectedRefund:   params.NetSstoreClearRefund,
		},
		{
			name:             "write existing slot (2.1.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x5678"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreCleanGas),
		},
		// Dirty update cases (original != current)
		{
			name:             "recreate slot (2.2.1.1)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.Hash{}, // was deleted in current tx
			newValue:         common.HexToHash("0x5678"),
			refundValue:      params.SstoreClearsScheduleRefundEIP2200, // simulate refund from deletion
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
		},
		{
			name:             "delete slot (2.2.1.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"), // was changed in current tx
			newValue:         common.Hash{},              // delete
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
			expectedRefund:   params.NetSstoreClearRefund,
		},
		{
			name:             "dirty update (2.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"),
			newValue:         common.HexToHash("0x9abc"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
		},
		// Reset to original cases (original == value but original != current)
		{
			name:             "reset to original inexistent slot (2.2.2.1)",
			originalValue:    common.Hash{},
			currentValue:     common.HexToHash("0x1234"), // was created in current tx
			newValue:         common.Hash{},              // back to original empty
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
			expectedRefund:   params.NetSstoreResetClearRefund,
		},
		{
			name:             "reset to original existing slot (2.2.2.2)",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x5678"), // was changed in current tx
			newValue:         common.HexToHash("0x1234"), // back to original value
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
			expectedRefund:   params.NetSstoreResetRefund,
		},
		{
			name:             "dirty update - create from nothing (2.2)",
			originalValue:    common.Hash{},
			currentValue:     common.HexToHash("0x1234"), // was created in current tx
			newValue:         common.HexToHash("0x5678"), // change to different value
			expectedMultiGas: multigas.StorageAccessWriteGas(params.NetSstoreDirtyGas),
		},
	}

	// Modify the chain config to test EIP-1283 path
	config := *params.TestChainConfig
	config.PetersburgBlock = big.NewInt(0).SetUint64(math.MaxUint64) // never activated
	config.ConstantinopleBlock = big.NewInt(0)                       // activates at block 0

	testGasSStoreFuncFuncWithCases(t, &config, gasSStore, testCases)
}

// Legacy SSTORE gas function test, then we are in Petersburg (removal of EIP-1283) OR Constantinople is not active
func TestGasSStoreFuncLegacy(t *testing.T) {
	testCases := []GasSStoreFuncTestCase{
		{
			name:             "legacy: create slot 0 => non-zero",
			originalValue:    common.Hash{},
			currentValue:     common.Hash{},
			newValue:         common.HexToHash("0x1234"),
			expectedMultiGas: multigas.StorageGrowthGas(params.SstoreSetGas),
		},
		{
			name:             "legacy: delete slot non-zero => 0",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.Hash{},
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreClearGas),
			expectedRefund:   params.SstoreRefundGas,
		},
		{
			name:             "legacy: modify slot non-zero => non-zero",
			originalValue:    common.HexToHash("0x1234"),
			currentValue:     common.HexToHash("0x1234"),
			newValue:         common.HexToHash("0x5678"),
			expectedMultiGas: multigas.StorageAccessWriteGas(params.SstoreResetGas),
		},
	}

	config := *params.TestChainConfig
	config.PetersburgBlock = big.NewInt(0)     // enable legacy path
	config.ConstantinopleBlock = big.NewInt(0) // optional, but realistic

	testGasSStoreFuncFuncWithCases(t, &config, gasSStore, testCases)
}

// Statelessness mode (EIP-4762) SSTORE gas function test
func TestGasSStore4762(t *testing.T) {
	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

	caller := common.Address{}
	contractAddr := common.Address{1}
	contractGas := uint64(100000)
	contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

	stack := newStackForTesting()
	mem := NewMemory()

	// Setup access list and stack
	accessList := state.NewAccessEvents()
	accessList.AddAccount(caller, false, 0)
	evm.AccessEvents = accessList

	slotKey := common.HexToHash("0xdeadbeef") // any dummy key
	stack.push(new(uint256.Int).SetBytes(slotKey.Bytes()))

	expectedStorageAccessGas := params.WitnessBranchReadCost + params.WitnessChunkReadCost +
		params.WitnessBranchWriteCost + params.WitnessChunkWriteCost
	expectedMultiGas := multigas.StorageAccessWriteGas(expectedStorageAccessGas)

	multiGas, err := gasSStore4762(evm, contract, stack, mem, 0)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if multiGas != expectedMultiGas {
		t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
	}
}

func TestGasSSLoad2929(t *testing.T) {
	testGasSLoad(t, gasSLoadEIP2929,
		// Load new entry
		func(_ *Contract, _ StateDB) (common.Hash, multigas.MultiGas) {
			return common.HexToHash("0xdeadbeef"), multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessRead, Amount: params.ColdSloadCostEIP2929 - params.WarmStorageReadCostEIP2929},
				multigas.Pair{Kind: multigas.ResourceKindComputation, Amount: params.WarmStorageReadCostEIP2929},
			)
		},
		// Load entry from access list
		func(contract *Contract, stateDB StateDB) (common.Hash, multigas.MultiGas) {
			stateDB.AddSlotToAccessList(contract.Address(), common.HexToHash("0xdeadbeef"))
			return common.HexToHash("0xdeadbeef"), multigas.ComputationGas(params.WarmStorageReadCostEIP2929)
		},
	)
}

// Statelessness mode (EIP-4762) SLOAD gas function test
func TestGasSLoad4762(t *testing.T) {
	testGasSLoad(t, gasSLoad4762,
		// Load a new entry
		func(_ *Contract, _ StateDB) (common.Hash, multigas.MultiGas) {
			return common.HexToHash("0xdeadbeef"), multigas.StorageAccessReadGas(params.WitnessBranchReadCost + params.WitnessChunkReadCost)
		},
		// Load same entry
		func(_ *Contract, _ StateDB) (common.Hash, multigas.MultiGas) {
			return common.HexToHash("0xdeadbeef"), multigas.StorageAccessReadGas(params.WarmStorageReadCostEIP2929)
		},
		// Load adjacent entry
		func(_ *Contract, _ StateDB) (common.Hash, multigas.MultiGas) {
			return common.HexToHash("0xdeadbef0"), multigas.StorageAccessReadGas(params.WitnessChunkReadCost)
		},
	)
}

func testGasSLoad(t *testing.T, gasFunc gasFunc, slotKeyProviders ...func(contract *Contract, db StateDB) (common.Hash, multigas.MultiGas)) {
	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

	caller := common.Address{}
	contractAddr := common.Address{1}
	contractGas := uint64(100000)
	contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

	mem := NewMemory()

	// Setup access list and stack
	accessList := state.NewAccessEvents()
	accessList.AddAccount(caller, false, 0)
	evm.AccessEvents = accessList

	for _, slotKeyProvider := range slotKeyProviders {
		slotKey, expectedGas := slotKeyProvider(contract, evm.StateDB)
		stack := newStackForTesting()
		stack.push(new(uint256.Int).SetBytes(slotKey.Bytes()))

		gas, err := gasFunc(evm, contract, stack, mem, 0)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if gas != expectedGas {
			t.Errorf("Failed loading: Expected multi gas %d, got %d", expectedGas, gas)
		}
	}
}

type GasCallFuncTestCase struct {
	name             string // descriptive name for the test case
	slotInAccessList bool   // whether the slot is in the access list
	transfersValue   bool   // whether the call transfers value
	valueTransferGas uint64 // gas argument passed on stack
	targetExists     bool   // whether the target account exists
	targetEmpty      bool   // whether the target account is empty (no balance/code)
	isEIP158         bool   // whether EIP-158 rules apply (empty account handling)
	isEIP4762        bool   // whether EIP-4762 rules apply (Verkle trees)
	addWitnessGas    bool   // whether to add witness gas for EIP-4762
	isEIP2929        bool   // whether EIP-2929 rules apply (access lists)
	isSystemCall     bool   // whether this is a system call (bypasses some gas costs)
	memorySize       uint64 // memory size for the operation (triggers memory expansion)
}

func testGasCallFuncFuncWithCases(t *testing.T, config *params.ChainConfig, gasCallFunc gasFunc, testCases []GasCallFuncTestCase, isCallCode bool) {
	t.Helper()

	initialContractGas := uint64(100000)
	slotKey := common.HexToHash("0xdeadbeef") // any dummy key

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			stack := newStackForTesting()

			// Configure chain rules
			if tc.isEIP4762 {
				verkleTime := uint64(0)
				config.UBTTime = &verkleTime
			}

			blockCtx := BlockContext{
				BlockNumber: big.NewInt(1),
			}
			evm := NewEVM(blockCtx, stateDb, config, Config{})

			// Set chain rules based on test case
			evm.chainRules.IsEIP158 = tc.isEIP158
			evm.chainRules.IsEIP4762 = tc.isEIP4762

			// Setup target address
			caller := common.Address{1}
			targetAddr := common.Address{2}

			// Setup caller account
			stateDb.CreateAccount(caller)
			stateDb.SetBalance(caller, uint256.NewInt(1000000), tracing.BalanceChangeUnspecified)

			if tc.targetExists {
				if tc.targetEmpty {
					stateDb.CreateAccount(targetAddr)
				} else {
					stateDb.CreateAccount(targetAddr)
					stateDb.SetBalance(targetAddr, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				}
			}

			if tc.slotInAccessList {
				stateDb.AddSlotToAccessList(targetAddr, slotKey)
			}

			// Setup contract
			contract := NewContract(caller, caller, new(uint256.Int), NewGasBudget(initialContractGas, 0), nil)
			contract.IsSystemCall = tc.isSystemCall

			// Setup stack: [value, address, gas] (bottom to top)
			if tc.transfersValue {
				stack.push(new(uint256.Int).SetUint64(1)) // value
			} else {
				stack.push(new(uint256.Int).SetUint64(0)) // value
			}
			stack.push(new(uint256.Int).SetBytes(targetAddr.Bytes()))   // address
			stack.push(new(uint256.Int).SetUint64(tc.valueTransferGas)) // gas

			// Setup two instances of memory to avoid side effects in `memoryGasCost`
			mem := NewMemory()
			memForExpected := NewMemory()

			// Mock AccessEvents for EIP4762
			if tc.isEIP4762 {
				accessEvents := state.NewAccessEvents()
				evm.AccessEvents = accessEvents
			}

			// Initialize expected multi gas with transfer gas value
			expectedMultiGas := multigas.ComputationGas(tc.valueTransferGas)

			// For EIP-2929 (access lists)
			wasColdAccess := !tc.isEIP2929 || !evm.StateDB.AddressInAccessList(targetAddr)
			if tc.isEIP2929 && wasColdAccess && !tc.slotInAccessList {
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessRead, params.ColdAccountAccessCostEIP2929-params.WarmStorageReadCostEIP2929)
			}

			// Apply chain rules
			if tc.transfersValue && !tc.isEIP4762 {
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, params.CallValueTransferGas)
			}

			// Account creation gas only applies to gasCall, not gasCallCode
			if !isCallCode && wasColdAccess {
				if tc.isEIP158 {
					if tc.transfersValue && tc.targetEmpty {
						expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageGrowth, params.CallNewAccountGas)
					}
				} else if !tc.targetExists {
					expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageGrowth, params.CallNewAccountGas)
				}
			}

			// Call `memoryGasCost` to get the memory gas cost
			memoryMultiGas, err := memoryGasCost(memForExpected, tc.memorySize)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			expectedMultiGas = expectedMultiGas.SaturatingAdd(memoryMultiGas)

			// EIP4762 storage access gas for value transfers
			if tc.isEIP4762 && tc.transfersValue && !tc.isSystemCall {
				valueTransferGas := evm.AccessEvents.ValueTransferGas(contract.Address(), caller, contract.Gas.RegularGas)
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessWrite, valueTransferGas)
			}

			// For EIP-4762 (Witnesses gas)
			if tc.addWitnessGas && !contract.IsSystemCall {
				// Calculated in `touchAddressAndChargeGas` WitnessBranchReadCost + WitnessChunkReadCost = 2100
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessRead, 2100)
			}

			// Call the function
			multiGas, err := gasCallFunc(evm, contract, stack, mem, tc.memorySize)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if multiGas != expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
			}

			usedMultiGasDiff := contract.GetTotalUsedMultiGas()
			if initialContractGas-contract.Gas.RegularGas != usedMultiGasDiff.SingleGas() {
				t.Errorf("Expected used gas %d, got %d", initialContractGas-contract.Gas.RegularGas, usedMultiGasDiff.SingleGas())
			}
		})
	}
}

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

// gasBreakdown makes expected multigas values readable in tables without
// hiding their numeric values behind constructor calls and protocol constants.
type gasBreakdown struct {
	computation   uint64
	storageRead   uint64
	storageWrite  uint64
	storageGrowth uint64
	stateGas      uint64 // EIP-8037 state-creation side channel
}

func (g gasBreakdown) multiGas() multigas.MultiGas {
	return multigas.MultiGasFromPairs(
		multigas.Pair{Kind: multigas.ResourceKindComputation, Amount: g.computation},
		multigas.Pair{Kind: multigas.ResourceKindStorageAccessRead, Amount: g.storageRead},
		multigas.Pair{Kind: multigas.ResourceKindStorageAccessWrite, Amount: g.storageWrite},
		multigas.Pair{Kind: multigas.ResourceKindStorageGrowth, Amount: g.storageGrowth},
	).WithStateGas(g.stateGas)
}

func TestArbitrumAmsterdamGasFailureOrdering(t *testing.T) {
	var (
		caller          = common.Address{1}
		contractAddress = common.Address{2}
		targetAddress   = common.Address{3}
		slot            = common.Hash{4}
	)
	type expectation struct {
		gas   multigas.MultiGas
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
				gas:   multigas.StorageAccessWriteGas(params.SstoreResetGas),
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
				gas:   multigas.StorageAccessReadGas(params.SloadGasEIP2200),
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
				gas:   multigas.ComputationGas(params.WarmStorageReadCostEIP2929),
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
				gas:   multigas.ComputationGas(params.CallValueTransferGas),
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
				gas: multigas.StorageAccessWriteGas(params.SelfdestructGasEIP150),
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
				gas: multigas.ComputationGas(params.CallValueTransferGas),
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
				gas:   multigas.ComputationGas(params.CallValueTransferGas),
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
				gas: multigas.StorageAccessReadGas(params.ColdAccountAccessCostEIP2929),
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
			gasFunc: makeCallVariantGasCallEIP7702(func(*EVM, *Contract, *Stack, *Memory, uint64) (multigas.MultiGas, error) {
				return multigas.ComputationGas(1), nil
			}, params.ColdAccountAccessCostEIP2929),
			setup: func(_ *EVM, stateDB *stateReadRecordingStateDB, contract *Contract, stack *Stack) {
				contract.Gas = GasBudget{}
				stateDB.AddAddressToAccessList(targetAddress)
				stack.push(new(uint256.Int))
				stack.push(new(uint256.Int).SetBytes(targetAddress.Bytes()))
				stack.push(new(uint256.Int))
			},
			pre: expectation{
				gas:   multigas.ComputationGas(1),
				reads: []stateRead{{method: "GetCode", address: targetAddress}},
			},
			post: expectation{err: ErrOutOfGas},
		},
		{
			name: "EIP-7702 intrinsic error compensation",
			gasFunc: makeCallVariantGasCallEIP7702(func(*EVM, *Contract, *Stack, *Memory, uint64) (multigas.MultiGas, error) {
				return multigas.ZeroGas(), ErrGasUintOverflow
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
						t.Fatalf("unexpected multigas: got %v, want %v", gotGas, want.gas)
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
					if wantGas := want.multiGas(); gotGas != wantGas {
						t.Fatalf("unexpected multigas: got %v, want %v", gotGas, wantGas)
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
		wantMultiGas multigas.MultiGas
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
			post:         expectation{err: ErrOutOfGas, errContains: ErrWriteProtection.Error()},
			wantMultiGas: multigas.ComputationGas(defaultGasLimit),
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
			post:         expectation{err: ErrOutOfGas, errContains: ErrWriteProtection.Error()},
			wantMultiGas: multigas.ComputationGas(defaultGasLimit),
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
			wantMultiGas: multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindComputation, Amount: defaultGasLimit - params.SelfdestructGasEIP150 + params.WarmStorageReadCostEIP2929},
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessWrite, Amount: params.SelfdestructGasEIP150 - params.WarmStorageReadCostEIP2929},
			),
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
			post:         expectation{err: ErrOutOfGas},
			wantMultiGas: multigas.ComputationGas(params.CallValueTransferGas - 1 + 7*GasFastestStep + params.WarmStorageReadCostEIP2929),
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
						leftOverGas  GasBudget
						usedMultiGas multigas.MultiGas
						err          error
					)
					if test.static {
						_, leftOverGas, usedMultiGas, err = evm.StaticCall(caller, contractAddress, nil, NewGasBudget(test.gasLimit, 0))
					} else {
						_, leftOverGas, usedMultiGas, err = evm.Call(caller, contractAddress, nil, NewGasBudget(test.gasLimit, 0), new(uint256.Int))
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
					if leftOverGas.RegularGas != 0 {
						t.Fatalf("unexpected leftover gas: got %d, want 0", leftOverGas.RegularGas)
					}
					if usedMultiGas != test.wantMultiGas {
						t.Fatalf("unexpected multigas: got %v, want %v", usedMultiGas, test.wantMultiGas)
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

					_, leftOverGas, gotGas, err := evm.Call(caller, contractAddress, nil, NewGasBudget(gasLimit, 0), new(uint256.Int))
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					want := test.pre
					if fork.post {
						want = test.post
					}
					wantGas := want.multiGas()
					if gotGas != wantGas {
						t.Fatalf("unexpected multigas: got %v, want %v", gotGas, wantGas)
					}
					// State gas spills into regular gas since the call's state
					// reservoir starts empty.
					if wantLeft := gasLimit - wantGas.SingleGas() - wantGas.GetStateGas(); leftOverGas.RegularGas != wantLeft {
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
func TestGasCall(t *testing.T) {
	testCases := []GasCallFuncTestCase{
		{
			name:             "No value transfer with memory expansion",
			transfersValue:   false,
			valueTransferGas: 80000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
			memorySize:       500,
		},
		{
			name:             "Value transfer to existing account",
			transfersValue:   true,
			valueTransferGas: 70000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
			memorySize:       0,
		},
		{
			name:             "Value transfer to empty account (EIP158)",
			transfersValue:   true,
			valueTransferGas: 60000,
			targetExists:     true,
			targetEmpty:      true,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
			memorySize:       0,
		},
		{
			name:             "Non-existent account (pre-EIP158)",
			transfersValue:   false,
			valueTransferGas: 55000,
			targetExists:     false,
			targetEmpty:      false,
			isEIP158:         false,
			isEIP4762:        false,
			isSystemCall:     false,
			memorySize:       0,
		},
		{
			name:             "EIP4762 value transfer (system call)",
			transfersValue:   true,
			valueTransferGas: 40000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        true,
			isSystemCall:     true,
			memorySize:       0,
		},
		{
			name:             "EIP4762 no value transfer with memory",
			transfersValue:   false,
			valueTransferGas: 35000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        true,
			isSystemCall:     false,
			memorySize:       256,
		},
	}
	testGasCallFuncFuncWithCases(t, params.TestChainConfig, gasCall, testCases, false)
}

// CALLCODE gas function test
func TestGasCallCode(t *testing.T) {
	// NOTE: targetExists/targetEmpty fields don't affect gasCallCode but kept for consistency
	testCases := []GasCallFuncTestCase{
		{
			name:             "No value transfer with memory expansion",
			transfersValue:   false,
			valueTransferGas: 80000,
			memorySize:       500,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
		},
		{
			name:             "Value transfer (pre-EIP4762)",
			transfersValue:   true,
			valueTransferGas: 70000,
			memorySize:       0,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
		},
		{
			name:             "Value transfer with memory expansion",
			transfersValue:   true,
			valueTransferGas: 65000,
			memorySize:       256,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isSystemCall:     false,
		},
		{
			name:             "EIP4762 value transfer (system call)",
			transfersValue:   true,
			valueTransferGas: 40000,
			memorySize:       0,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        true,
			isSystemCall:     true,
		},
		{
			name:             "EIP4762 no value transfer with memory",
			transfersValue:   false,
			valueTransferGas: 50000,
			memorySize:       128,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        true,
			isSystemCall:     false,
		},
		{
			name:             "Pre-EIP158 with value transfer",
			transfersValue:   true,
			valueTransferGas: 55000,
			memorySize:       0,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         false,
			isEIP4762:        false,
			isSystemCall:     false,
		},
	}

	testGasCallFuncFuncWithCases(t, params.TestChainConfig, gasCallCode, testCases, true)
}

// CALL decorated with makeCallVariantGasCallEIP2929 gas function test
func TestCallVariantGasCallEIP2929(t *testing.T) {
	testCases := []GasCallFuncTestCase{
		{
			name:             "Cold access to existing account",
			slotInAccessList: false,
			transfersValue:   false,
			valueTransferGas: 80000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       0,
		},
		{
			name:             "Warm access (repeated)",
			slotInAccessList: true,
			transfersValue:   false,
			valueTransferGas: 80000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        false,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       0,
		},
	}

	gasCallEIP2929 = makeCallVariantGasCallEIP2929(gasCall, 1)
	testGasCallFuncFuncWithCases(t, params.TestChainConfig, gasCallEIP2929, testCases, false)
}

func TestVariantGasEIP4762(t *testing.T) {
	testCases := []GasCallFuncTestCase{
		{
			name:             "EIP4762 non-system call with witness cost",
			transfersValue:   false,
			valueTransferGas: 50000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP4762:        true,
			addWitnessGas:    true,
			isSystemCall:     false,
			memorySize:       64,
		},
	}

	gasCallEIP4762 = makeCallVariantGasEIP4762(gasCallCode, true)
	testGasCallFuncFuncWithCases(t, params.TestChainConfig, gasCallEIP4762, testCases, true)
}

func TestCallVariantGasCallEIP7702(t *testing.T) {
	testCases := []GasCallFuncTestCase{
		{
			name:             "7702 cold access, non-delegate, no value",
			slotInAccessList: false,
			transfersValue:   false,
			valueTransferGas: 50000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       128,
		},
		{
			name:             "7702 warm access, with value transfer",
			slotInAccessList: true,
			transfersValue:   true,
			valueTransferGas: 60000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       64,
		},
		{
			name:             "7702 cold access, empty account, value transfer",
			slotInAccessList: false,
			transfersValue:   true,
			valueTransferGas: 55000,
			targetExists:     true,
			targetEmpty:      true,
			isEIP158:         true,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       0,
		},
		{
			name:             "7702 no value, warm slot",
			slotInAccessList: true,
			transfersValue:   false,
			valueTransferGas: 45000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP2929:        true,
			isSystemCall:     false,
			memorySize:       32,
		},
		{
			name:             "7702 system call skips access gas",
			slotInAccessList: false,
			transfersValue:   false,
			valueTransferGas: 40000,
			targetExists:     true,
			targetEmpty:      false,
			isEIP158:         true,
			isEIP2929:        true,
			isSystemCall:     true,
			memorySize:       16,
		},
	}

	wrapped := makeCallVariantGasCallEIP7702(gasCallIntrinsic, params.ColdAccountAccessCostEIP2929)
	testGasCallFuncFuncWithCases(t, params.TestChainConfig, wrapped, testCases, false)
}

func testGasDelegateOrStaticCall(t *testing.T, gasImplFunc gasFunc) {
	t.Helper()

	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

	caller := common.Address{}
	contractAddr := common.Address{1}
	contractGas := uint64(100000)
	contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

	stack := newStackForTesting()
	mem := NewMemory()
	memForExpected := NewMemory()

	stack.push(new(uint256.Int).SetUint64(50000))
	memorySize := uint64(64)

	expectedMultiGas, err := memoryGasCost(memForExpected, memorySize)
	if err != nil {
		t.Fatalf("Failed memoryGasCost: %v", err)
	}

	callGas, err := callGas(evm.chainRules.IsEIP150, contractGas, expectedMultiGas.SingleGas(), stack.back(0))
	if err != nil {
		t.Fatalf("Failed callGas: %v", err)
	}

	expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, callGas)

	// Call gasImplFunc
	multiGas, err := gasImplFunc(evm, contract, stack, mem, memorySize)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if multiGas != expectedMultiGas {
		t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
	}
}

func TestGasDelegateCall(t *testing.T) {
	testGasDelegateOrStaticCall(t, gasDelegateCall)
}

func TestGasStaticCall(t *testing.T) {
	testGasDelegateOrStaticCall(t, gasStaticCall)
}

func testGasCreateFunc(t *testing.T, gasImplFunc gasFunc, includeHashCost bool, enableEip3860 bool) {
	t.Helper()

	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())

	chainConfig := params.TestChainConfig
	if enableEip3860 {
		chainConfig.ShanghaiTime = new(uint64) // Enable EIP-3860
		*chainConfig.ShanghaiTime = 0
	}

	evm := NewEVM(BlockContext{}, statedb, chainConfig, Config{})
	if enableEip3860 {
		// BlockContext{} has nil BlockNumber, so IsLondon (and thus IsShanghai)
		// is false in the auto-derived rules. The new vm.CheckMaxInitCodeSize
		// helper gates the init-code-size limit on rules.IsShanghai/IsAmsterdam,
		// so set it explicitly here to exercise the EIP-3860 limit.
		evm.chainRules.IsShanghai = true
	}

	caller := common.Address{}
	contractAddr := common.Address{1}
	contractGas := uint64(100000)
	contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

	stack := newStackForTesting()
	mem := NewMemory()
	memForExpected := NewMemory()

	// Set up test cases based on EIP-3860 requirement
	var testCases []struct {
		name       string
		initSize   uint64
		shouldFail bool
	}

	if enableEip3860 {
		// Test with different init code sizes (within limit) and boundary conditions
		maxInitCodeSize := evm.chainConfig.MaxInitCodeSize()
		testCases = []struct {
			name       string
			initSize   uint64
			shouldFail bool
		}{
			{"small init code", 32, false},
			{"medium init code", 1024, false},
			{"max init code", maxInitCodeSize, false},
			{"over max init code", maxInitCodeSize + 1, true},
		}
	} else {
		// Test with different init code sizes (no limit)
		testCases = []struct {
			name       string
			initSize   uint64
			shouldFail bool
		}{
			{"small init code", 32, false},
			{"medium init code", 1024, false},
			{"large init code", 32768, false},
		}
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup stack
			stack = newStackForTesting()
			stack.push(new(uint256.Int).SetUint64(tc.initSize)) // size (stack position 2)
			stack.push(new(uint256.Int).SetUint64(0))           // offset (stack position 1)
			stack.push(new(uint256.Int).SetUint64(0))           // value (stack position 0)

			memorySize := uint64(64)

			// Call gasImplFunc
			multiGas, err := gasImplFunc(evm, contract, stack, mem, memorySize)

			if tc.shouldFail {
				if err == nil {
					t.Fatalf("Expected error for init code size %d, but got none", tc.initSize)
				}
				return
			}

			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			// Calculate expected multi-dimensional gas
			expectedMultiGas, err := memoryGasCost(memForExpected, memorySize)
			if err != nil {
				t.Fatalf("Failed memoryGasCost: %v", err)
			}
			// Calculate expected multi-dimensional gas

			wordSize := (tc.initSize + 31) / 32
			var totalComputationCost uint64
			if enableEip3860 {
				// EIP-3860 functions calculate init code cost
				initCodeCost := params.InitCodeWordGas * wordSize
				totalComputationCost = initCodeCost
				if includeHashCost {
					hashCost := params.Keccak256WordGas * wordSize
					totalComputationCost += hashCost
				}
			} else {
				// Regular gasCreate2 only calculates hash cost
				if includeHashCost {
					hashCost := params.Keccak256WordGas * wordSize
					totalComputationCost = hashCost
				}
			}

			expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, totalComputationCost)

			if multiGas != expectedMultiGas {
				t.Errorf("Expected multi gas %+v, got %+v", expectedMultiGas, multiGas)
			}
		})
	}
}

func TestGasCreate2(t *testing.T) {
	testGasCreateFunc(t, gasCreate2, true, false)
}

func TestGasCreateEip3860(t *testing.T) {
	testGasCreateFunc(t, gasCreateEip3860, false, true)
}

func TestGasCreate2Eip3860(t *testing.T) {
	testGasCreateFunc(t, gasCreate2Eip3860, true, true)
}

type GasSelfdestructFuncTestCase struct {
	name              string            // descriptive name for the test case
	isEIP150          bool              // whether the test is for EIP-150
	isEIP158          bool              // whether the test is for EIP-158
	beneficiaryExists bool              // whether beneficiary account exists
	slotInAccessList  bool              // whether the slot is in the access list
	hasBeenDestructed bool              // whether the contract has been destructed before
	expectedMultiGas  multigas.MultiGas // expected multi gas after the operation
	expectedRefund    uint64            // expected refund after the operation, if any
}

func testGasSelfdestructFuncWithCases(t *testing.T, config *params.ChainConfig, gasSelfdestructFunc gasFunc, testCases []GasSelfdestructFuncTestCase) {
	t.Helper()

	contractGas := uint64(100000)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			blockCtx := BlockContext{
				BlockNumber: big.NewInt(0), // ensures block 0 is passed into Rules()
			}

			evm := NewEVM(blockCtx, stateDb, config, Config{})

			caller := common.Address{}
			contractAddr := common.Address{1}
			beneficiaryAddr := common.Address{2}
			contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

			stack := newStackForTesting()
			mem := NewMemory()

			// Set chain rules based on test case
			evm.chainRules.IsEIP150 = tc.isEIP150
			evm.chainRules.IsEIP158 = tc.isEIP158

			if tc.beneficiaryExists {
				stateDb.CreateAccount(beneficiaryAddr)
			}

			stateDb.CreateAccount(contractAddr)
			if tc.hasBeenDestructed {
				stateDb.SelfDestruct(contractAddr)
			} else {
				stateDb.SetBalance(contractAddr, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			}

			stack.push(new(uint256.Int).SetBytes(beneficiaryAddr.Bytes()))

			multiGas, err := gasSelfdestructFunc(evm, contract, stack, mem, 0)
			if err != nil {
				t.Fatalf("Unexpected error for test case %s: %v", tc.name, err)
			}

			if multiGas != tc.expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d for test case: %s",
					tc.expectedMultiGas, multiGas, tc.name)
			}

			if stateDb.GetRefund() != tc.expectedRefund {
				t.Errorf("Expected refund %d, got %d for test case: %s",
					tc.expectedRefund, stateDb.GetRefund(), tc.name)
			}
		})
	}
}

// Base SELFDESTRUCT gas function test
func TestGasSelfdestruct(t *testing.T) {
	testCases := []GasSelfdestructFuncTestCase{
		{
			name:             "idle selfdestruct with refund",
			expectedMultiGas: multigas.ZeroGas(),
			expectedRefund:   params.SelfdestructRefundGas,
		},
		{
			name:              "idle selfdestruct without refund",
			expectedMultiGas:  multigas.ZeroGas(),
			beneficiaryExists: true,
			hasBeenDestructed: true,
		},
		{
			name:              "selfdestruct exisit with EIP-150 with refund",
			isEIP150:          true,
			expectedMultiGas:  multigas.StorageAccessWriteGas(params.SelfdestructGasEIP150),
			beneficiaryExists: true,
			expectedRefund:    params.SelfdestructRefundGas,
		},
		{
			name:              "selfdestruct not-exisit with EIP-150 and EIP-158 without refund",
			isEIP150:          true,
			isEIP158:          true,
			expectedMultiGas:  multigas.StorageAccessWriteGas(params.SelfdestructGasEIP150),
			hasBeenDestructed: true,
		},
		{
			name:              "selfdestruct exisit with EIP-150 and EIP-158 with refund",
			beneficiaryExists: false,
			isEIP150:          true,
			isEIP158:          true,
			expectedMultiGas: multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessWrite, Amount: params.SelfdestructGasEIP150},
				multigas.Pair{Kind: multigas.ResourceKindStorageGrowth, Amount: params.CreateBySelfdestructGas},
			),
			expectedRefund: params.SelfdestructRefundGas,
		},
	}

	testGasSelfdestructFuncWithCases(t, params.TestChainConfig, gasSelfdestruct, testCases)
}

// Modern (EIP-2929) SELFDESTRUCT gas function test with access list
func TestMakeSelfdestructGasFn(t *testing.T) {
	testCases := []GasSelfdestructFuncTestCase{
		{
			name: "selfdestruct - no access list - with refund",
			expectedMultiGas: multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessRead, Amount: params.ColdAccountAccessCostEIP2929},
				multigas.Pair{Kind: multigas.ResourceKindStorageGrowth, Amount: params.CreateBySelfdestructGas},
			),
			expectedRefund: params.SelfdestructRefundGas,
		},
		{
			name:              "has been destructed - no access list - no refund",
			expectedMultiGas:  multigas.StorageAccessReadGas(params.ColdAccountAccessCostEIP2929),
			hasBeenDestructed: true,
		},
		{
			name: "selfdestruct - in access list - with refund",
			expectedMultiGas: multigas.MultiGasFromPairs(
				multigas.Pair{Kind: multigas.ResourceKindStorageAccessRead, Amount: params.ColdAccountAccessCostEIP2929},
				multigas.Pair{Kind: multigas.ResourceKindStorageGrowth, Amount: params.CreateBySelfdestructGas},
			),
			expectedRefund:   params.SelfdestructRefundGas,
			slotInAccessList: true,
		},
		{
			name:              "has been destructed - in access list - no refund",
			expectedMultiGas:  multigas.StorageAccessReadGas(params.ColdAccountAccessCostEIP2929),
			hasBeenDestructed: true,
			slotInAccessList:  true,
		},
	}

	testGasSelfdestructFuncWithCases(t, params.TestChainConfig, makeSelfdestructGasFn(true), testCases)
}

// Statelessness mode (EIP-4762) SELFDESTRUCT gas function test
func TestGasSelfdestructEIP4762(t *testing.T) {
	stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := NewEVM(BlockContext{}, stateDb, params.TestChainConfig, Config{})

	caller := common.Address{}
	contractAddr := common.Address{1}
	beneficiaryAddr := common.Address{2}
	contractGas := uint64(100000)
	contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

	stack := newStackForTesting()
	mem := NewMemory()

	// Setup access list
	accessList := state.NewAccessEvents()
	accessListForExpected := state.NewAccessEvents()
	evm.AccessEvents = accessList

	stateDb.CreateAccount(beneficiaryAddr)

	stateDb.CreateAccount(contractAddr)
	stateDb.SetBalance(contractAddr, uint256.NewInt(0), tracing.BalanceChangeUnspecified)

	stack.push(new(uint256.Int).SetBytes(beneficiaryAddr.Bytes()))

	expectedStorageAccessGas := accessListForExpected.BasicDataGas(contractAddr, false, contract.Gas.RegularGas, false) + accessListForExpected.BasicDataGas(beneficiaryAddr, false, contract.Gas.RegularGas, false)
	expectedMultiGas := multigas.StorageAccessReadGas(expectedStorageAccessGas)

	multiGas, err := gasSelfdestructEIP4762(evm, contract, stack, mem, 0)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if multiGas != expectedMultiGas {
		t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
	}
}

// Base LOG0-LOG4 gas function test
func TestMakeGasLog(t *testing.T) {
	for n := uint64(0); n <= 4; n++ {
		statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
		evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

		caller := common.Address{}
		contractAddr := common.Address{1}
		contractGas := uint64(100000)
		contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

		stack := newStackForTesting()
		mem := NewMemory()
		memForExpected := NewMemory()

		// Set up stack for LOG operation
		requestedSize := uint64(32)                           // requestedSize = 32 bytes for data
		stack.push(new(uint256.Int).SetUint64(requestedSize)) // stack.Back(1)
		stack.push(new(uint256.Int))                          // dummy top (stack.Back(0))

		// memorySize is arbitrary, only affects memory cost component
		memorySize := uint64(64)

		expectedMultiGas, err := memoryGasCost(memForExpected, memorySize)
		if err != nil {
			t.Fatalf("Failed memoryGasCost: %v", err)
		}

		// Base LOG op → computation
		expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, params.LogGas)

		// Per-topic split
		expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindHistoryGrowth, n*params.LogTopicHistoryGas)
		expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, n*params.LogTopicComputationGas)

		// Data bytes → history growth
		expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindHistoryGrowth, requestedSize*params.LogDataGas)

		multiGas, err := makeGasLog(n)(evm, contract, stack, mem, memorySize)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if multiGas != expectedMultiGas {
			t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
		}
	}
}

// Memory copier gas function test (CALLDATACOPY/CODECOPY/MCOPY/EXTCODECOPY/RETURNDATACOPY)
func TestMemoryCopierGas(t *testing.T) {
	tests := []struct {
		stackpos int
		size     uint64
		dim      multigas.ResourceKind
	}{
		// CALLDATACOPY, CODECOPY, MCOPY, RETURNDATACOPY -> computation
		{stackpos: 2, size: 64, dim: multigas.ResourceKindComputation},
		// EXTCODECOPY -> storage access
		{stackpos: 3, size: 96, dim: multigas.ResourceKindStorageAccessRead},
	}

	for _, tt := range tests {
		statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
		evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

		caller := common.Address{}
		contractAddr := common.Address{1}
		contractGas := uint64(100000)
		contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

		stack := newStackForTesting()
		mem := NewMemory()
		memForExpected := NewMemory()

		// Set up stack for memory copy operation
		// Place size at Back(stackpos), fill the rest with dummy values
		stack.push(new(uint256.Int).SetUint64(tt.size))
		for i := 0; i < tt.stackpos; i++ {
			stack.push(new(uint256.Int))
		}

		memorySize := uint64(96)

		expectedMultiGas, err := memoryGasCost(memForExpected, memorySize)
		if err != nil {
			t.Fatalf("Failed memoryGasCost: %v", err)
		}

		// Copy cost dimension depends on stackpos
		wordCopyGas := toWordSize(tt.size) * params.CopyGas
		expectedMultiGas = expectedMultiGas.SaturatingIncrement(tt.dim, wordCopyGas)

		multiGas, err := memoryCopierGas(tt.stackpos)(evm, contract, stack, mem, memorySize)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}

		if multiGas != expectedMultiGas {
			t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
		}
	}
}

// EIP-4762 copier gas function for CODECOPY
func TestGasCodeCopyEIP4762(t *testing.T) {
	type tc struct {
		name         string
		isDeployment bool
		isSystemCall bool
		codeLen      int
		codeOffset   uint64
		length       uint64
		memorySize   uint64
		expectChunks bool
	}
	cases := []tc{
		{
			name:         "cold access charges wanted storage access",
			codeLen:      1024,
			codeOffset:   64,
			length:       200,
			memorySize:   96,
			expectChunks: true,
		},
		{
			name:         "deployment skips chunk accounting",
			isDeployment: true,
			codeLen:      256,
			codeOffset:   0,
			length:       64,
			memorySize:   64,
			expectChunks: false,
		},
		{
			name:         "system call skips chunk accounting",
			isSystemCall: true,
			codeLen:      256,
			codeOffset:   8,
			length:       96,
			memorySize:   0,
			expectChunks: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// EVM + access events
			statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			evm := NewEVM(BlockContext{BlockNumber: big.NewInt(0)}, statedb, params.TestChainConfig, Config{})
			evm.AccessEvents = state.NewAccessEvents()

			contract := NewContract(common.Address{}, common.HexToAddress("0x1234"), new(uint256.Int), NewGasBudget(100000, 0), nil)
			contract.Code = make([]byte, c.codeLen)
			contract.IsDeployment = c.isDeployment
			contract.IsSystemCall = c.isSystemCall

			// Setup stack: [memOffset, codeOffset, length] (bottom to top)
			stack := newStackForTesting()
			stack.push(uint256.NewInt(c.length))
			stack.push(uint256.NewInt(c.codeOffset))
			stack.push(uint256.NewInt(0))

			mem := NewMemory()

			// Expected: baseline = memory + per-word copy (computation)
			memForExp := NewMemory()
			expectedMultiGas, err := memoryGasCost(memForExp, c.memorySize)
			if err != nil {
				t.Fatalf("memoryGasCost failed: %v", err)
			}
			expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, toWordSize(c.length)*params.CopyGas)

			// Expected: EIP-4762 extra storage access from code chunk reads
			if c.expectChunks {
				_, copyOff, nonPadded := getDataAndAdjustedBounds(contract.Code, c.codeOffset, c.length)
				single := expectedMultiGas.SingleGas()
				aeExp := state.NewAccessEvents()
				_, wanted := aeExp.CodeChunksRangeGas(contract.Address(), copyOff, nonPadded, uint64(len(contract.Code)), false, contract.Gas.RegularGas-single)
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessRead, wanted)
			}

			multiGas, err := gasCodeCopyEip4762(evm, contract, stack, mem, c.memorySize)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if multiGas != expectedMultiGas {
				t.Errorf("expected multi gas %d, got %d", expectedMultiGas, multiGas)
			}
		})
	}
}

// EIP-4762 copier gas function for EXTCODECOPY
func TestGasExtCodeCopyEIP4762(t *testing.T) {
	type tc struct {
		name       string
		addr       common.Address
		length     uint64
		memorySize uint64
		expectWarm bool // precompile/history -> warm
	}

	testCases := []tc{
		{
			name:       "cold account -> BasicDataGas",
			addr:       common.HexToAddress("0xAA"),
			length:     128,
			memorySize: 96,
			expectWarm: false,
		},
		{
			name:       "precompile -> WarmStorageReadCost",
			addr:       common.HexToAddress("0x0000000000000000000000000000000000000001"),
			length:     64,
			memorySize: 64,
			expectWarm: true,
		},
		{
			name:       "history contract -> WarmStorageReadCost",
			addr:       params.HistoryStorageAddress,
			length:     96,
			memorySize: 0,
			expectWarm: true,
		},
	}

	for _, c := range testCases {
		t.Run(c.name, func(t *testing.T) {
			// EVM + access events
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			evm := NewEVM(BlockContext{BlockNumber: big.NewInt(0)}, stateDb, params.TestChainConfig, Config{})
			evm.AccessEvents = state.NewAccessEvents()

			contract := NewContract(common.Address{}, common.HexToAddress("0xBEEF"), new(uint256.Int), NewGasBudget(100000, 0), nil)

			// Setup stack: [address, memOffset, codeOffset, size] (bottom to top)
			stack := newStackForTesting()
			stack.push(uint256.NewInt(c.length))
			stack.push(uint256.NewInt(32))
			stack.push(uint256.NewInt(0))
			stack.push(new(uint256.Int).SetBytes(c.addr.Bytes()))

			mem := NewMemory()

			// expectedMultiGas: memory expansion + per-word copy (storage-access dim)
			memForExpected := NewMemory()
			expectedMultiGas, err := memoryGasCost(memForExpected, c.memorySize)
			if err != nil {
				t.Fatalf("memoryGasCost failed: %v", err)
			}
			expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessRead, toWordSize(c.length)*params.CopyGas)

			// expected EIP-4762 addition
			if c.expectWarm {
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindComputation, params.WarmStorageReadCostEIP2929)
			} else {
				singleGas := expectedMultiGas.SingleGas()
				accessEventsForExpected := state.NewAccessEvents()
				wgas := accessEventsForExpected.BasicDataGas(c.addr, false, contract.Gas.RegularGas-singleGas, true)
				expectedMultiGas = expectedMultiGas.SaturatingIncrement(multigas.ResourceKindStorageAccessRead, wgas)
			}

			multiGas, err := gasExtCodeCopyEIP4762(evm, contract, stack, mem, c.memorySize)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if multiGas != expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
			}
		})
	}
}

// EIP-2929 (access lists) copier gas function for EXTCODECOPY
func TestGasExtCodeCopyEIP2929(t *testing.T) {
	tests := []struct {
		name        string
		prewarm     bool
		expectDelta uint64
	}{
		{
			name:        "cold access charges storage-access gas",
			prewarm:     false,
			expectDelta: params.ColdAccountAccessCostEIP2929 - params.WarmStorageReadCostEIP2929,
		},
		{
			name:        "warm access does not charge extra",
			prewarm:     true,
			expectDelta: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statedb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			evm := NewEVM(BlockContext{}, statedb, params.TestChainConfig, Config{})

			addr := common.HexToAddress("0x1234567890abcdef1234567890abcdef12345678")
			if tt.prewarm {
				evm.StateDB.AddAddressToAccessList(addr)
			}

			caller := common.Address{}
			contractAddr := common.Address{1}
			contractGas := uint64(100000)
			contract := NewContract(caller, contractAddr, new(uint256.Int), NewGasBudget(contractGas, 0), nil)

			stack := newStackForTesting()
			stack.push(new(uint256.Int).SetUint64(0))
			stack.push(new(uint256.Int).SetUint64(0))
			stack.push(new(uint256.Int).SetUint64(0))
			stack.push(new(uint256.Int).SetBytes(addr.Bytes())) // top of stack = address
			mem := NewMemory()

			// run
			multiGas, err := gasExtCodeCopyEIP2929(evm, contract, stack, mem, 0)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			got := multiGas.Get(multigas.ResourceKindStorageAccessRead)
			if got != tt.expectDelta {
				t.Errorf("expected storage-access delta %d, got %d", tt.expectDelta, got)
			}

			// Cold access should promote address to warm
			if !evm.StateDB.AddressInAccessList(addr) {
				t.Errorf("expected address to be in access list after access")
			}
		})
	}
}

// Test `gasEip2929AccountCheck` gas helper test, checks only EIP-2929 cold -> warm delta charged.
func TestGasEip2929AccountCheck(t *testing.T) {
	tests := []struct {
		name    string
		prewarm bool   // pre-add to access list
		addrHex string // target address
	}{
		{
			name:    "cold account -> charge cold-warm delta",
			prewarm: false,
			addrHex: "0x00000000000000000000000000000000000000AA",
		},
		{
			name:    "warm account -> zero",
			prewarm: true,
			addrHex: "0x00000000000000000000000000000000000000BB",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// EVM
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			evm := NewEVM(BlockContext{BlockNumber: big.NewInt(0)}, stateDb, params.TestChainConfig, Config{})

			contract := NewContract(common.Address{}, common.HexToAddress("0xBEEF"), new(uint256.Int), NewGasBudget(100000, 0), nil)

			addr := common.HexToAddress(tt.addrHex)
			if tt.prewarm {
				stateDb.AddAddressToAccessList(addr)
			}

			// Set up stack: top = address
			stack := newStackForTesting()
			stack.push(new(uint256.Int).SetBytes(addr.Bytes()))

			mem := NewMemory()

			var expectedMultiGas multigas.MultiGas
			if tt.prewarm {
				expectedMultiGas = multigas.ZeroGas()
			} else {
				extra := params.ColdAccountAccessCostEIP2929 - params.WarmStorageReadCostEIP2929
				expectedMultiGas = multigas.StorageAccessReadGas(extra)
			}

			multiGas, err := gasEip2929AccountCheck(evm, contract, stack, mem, 0)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if multiGas != expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
			}
		})
	}
}

// Unified gas function test for BALANCE, EXTCODESIZE and EXTCODEHASH
func TestGasBalanceExtCodeSizeExtCodeHash4762(t *testing.T) {
	tests := []struct {
		name       string
		gasFn      gasFunc
		addr       common.Address
		expectZero bool // for EXTCODESIZE

	}{
		{
			name:  "BALANCE cold account -> BasicDataGas",
			gasFn: gasBalance4762,
			addr:  common.HexToAddress("0x00000000000000000000000000000000000000AA"),
		},
		// no precompile logic in balance
		{
			name:  "EXTCODESIZE cold account -> BasicDataGas",
			gasFn: gasExtCodeSize4762,
			addr:  common.HexToAddress("0x00000000000000000000000000000000000000AB"),
		},
		{
			name:       "EXTCODESIZE precompile -> zero",
			gasFn:      gasExtCodeSize4762,
			addr:       common.HexToAddress("0x0000000000000000000000000000000000000001"),
			expectZero: true,
		},
		{
			name:  "EXTCODEHASH cold account -> BasicDataGas",
			gasFn: gasExtCodeHash4762,
			addr:  common.HexToAddress("0x00000000000000000000000000000000000000AC"),
		},
		{
			name:       "EXTCODEHASH precompile -> zero",
			gasFn:      gasExtCodeHash4762,
			addr:       common.HexToAddress("0x0000000000000000000000000000000000000001"),
			expectZero: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// EVM + AccessEvents
			stateDb, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			evm := NewEVM(BlockContext{BlockNumber: big.NewInt(0)}, stateDb, params.TestChainConfig, Config{})
			evm.AccessEvents = state.NewAccessEvents()

			contract := NewContract(common.Address{}, common.HexToAddress("0xBEEF"), new(uint256.Int), NewGasBudget(100000, 0), nil)

			// Set up stack: top = address
			stack := newStackForTesting()
			stack.push(new(uint256.Int).SetBytes(tt.addr.Bytes()))

			mem := NewMemory()

			// expectedMultiGas
			var expectedMultiGas multigas.MultiGas
			if tt.expectZero {
				expectedMultiGas = multigas.ZeroGas()
			} else {
				basicDataGas := evm.AccessEvents.BasicDataGas(tt.addr, false, contract.Gas.RegularGas, true)
				expectedMultiGas = multigas.StorageAccessReadGas(basicDataGas)
			}

			// Reset AccessEvents so the call sees the same state
			evm.AccessEvents = state.NewAccessEvents()

			multiGas, err := tt.gasFn(evm, contract, stack, mem, 0)
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if multiGas != expectedMultiGas {
				t.Errorf("Expected multi gas %d, got %d", expectedMultiGas, multiGas)
			}
		})
	}
}
