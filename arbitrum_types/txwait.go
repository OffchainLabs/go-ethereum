package arbitrum_types

// TxWaitMode says when a transaction submission returns to the caller and, through
// ReturnsReceipt, whether it returns a receipt.
type TxWaitMode uint8

const (
	// WaitForCompletion returns once the transaction is in a committed block, or was finally
	// rejected, with no receipt. This is the classic blocking submission.
	WaitForCompletion TxWaitMode = iota
	// WaitForExecution returns as soon as the transaction has executed, with a snapshot of its
	// provisional receipt, or as soon as it is known that it never will execute here. The block
	// is not finished at that point and can still fail, so the receipt carries no block fields.
	WaitForExecution
	// WaitForCompletionWithReceipt returns as WaitForCompletion does, with the final receipt
	// the chain holds by then.
	WaitForCompletionWithReceipt
)

// ReturnsReceipt says whether a submission in this mode answers with a receipt. The publisher
// asks it rather than knowing the modes; the receipt's kind follows from when the mode returns.
func (m TxWaitMode) ReturnsReceipt() bool {
	switch m {
	case WaitForExecution, WaitForCompletionWithReceipt:
		return true
	default:
		return false
	}
}

func (m TxWaitMode) String() string {
	switch m {
	case WaitForCompletion:
		return "completion"
	case WaitForExecution:
		return "execution"
	case WaitForCompletionWithReceipt:
		return "completion with receipt"
	default:
		return "unknown"
	}
}
