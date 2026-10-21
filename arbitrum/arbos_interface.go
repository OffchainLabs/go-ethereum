package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	PublishTransaction(ctx context.Context, tx *types.Transaction, options *arbitrum_types.ConditionalOptions) error
	// PublishTransactionWithReceipt submits tx and returns its receipt at the point
	// params.WaitMode asks for, or the error that ended the submission; never (nil, nil).
	PublishTransactionWithReceipt(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
