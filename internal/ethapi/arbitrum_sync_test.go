package ethapi

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/consensus/ethash"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
)

// publisherTestBackend answers PublishTransactionWithReceipt through publish.
type publisherTestBackend struct {
	*testBackend
	viaPublisher bool
	publish      func(tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)
}

func (b *publisherTestBackend) RPCTxSyncViaPublisher() bool { return b.viaPublisher }

func (b *publisherTestBackend) PublishTransactionWithReceipt(ctx context.Context, tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
	return b.publish(tx, params)
}

func newPublisherTestAPI(t *testing.T, viaPublisher bool, publish func(*types.Transaction, arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error)) (*TransactionAPI, *publisherTestBackend) {
	genesis := &core.Genesis{Config: params.TestChainConfig, Alloc: types.GenesisAlloc{}}
	b := &publisherTestBackend{testBackend: newTestBackend(t, 0, genesis, ethash.NewFaker(), nil), viaPublisher: viaPublisher, publish: publish}
	b.autoMine = true
	return NewTransactionAPI(b, new(AddrLocker)), b
}

func TestSendRawTransactionSync_ViaPublisherOffSubmitsLocally(t *testing.T) {
	t.Parallel()
	api, b := newPublisherTestAPI(t, false, func(*types.Transaction, arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
		t.Error("publisher called with tx-sync-via-publisher off")
		return nil, nil
	})
	raw, _ := makeSelfSignedRaw(t, api, b.acc.Address)
	receipt, err := api.SendRawTransactionSync(context.Background(), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := receipt["blockNumber"]; !ok || b.sentTx == nil {
		t.Fatalf("expected the locally mined receipt, got %v", receipt)
	}
}

func TestSendRawTransactionSync_ViaPublisherReturnsPublisherReceipt(t *testing.T) {
	t.Parallel()
	var gotParams arbitrum_types.PublishTxnRequestParams
	api, b := newPublisherTestAPI(t, true, func(tx *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
		gotParams = params
		return map[string]interface{}{"transactionHash": tx.Hash()}, nil
	})
	raw, tx := makeSelfSignedRaw(t, api, b.acc.Address)
	timeoutMs := uint64(1234)
	receipt, err := api.SendRawTransactionSync(context.Background(), raw, &timeoutMs)
	if err != nil || receipt["transactionHash"] != tx.Hash() {
		t.Fatalf("got %v, %v; want the publisher's receipt", receipt, err)
	}
	if gotParams.Timeout != 1234*time.Millisecond {
		t.Fatalf("publisher got timeout %v, want 1.234s", gotParams.Timeout)
	}
	if b.sentTx != nil {
		t.Fatal("tx was also submitted locally")
	}
}

func TestSendRawTransactionSync_ViaPublisherWaitsForBlockOfSubmittedTx(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		blockBeforeReply bool
	}{
		// The block lands before the publisher replies: missed unless the handler subscribed first.
		{name: "block before publisher replies", blockBeforeReply: true},
		{name: "block after publisher replies", blockBeforeReply: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var b *publisherTestBackend
			var api *TransactionAPI
			api, b = newPublisherTestAPI(t, true, func(tx *types.Transaction, _ arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
				// Submitted elsewhere (as by a sequencer); the block reaches this node as a chain event.
				if tc.blockBeforeReply {
					sendTestBlockEvent(b, tx)
				} else {
					go sendTestBlockEvent(b, tx)
				}
				return nil, nil
			})
			b.autoMine = false
			raw, tx := makeSelfSignedRaw(t, api, b.acc.Address)
			timeoutMs := uint64(2000)
			receipt, err := api.SendRawTransactionSync(context.Background(), raw, &timeoutMs)
			if err != nil {
				t.Fatalf("expected the receipt from the block event, got %v", err)
			}
			if receipt["transactionHash"] != tx.Hash() || receipt["blockHash"] != fakeBlockHash(tx.Hash()) {
				t.Fatalf("unexpected receipt %v", receipt)
			}
			if b.sentTx != nil {
				t.Fatal("tx was submitted a second time")
			}
		})
	}
}

// sendTestBlockEvent announces a block holding tx, as the chain does once it is sequenced.
func sendTestBlockEvent(b *publisherTestBackend, tx *types.Transaction) {
	num := b.chain.CurrentHeader().Number.Uint64() + 1
	b.chainFeed.Send(core.ChainEvent{
		Header: &types.Header{Number: new(big.Int).SetUint64(num)},
		Receipts: types.Receipts{{
			TxHash: tx.Hash(), Status: types.ReceiptStatusSuccessful, BlockHash: fakeBlockHash(tx.Hash()),
			BlockNumber: new(big.Int).SetUint64(num), CumulativeGasUsed: 21000, GasUsed: 21000,
		}},
		Transactions: types.Transactions{tx},
	})
}

func TestSendRawTransactionSync_ViaPublisherReturnsPublisherError(t *testing.T) {
	t.Parallel()
	publishErr := errors.New("relayed")
	api, b := newPublisherTestAPI(t, true, func(*types.Transaction, arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
		return nil, publishErr
	})
	raw, _ := makeSelfSignedRaw(t, api, b.acc.Address)
	if _, err := api.SendRawTransactionSync(context.Background(), raw, nil); !errors.Is(err, publishErr) {
		t.Fatalf("got %v, want the publisher's error", err)
	}
	if b.sentTx != nil {
		t.Fatal("tx was also submitted locally")
	}
}
