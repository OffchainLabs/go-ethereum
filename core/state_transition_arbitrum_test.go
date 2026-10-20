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
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

// ownerEnabled7976And7981Hook is the default processing hook with the owner-gated
// EIP-7976 and EIP-7981 pricing switched on.
type ownerEnabled7976And7981Hook struct {
	vm.TxProcessingHook
}

func (ownerEnabled7976And7981Hook) IsCalldataPricingIncrease7976And7981Enabled() bool { return true }

// TestOwnerEnabled7976And7981Pricing checks that the processing hook turns on EIP-7976
// and EIP-7981 pricing on a chain whose fork rules leave both off.
func TestOwnerEnabled7976And7981Pricing(t *testing.T) {
	cfg := *params.MergedTestChainConfig
	signer := types.LatestSigner(&cfg)
	if rules := cfg.Rules(big.NewInt(0), true, 0, 0); rules.IsEIP7976 || rules.IsEIP7981 {
		t.Fatal("the fork rules must leave EIP-7976 and EIP-7981 off")
	}
	to := common.HexToAddress("0x1111111111111111111111111111111111111111")
	accessList := types.AccessList{{Address: to, StorageKeys: []common.Hash{common.HexToHash("0xaa")}}}
	data := make([]byte, 4000)

	tests := []struct {
		name        string
		ownerOn     bool
		data        []byte
		accessList  types.AccessList
		wantGasUsed uint64
	}{
		{
			name:        "owner off/calldata floor",
			data:        data,
			wantGasUsed: params.TxGas + uint64(len(data))*params.TxCostFloorPerToken,
		},
		{
			name:        "owner on/calldata floor",
			ownerOn:     true,
			data:        data,
			wantGasUsed: params.TxGas + uint64(len(data))*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
		{
			name:        "owner off/access list intrinsic gas",
			accessList:  accessList,
			wantGasUsed: params.TxGas + params.TxAccessListAddressGas + params.TxAccessListStorageKeyGas,
		},
		{
			name:       "owner on/access list intrinsic gas",
			ownerOn:    true,
			accessList: accessList,
			wantGasUsed: params.TxGas + params.TxAccessListAddressGas + params.TxAccessListStorageKeyGas +
				(common.AddressLength+common.HashLength)*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken7976,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sdb := mkState(types.GenesisAlloc{senderAddr: {Balance: big.NewInt(params.Ether)}})
			ctx := vm.BlockContext{
				CanTransfer: CanTransfer,
				Transfer:    Transfer,
				GetHash:     func(uint64) common.Hash { return common.Hash{} },
				BlockNumber: big.NewInt(0),
				Random:      &common.Hash{},
				Difficulty:  big.NewInt(0),
				BaseFee:     big.NewInt(0),
				BlobBaseFee: big.NewInt(0),
				GasLimit:    60_000_000,
			}
			evm := vm.NewEVM(ctx, sdb, &cfg, vm.Config{NoBaseFee: true})
			if test.ownerOn {
				evm.ProcessingHook = ownerEnabled7976And7981Hook{evm.ProcessingHook}
			}
			tx := types.MustSignNewTx(senderKey, signer, &types.DynamicFeeTx{
				ChainID:    cfg.ChainID,
				Nonce:      0,
				To:         &to,
				Gas:        1_000_000,
				GasFeeCap:  common.Big0,
				GasTipCap:  common.Big0,
				Value:      uint256.NewInt(0).ToBig(),
				Data:       test.data,
				AccessList: test.accessList,
			})
			msg, err := TransactionToMessage(tx, signer, evm.Context.BaseFee, NewMessageReplayContext())
			if err != nil {
				t.Fatalf("to message: %v", err)
			}
			evm.SetTxContext(NewEVMTxContext(msg))
			res, err := newStateTransition(evm, msg, NewGasPool(evm.Context.GasLimit)).execute()
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if res.Err != nil {
				t.Fatalf("tx failed: %v", res.Err)
			}
			if res.UsedGas != test.wantGasUsed {
				t.Fatalf("gas used: got %d, want %d", res.UsedGas, test.wantGasUsed)
			}
		})
	}
}
