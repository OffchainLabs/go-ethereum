package arbitrum_types

// TxWaitMode says when a transaction submission returns to the caller.
type TxWaitMode uint8

const (
	// WaitForCompletion returns once the transaction is in a committed block, or was finally
	// rejected. This is the classic blocking submission; the returned receipt is nil.
	WaitForCompletion TxWaitMode = iota
	// WaitForExecution returns as soon as the transaction has executed, with a snapshot of its
	// provisional receipt, or as soon as it is known that it never will execute here. The block
	// is not finished at that point and can still fail, so the receipt carries no block fields.
	WaitForExecution
)

func (m TxWaitMode) String() string {
	switch m {
	case WaitForCompletion:
		return "completion"
	case WaitForExecution:
		return "execution"
	default:
		return "unknown"
	}
}
