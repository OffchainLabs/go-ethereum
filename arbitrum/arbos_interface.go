package arbitrum

import (
	"context"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
)

type ArbInterface interface {
	// On success, PublishTransaction returns a receipt exactly when params.WaitMode.ReturnsReceipt().
	PublishTransaction(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (arbitrum_types.TxReceipt, error)
	BlockChain() *core.BlockChain
	ArbNode() interface{}
}
