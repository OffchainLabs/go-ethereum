package arbitrum_types

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidPublishParams marks a PublishTxnRequestParams that is not one of the valid
// combinations. Every caller builds the params in code, so it means a caller bug.
var ErrInvalidPublishParams = errors.New("invalid transaction publish parameters")

// PublishTxnRequestParams are the per-request settings of a transaction submission; the zero
// value is a plain submission. Validate lists the valid combinations.
type PublishTxnRequestParams struct {
	// Timeout bounds the wait for the answer; zero leaves only the publisher's own limits.
	Timeout     time.Duration
	WaitMode    TxWaitMode
	Conditional *ConditionalOptions
}

// Validate reports whether p is one of the valid combinations:
//   - NoReceiptAtBlockPersisted: Timeout is zero; Conditional is optional.
//   - ProvisionalReceiptAtExecution: Conditional is nil, since eth_sendRawTransactionSync has
//     no conditional form a forwarder could send.
//
// Timeout is never negative. Any other WaitMode is invalid.
func (p PublishTxnRequestParams) Validate() error {
	if p.Timeout < 0 {
		return fmt.Errorf("%w: negative timeout %v", ErrInvalidPublishParams, p.Timeout)
	}
	switch p.WaitMode {
	case NoReceiptAtBlockPersisted:
		if p.Timeout != 0 {
			return fmt.Errorf("%w: timeout %v with wait mode %v, which returns no receipt", ErrInvalidPublishParams, p.Timeout, p.WaitMode)
		}
	case ProvisionalReceiptAtExecution:
		if p.Conditional != nil {
			return fmt.Errorf("%w: conditional options with wait mode %v", ErrInvalidPublishParams, p.WaitMode)
		}
	default:
		return fmt.Errorf("%w: wait mode %v", ErrInvalidPublishParams, p.WaitMode)
	}
	return nil
}
