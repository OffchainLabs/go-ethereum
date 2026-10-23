package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	PublishTransaction(ctx context.Context, tx *types.Transaction, options *arbitrum_types.ConditionalOptions) error
	// PublishTransactionWithReceipt submits tx and returns its receipt if it has one. (nil, nil)
	// means tx was submitted but receipt was unavailable, as on the active sequencer, which
	// submits tx locally; eth_sendRawTransactionSync then waits for the tx's block.
	PublishTransactionWithReceipt(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
