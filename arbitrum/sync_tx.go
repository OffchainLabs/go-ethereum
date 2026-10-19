package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core/types"
)

func (a *APIBackend) RPCTxSyncViaPublisher() bool {
	return a.b.config.TxSyncViaPublisher
}

func (a *APIBackend) PublishTransactionWithReceipt(ctx context.Context, tx *types.Transaction, params arbitrum_types.RequestParams) (map[string]interface{}, error) {
	return a.b.arb.PublishTransactionWithReceipt(ctx, tx, params)
}
