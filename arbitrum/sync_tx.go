package arbitrum

import (
	"context"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/internal/ethapi"
)

// SyncTxPublisher is implemented by an ArbInterface that can answer eth_sendRawTransactionSync
// itself, e.g. by forwarding it to the sequencer. served is false when the default handler
// should wait for the local chain to include the tx.
type SyncTxPublisher interface {
	PublishTransactionSync(ctx context.Context, tx *types.Transaction, timeout time.Duration) (receipt map[string]interface{}, served bool, err error)
}

var _ ethapi.SyncTxBackend = (*APIBackend)(nil)

// SendTxSync implements ethapi.SyncTxBackend.
func (a *APIBackend) SendTxSync(ctx context.Context, tx *types.Transaction, timeout time.Duration) (map[string]interface{}, bool, error) {
	publisher, ok := a.b.arb.(SyncTxPublisher)
	if !ok {
		return nil, false, nil
	}
	return publisher.PublishTransactionSync(ctx, tx, timeout)
}
