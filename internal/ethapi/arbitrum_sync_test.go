package ethapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/consensus/ethash"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
)

// syncTestBackend answers eth_sendRawTransactionSync through sendTxSync.
type syncTestBackend struct {
	*testBackend
	sendTxSync func(tx *types.Transaction, timeout time.Duration) (map[string]interface{}, bool, error)
}

func (b *syncTestBackend) SendTxSync(ctx context.Context, tx *types.Transaction, timeout time.Duration) (map[string]interface{}, bool, error) {
	return b.sendTxSync(tx, timeout)
}

func newSyncTestAPI(t *testing.T, sendTxSync func(*types.Transaction, time.Duration) (map[string]interface{}, bool, error)) (*TransactionAPI, *syncTestBackend) {
	genesis := &core.Genesis{Config: params.TestChainConfig, Alloc: types.GenesisAlloc{}}
	b := &syncTestBackend{testBackend: newTestBackend(t, 0, genesis, ethash.NewFaker(), nil), sendTxSync: sendTxSync}
	return NewTransactionAPI(b, new(AddrLocker)), b
}

func TestSendRawTransactionSyncReturnsBackendAnswer(t *testing.T) {
	t.Parallel()
	backendErr := errors.New("relayed")
	var gotTimeout time.Duration
	api, b := newSyncTestAPI(t, func(tx *types.Transaction, timeout time.Duration) (map[string]interface{}, bool, error) {
		gotTimeout = timeout
		return map[string]interface{}{"transactionHash": tx.Hash()}, true, backendErr
	})
	raw, tx := makeSelfSignedRaw(t, api, b.acc.Address)
	timeoutMs := uint64(1234)
	receipt, err := api.SendRawTransactionSync(context.Background(), raw, &timeoutMs)
	if !errors.Is(err, backendErr) || receipt["transactionHash"] != tx.Hash() {
		t.Fatalf("got %v, %v; want the backend's answer", receipt, err)
	}
	if gotTimeout != 1234*time.Millisecond {
		t.Fatalf("backend got timeout %v, want 1.234s", gotTimeout)
	}
	if b.sentTx != nil {
		t.Fatal("tx was also submitted locally")
	}
}

func TestSendRawTransactionSyncWaitsLocallyWhenBackendDoesNotServe(t *testing.T) {
	t.Parallel()
	api, b := newSyncTestAPI(t, func(*types.Transaction, time.Duration) (map[string]interface{}, bool, error) {
		return nil, false, nil
	})
	b.autoMine = true
	raw, _ := makeSelfSignedRaw(t, api, b.acc.Address)
	receipt, err := api.SendRawTransactionSync(context.Background(), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := receipt["blockNumber"]; !ok {
		t.Fatalf("expected the locally mined receipt, got %v", receipt)
	}
}
