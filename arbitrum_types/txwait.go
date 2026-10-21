package arbitrum_types

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// TxWaitMode says when a transaction submission returns to the caller.
type TxWaitMode uint8

const (
	// WaitForCompletion returns once the transaction is in a committed block, or was finally
	// rejected. This is the classic blocking submission; the returned receipt is nil.
	WaitForCompletion TxWaitMode = iota
	// WaitForExecution returns as soon as the transaction has executed, with a snapshot of its
	// provisional receipt, or as soon as it is known that it never will execute here. The block
	// is not finished at that point and can still fail, so the receipt carries no block fields.
	WaitForExecution
)

func (m TxWaitMode) String() string {
	switch m {
	case WaitForCompletion:
		return "completion"
	case WaitForExecution:
		return "execution"
	default:
		return "unknown"
	}
}

// Result is a value or the error that prevented it.
type Result[T any] struct {
	Value T
	Err   error
}

// TxExecution is what a WaitForExecution submitter receives: everything known about the
// transaction the moment it has executed, before its block is complete. Header and Receipt
// point at the live block state until Snapshot is taken; the block builder keeps modifying
// both until the block is finished.
type TxExecution struct {
	// Set by the block builder.
	Header  *types.Header      // the block under construction
	Tx      *types.Transaction // the user transaction
	Receipt *types.Receipt     // provisional; its position in the block is Receipt.TransactionIndex
	// Set by the sequencer.
	PGARound    uint64 // the priority auction round the tx was included in, 0 without PGA
	Timeboosted bool   // whether the tx came through the express lane
}

// Snapshot returns a copy that shares no mutable memory with the live block: Receipt through
// CopyReceipt and Header through types.CopyHeader. Tx is immutable and shared.
func (e TxExecution) Snapshot() *TxExecution {
	cp := e
	cp.Receipt = CopyReceipt(e.Receipt)
	if e.Header != nil {
		cp.Header = types.CopyHeader(e.Header)
	}
	return &cp
}

// TxResult is the single outcome of a transaction submission: the execution details
// (WaitForExecution only) or the error that ended the submission.
type TxResult = Result[*TxExecution]

// ErrExecutionNotObserved reports a WaitForExecution submission that completed without a local
// execution result, for example because the transaction was forwarded to another sequencer
// after being queued here.
var ErrExecutionNotObserved = errors.New("transaction completed without a local execution result")

// CopyReceipt returns a deep copy of r that shares no mutable memory with it. The block
// builder keeps modifying a receipt until the block is finished, so a receipt handed out
// early must be copied first.
func CopyReceipt(r *types.Receipt) *types.Receipt {
	if r == nil {
		return nil
	}
	cp := *r
	if r.PostState != nil {
		cp.PostState = append([]byte(nil), r.PostState...)
	}
	cp.EffectiveGasPrice = copyBig(r.EffectiveGasPrice)
	cp.BlobGasPrice = copyBig(r.BlobGasPrice)
	cp.BlockNumber = copyBig(r.BlockNumber)
	if r.Logs != nil {
		cp.Logs = make([]*types.Log, len(r.Logs))
		for i, l := range r.Logs {
			cp.Logs[i] = copyLog(l)
		}
	}
	return &cp
}

func copyLog(l *types.Log) *types.Log {
	if l == nil {
		return nil
	}
	cp := *l
	if l.Topics != nil {
		cp.Topics = append([]common.Hash(nil), l.Topics...)
	}
	if l.Data != nil {
		cp.Data = append([]byte(nil), l.Data...)
	}
	return &cp
}

func copyBig(b *big.Int) *big.Int {
	if b == nil {
		return nil
	}
	return new(big.Int).Set(b)
}
