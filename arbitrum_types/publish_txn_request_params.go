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
	// Conditional returns the eth_sendRawTransactionConditional options, nil for a plain tx.
	Conditional() *ConditionalOptions
	// txSubmission seals the set: only this package can add a kind.
	txSubmission()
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
// Timeout bounds the wait and withdraws a transaction that has not been answered; zero means
// no request bound, the sequencer's own queue limits still apply.
type Sync struct {
	Timeout time.Duration
}

func (Admit) AnswerAt() AnswerPoint                   { return AnswerAtAdmission }
func (s Admit) Conditional() *ConditionalOptions      { return s.Options }
func (Admit) txSubmission()                           {}
func (WaitSealed) AnswerAt() AnswerPoint              { return AnswerAtSealed }
func (s WaitSealed) Conditional() *ConditionalOptions { return s.Options }
func (WaitSealed) txSubmission()                      {}
func (Sync) AnswerAt() AnswerPoint                    { return AnswerAtExecution }
func (Sync) Conditional() *ConditionalOptions         { return nil }
func (Sync) txSubmission()                            {}
