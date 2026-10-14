package ethapi

import (
	"context"
	"errors"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
)

// SyncTxBackend is implemented by a Backend that can answer eth_sendRawTransactionSync
// itself, such as an Arbitrum node that forwards the call to the sequencer. served is false
// when the default handler should submit the tx and wait for the local chain to include it.
type SyncTxBackend interface {
	SendTxSync(ctx context.Context, tx *types.Transaction, timeout time.Duration) (receipt map[string]interface{}, served bool, err error)
}

// checkSubmittable runs the checks SubmitTransaction makes before handing a tx to the backend.
func checkSubmittable(b Backend, tx *types.Transaction) error {
	// If the transaction fee cap is already specified, ensure the
	// fee of the given transaction is _reasonable_.
	if err := checkTxFee(tx.GasPrice(), tx.Gas(), b.RPCTxFeeCap()); err != nil {
		return err
	}
	if !b.UnprotectedAllowed() && !tx.Protected() {
		// Ensure only eip155 signed transactions are submitted if EIP155Required is set.
		return errors.New("only replay-protected (EIP-155) transactions allowed over RPC")
	}
	return nil
}

// txSyncTimeout is how long eth_sendRawTransactionSync waits for the receipt.
func txSyncTimeout(b Backend, timeoutMs *uint64) time.Duration {
	if timeoutMs == nil || *timeoutMs == 0 {
		return b.RPCTxSyncDefaultTimeout()
	}
	return min(time.Duration(*timeoutMs)*time.Millisecond, b.RPCTxSyncMaxTimeout())
}
