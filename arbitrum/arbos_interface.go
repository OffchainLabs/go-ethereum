package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	// PublishTransaction submits tx and answers at the point submission.AnswerAt() names, with
	// a receipt exactly for arbitrum_types.Sync.
	PublishTransaction(ctx context.Context, tx *types.Transaction, submission arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
