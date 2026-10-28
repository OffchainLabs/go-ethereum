package arbitrum_types

import "time"

// PublishTxnRequestParams carries the per-request settings of a transaction submission from
// the RPC handler to Nitro's transaction publisher. The zero value is a plain submission.
type PublishTxnRequestParams struct {
	// Timeout bounds how long the submission may wait for its answer in any wait mode; the
	// tx is withdrawn when it expires. Zero means no request bound, the publisher's own queue
	// limits still apply.
	Timeout time.Duration
	// WaitMode is the point at which the publisher answers: WaitForCompletion once the tx is
	// in a committed block or finally rejected, with no receipt; WaitForExecution as soon as
	// the tx has executed, with its provisional receipt.
	WaitMode TxWaitMode
	// Conditional holds the eth_sendRawTransactionConditional options, nil for a plain tx.
	Conditional *ConditionalOptions
}
