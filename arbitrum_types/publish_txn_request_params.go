package arbitrum_types

import "time"

// PublishTxnRequestParams is the closed set of ways to submit a transaction to the sequencer. A
// kind says when the submitter is answered; only Sync answers with a receipt, and only Sync has a
// timeout.
// Conditional options travel on the kinds that eth_sendRawTransactionConditional can express.
type PublishTxnRequestParams interface {
	// AnswerAt is the point at which the sequencer answers the submitter. At AnswerAtExecution
	// the block builder puts the execution snapshot on the result channel; otherwise nothing is
	// put there before the terminal result.
	AnswerAt() AnswerPoint
	// ForwardAs is the RPC method a forwarder relays the submission over.
	ForwardAs() ForwardMethod
	// Conditional returns the eth_sendRawTransactionConditional options, nil for a plain tx.
	Conditional() *ConditionalOptions
	// RequestTimeout bounds the wait for the answer; zero means no request bound. Only Sync has one.
	RequestTimeout() time.Duration
	// txSubmission seals the set: only this package can add a kind.
	txSubmission()
}

// ForwardMethod is the RPC method a forwarder relays a submission over.
type ForwardMethod uint8

const (
	// ForwardPlain relays over eth_sendRawTransaction; the target answers once sealed.
	ForwardPlain ForwardMethod = iota
	// ForwardConditional relays over eth_sendRawTransactionConditional, the one method that
	// carries conditional options; the target answers once sealed.
	ForwardConditional
	// ForwardSync relays over eth_sendRawTransactionSync; the target answers with the
	// provisional receipt.
	ForwardSync
)

func (m ForwardMethod) String() string {
	switch m {
	case ForwardPlain:
		return "eth_sendRawTransaction"
	case ForwardConditional:
		return "eth_sendRawTransactionConditional"
	case ForwardSync:
		return "eth_sendRawTransactionSync"
	default:
		return "unknown"
	}
}

// forwardSealed is the wire method for a kind answered no earlier than the seal: no method
// answers at admission, so Admit travels as WaitSealed does.
func forwardSealed(options *ConditionalOptions) ForwardMethod {
	if options != nil {
		return ForwardConditional
	}
	return ForwardPlain
}

// AnswerPoint is the point in a transaction's life at which its submitter is answered.
type AnswerPoint uint8

const (
	// AnswerAtSealed answers once the transaction is in a committed block, or was finally
	// rejected.
	AnswerAtSealed AnswerPoint = iota
	// AnswerAtExecution answers as soon as the transaction has executed, or as soon as it is
	// known that it never will execute here. The block is not finished at that point and can
	// still fail.
	AnswerAtExecution
	// AnswerAtAdmission answers once the transaction is accepted into the sequencer's queue.
	// Reserved: the sequencer serves it as AnswerAtSealed for now.
	AnswerAtAdmission
)

func (p AnswerPoint) String() string {
	switch p {
	case AnswerAtSealed:
		return "sealed"
	case AnswerAtExecution:
		return "execution"
	case AnswerAtAdmission:
		return "admission"
	default:
		return "unknown"
	}
}

// Admit is answered once the transaction is queued, with no receipt. Reserved: it is served as
// WaitSealed until admission answering exists.
type Admit struct {
	Options *ConditionalOptions
}

// WaitSealed is answered once the transaction's block is sealed or the transaction is finally
// rejected, with no receipt. This is eth_sendRawTransaction and
// eth_sendRawTransactionConditional.
type WaitSealed struct {
	Options *ConditionalOptions
}

// Sync is answered as soon as the transaction has executed, with its provisional receipt.
// Timeout bounds the wait and withdraws a transaction that has not been answered; zero
// means no request bound, the sequencer's own queue limits still apply.
type Sync struct {
	Timeout time.Duration
}

func (Admit) AnswerAt() AnswerPoint              { return AnswerAtAdmission }
func (s Admit) ForwardAs() ForwardMethod         { return forwardSealed(s.Options) }
func (s Admit) Conditional() *ConditionalOptions { return s.Options }
func (Admit) RequestTimeout() time.Duration      { return 0 }
func (Admit) txSubmission()                      {}

func (WaitSealed) AnswerAt() AnswerPoint              { return AnswerAtSealed }
func (s WaitSealed) ForwardAs() ForwardMethod         { return forwardSealed(s.Options) }
func (s WaitSealed) Conditional() *ConditionalOptions { return s.Options }
func (WaitSealed) RequestTimeout() time.Duration      { return 0 }
func (WaitSealed) txSubmission()                      {}

func (Sync) AnswerAt() AnswerPoint            { return AnswerAtExecution }
func (Sync) ForwardAs() ForwardMethod         { return ForwardSync }
func (Sync) Conditional() *ConditionalOptions { return nil }
func (s Sync) RequestTimeout() time.Duration  { return s.Timeout }
func (Sync) txSubmission()                    {}
