package arbitrum_types

import "time"

// PublishTxnRequestParams are the per-request settings of a transaction submission; the zero
// value is a plain submission.
type PublishTxnRequestParams struct {
	// Timeout bounds the wait for the answer; zero leaves only the publisher's own limits.
	Timeout     time.Duration
	WaitMode    TxWaitMode
	Conditional *ConditionalOptions
}
