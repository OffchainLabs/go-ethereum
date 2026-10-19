package ethapi

import (
	"context"
	"errors"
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

func TestSendRawTransactionSync_ViaPublisherFallsBackWhenNotHandled(t *testing.T) {
	t.Parallel()
	api, b := newPublisherTestAPI(t, true, func(*types.Transaction, arbitrum_types.PublishTxnRequestParams) (map[string]interface{}, error) {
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
