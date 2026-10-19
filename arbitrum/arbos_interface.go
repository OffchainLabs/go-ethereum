package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	PublishTransaction(ctx context.Context, tx *types.Transaction, options *arbitrum_types.ConditionalOptions) error
	// PublishTransactionWithReceipt publishes tx and returns its receipt. (nil, nil) means not
	// handled, and the caller submits the tx itself, so it must never be returned once tx was sent.
	PublishTransactionWithReceipt(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
