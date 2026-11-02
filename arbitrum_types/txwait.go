package arbitrum_types

// JsonReceipt is a transaction receipt in its eth_getTransactionReceipt JSON shape.
type JsonReceipt = map[string]interface{}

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
)

// ReturnsReceipt says whether a submission in this mode answers with a receipt.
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
	case NoReceiptAtCompletion:
		return "no receipt at completion"
	case ProvisionalReceiptAtExecution:
		return "provisional receipt at execution"
	default:
		return "unknown"
	}
}
