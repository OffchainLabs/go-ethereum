// Copyright 2014 The go-ethereum Authors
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

package vm

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/log"
)

// Depth returns the current depth
func (evm *EVM) Depth() int {
	return evm.depth
}

func (evm *EVM) IncrementDepth() {
	evm.depth += 1
}

func (evm *EVM) DecrementDepth() {
	evm.depth -= 1
}

func (evm *EVM) JumpDests() JumpDestCache {
	return evm.jumpDests
}

type TxProcessingHook interface {
	StartTxHook() (bool, uint64, error, []byte) // return 4-tuple rather than *struct to avoid an import cycle
	GasChargingHook(gasRemaining *uint64, intrinsicGas uint64) (common.Address, error)
	// RevertedTxHook handles pre-recorded reverted transactions and filtered transactions.
	// Returns an error if the tx should not execute normally.
	// If error is non-nil, the transaction should be treated as reverted.
	RevertedTxHook(gasRemaining *uint64) error
	PushContract(contract *Contract)
	PopContract()
	HeldGas() uint64
	NonrefundableGas() uint64
	CollectTips() bool
	PosterGas() uint64
	// EndTxHook runs after gas settlement. gasLeft is the gas returned to the
	// sender, gasUsedBeforeRefund is the gas charged before the EIP-3529 refund
	// was applied, and gasRefund is that refund.
	EndTxHook(gasLeft uint64, gasUsedBeforeRefund uint64, gasRefund uint64, evmSuccess bool)
	ScheduledTxes() types.Transactions
	L1BlockNumber(blockCtx BlockContext) (uint64, error)
	L1BlockHash(blockCtx BlockContext, l1BlocKNumber uint64) (common.Hash, error)
	GasPriceOp(evm *EVM) *big.Int
	FillReceiptInfo(receipt *types.Receipt)
	MsgIsNonMutating() bool
	ExecuteWASM(scope *ScopeContext, input []byte, evm *EVM) ([]byte, error)
	IsCalldataPricingIncreaseEnabled() bool
	IsCalldataPricingIncrease7976And7981Enabled() bool
}

type DefaultTxProcessor struct {
	evm *EVM
}

func (p DefaultTxProcessor) StartTxHook() (bool, uint64, error, []byte) {
	return false, 0, nil, nil
}

func (p DefaultTxProcessor) GasChargingHook(_ *uint64, _ uint64) (common.Address, error) {
	return p.evm.Context.Coinbase, nil
}

func (p DefaultTxProcessor) PushContract(_ *Contract) {}

func (p DefaultTxProcessor) PopContract() {}

func (p DefaultTxProcessor) HeldGas() uint64 { return 0 }

func (p DefaultTxProcessor) NonrefundableGas() uint64 { return 0 }

func (p DefaultTxProcessor) CollectTips() bool { return true }

func (p DefaultTxProcessor) PosterGas() uint64 { return 0 }

func (p DefaultTxProcessor) EndTxHook(_ uint64, _ uint64, _ uint64, _ bool) {}

func (p DefaultTxProcessor) ScheduledTxes() types.Transactions {
	return types.Transactions{}
}

func (p DefaultTxProcessor) L1BlockNumber(blockCtx BlockContext) (uint64, error) {
	return blockCtx.BlockNumber.Uint64(), nil
}

func (p DefaultTxProcessor) L1BlockHash(blockCtx BlockContext, l1BlocKNumber uint64) (common.Hash, error) {
	return blockCtx.GetHash(l1BlocKNumber), nil
}

func (p DefaultTxProcessor) GasPriceOp(evm *EVM) *big.Int {
	return evm.GasPrice.ToBig()
}

func (p DefaultTxProcessor) FillReceiptInfo(*types.Receipt) {}

func (p DefaultTxProcessor) MsgIsNonMutating() bool {
	return false
}

func (p DefaultTxProcessor) ExecuteWASM(_ *ScopeContext, _ []byte, evm *EVM) ([]byte, error) {
	log.Crit("tried to execute WASM with default processing hook")
	return nil, nil
}

// The default behavior for go-ethereum is to enable calldata pricing increase. (EIP-7623)
func (p DefaultTxProcessor) IsCalldataPricingIncreaseEnabled() bool {
	return true
}

// Vanilla go-ethereum activates EIP-7976 and EIP-7981 through the Amsterdam
// fork rule, so the hook adds nothing.
func (p DefaultTxProcessor) IsCalldataPricingIncrease7976And7981Enabled() bool {
	return false
}

func (p DefaultTxProcessor) RevertedTxHook(_ *uint64) error {
	return nil
}
