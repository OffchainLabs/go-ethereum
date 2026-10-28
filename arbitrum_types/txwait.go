package arbitrum_types

// TxWaitMode says when a transaction submission returns to the caller and what it returns.
// Each value names both, so a publisher and a forwarder can act on the mode alone.
type TxWaitMode uint8

const (
	// NoReceiptAtCompletion returns once the transaction is in a committed block, or was
	// finally rejected, with no receipt. This is the classic blocking submission.
	NoReceiptAtCompletion TxWaitMode = iota
	// ProvisionalReceiptAtExecution returns as soon as the transaction has executed, with a
	// snapshot of its provisional receipt, or as soon as it is known that it never will execute
	// here. The block is not finished at that point and can still fail, so the receipt carries
	// no block fields.
	ProvisionalReceiptAtExecution
	// FinalReceiptAtCompletion returns as NoReceiptAtCompletion does, with the final receipt
	// the chain holds by then.
	FinalReceiptAtCompletion
	// NoReceiptAtAdmission returns once the transaction is accepted into the sequencer's queue,
	// with no receipt. Reserved: it is served as NoReceiptAtCompletion for now.
	NoReceiptAtAdmission
)

// ReturnsReceipt says whether a submission in this mode answers with a receipt.
func (m TxWaitMode) ReturnsReceipt() bool {
	switch m {
	case ProvisionalReceiptAtExecution, FinalReceiptAtCompletion:
		return true
	default:
		return false
	}
}

func (m TxWaitMode) String() string {
	switch m {
	case NoReceiptAtCompletion:
		return "no receipt at completion"
	case ProvisionalReceiptAtExecution:
		return "provisional receipt at execution"
	case FinalReceiptAtCompletion:
		return "final receipt at completion"
	case NoReceiptAtAdmission:
		return "no receipt at admission"
	default:
		return "unknown"
	}
}
