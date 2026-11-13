package arbitrum_types

import "fmt"

// TxReceipt is a transaction receipt as a map of the fields eth_getTransactionReceipt returns.
type TxReceipt = map[string]interface{}

// TxWaitMode says when a transaction submission returns and what it returns.
type TxWaitMode uint8

const (
	// NoReceiptAtBlockPersisted returns once the tx is in a block or finally rejected, without a receipt.
	NoReceiptAtBlockPersisted TxWaitMode = iota
	// ProvisionalReceiptAtExecution returns once the tx has executed, with a receipt that has no
	// block fields: the block is unfinished and can still fail.
	ProvisionalReceiptAtExecution
	// NoReceiptAtAdmission returns once the sequencer has admitted the tx to its queue, without a
	// receipt. A tx dropped after that is not reported to the submitter.
	NoReceiptAtAdmission
)

func (m TxWaitMode) ReturnsReceipt() bool {
	switch m {
	case ProvisionalReceiptAtExecution:
		return true
	default:
		return false
	}
}

func (m TxWaitMode) String() string {
	switch m {
	case NoReceiptAtBlockPersisted:
		return "no receipt at block persisted"
	case ProvisionalReceiptAtExecution:
		return "provisional receipt at execution"
	case NoReceiptAtAdmission:
		return "no receipt at admission"
	default:
		return fmt.Sprintf("unknown(%d)", uint8(m))
	}
}
