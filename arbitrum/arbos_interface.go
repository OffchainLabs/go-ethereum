package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	// PublishTransaction submits tx and returns at the point params.WaitMode asks for, with a
	// receipt exactly when params.WaitMode.ReturnsReceipt().
	PublishTransaction(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (arbitrum_types.JsonReceipt, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
