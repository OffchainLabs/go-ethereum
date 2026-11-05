package arbitrum_types

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidPublishParams is wrapped by every Validate error.
var ErrInvalidPublishParams = errors.New("invalid transaction publish parameters")

// PublishTxnRequestParams configures one transaction submission. The zero value is a plain
// submission; any value must pass Validate.
type PublishTxnRequestParams struct {
	// Timeout bounds the wait for the answer; zero means only the publisher's own limits apply.
	Timeout     time.Duration
	WaitMode    TxWaitMode
	Conditional *ConditionalOptions
}

// Allow only valid combinations of Timeout, WaitMode, and Conditional options.
// * `eth_sendRawTransaction` must use a non-receipt returning TxWaitMode and cannot have a timeout
// * `eth_sendRawTransactionConditional` must use a non-receipt returning TxWaitMode and cannot have a timeout
// * `eth_sendRawTransactionSync` must use a receipt returning TxWaitMode and can have a timeout
func (p PublishTxnRequestParams) Validate() error {
	if p.Timeout < 0 {
		return fmt.Errorf("%w: negative timeout %v", ErrInvalidPublishParams, p.Timeout)
	}
	switch p.WaitMode {
	case NoReceiptAtAdmission, NoReceiptAtBlockPersisted:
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
