package arbitrum_types

import "time"

// PublishTxnRequestParams carries per-request settings from the RPC handler to Nitro's
// transaction publisher.
type PublishTxnRequestParams struct {
	// Timeout is how long eth_sendRawTransactionSync may wait for the receipt.
	Timeout time.Duration
	// WaitMode is the point at which the live sequencer answers: WaitForExecution returns the
	// provisional receipt as soon as the tx has executed, WaitForCompletion returns no receipt
	// once the tx is in a committed block and leaves the receipt lookup to the handler.
	WaitMode TxWaitMode
}
