package arbitrum_types

import "time"

// PublishTxnRequestParams carries per-request settings from the RPC handler to Nitro's
// transaction publisher. Fields such as a reply mode may be added later.
type PublishTxnRequestParams struct {
	// Timeout is how long eth_sendRawTransactionSync may wait for the receipt.
	Timeout time.Duration
}
