// Copyright 2026, Offchain Labs, Inc.
// For license information, see https://github.com/OffchainLabs/nitro/blob/master/LICENSE.md

package arbitrum

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/arbitrum_types"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

// recordingPublisher records the params of each PublishTransaction call. The embedded
// interface is nil: calling any other method panics.
type recordingPublisher struct {
	ArbInterface
	received []arbitrum_types.PublishTxnRequestParams
}

func (p *recordingPublisher) PublishTransaction(_ context.Context, _ *types.Transaction, params arbitrum_types.PublishTxnRequestParams) (arbitrum_types.TxReceipt, error) {
	p.received = append(p.received, params)
	return nil, nil
}

func TestPublishTransactionValidatesParams(t *testing.T) {
	publisher := &recordingPublisher{}
	backend := &APIBackend{b: &Backend{arb: publisher}}
	tx := types.NewTx(&types.LegacyTx{})

	invalid := arbitrum_types.PublishTxnRequestParams{
		WaitMode:    arbitrum_types.ProvisionalReceiptAtExecution,
		Conditional: &arbitrum_types.ConditionalOptions{},
	}
	if _, err := backend.PublishTransaction(context.Background(), tx, invalid); !errors.Is(err, arbitrum_types.ErrInvalidPublishParams) {
		t.Fatalf("PublishTransaction with invalid params: got err %v, want ErrInvalidPublishParams", err)
	}

	valid := arbitrum_types.PublishTxnRequestParams{
		WaitMode: arbitrum_types.ProvisionalReceiptAtExecution,
		Timeout:  time.Second,
	}
	if _, err := backend.PublishTransaction(context.Background(), tx, valid); err != nil {
		t.Fatalf("PublishTransaction with valid params: got err %v, want nil", err)
	}
	if len(publisher.received) != 1 || publisher.received[0] != valid {
		t.Fatalf("publisher received %+v, want exactly the valid params %+v", publisher.received, valid)
	}
}

func TestFeeHistoryRewardPercentileLimit(t *testing.T) {
	backend := &APIBackend{}

	tooMany := make([]float64, maxQueryLimit+1)
	_, _, _, _, _, _, err := backend.FeeHistory(context.Background(), 1, rpc.LatestBlockNumber, tooMany)
	if !errors.Is(err, errInvalidPercentile) {
		t.Fatalf("FeeHistory with %d percentiles: got err %v, want errInvalidPercentile", len(tooMany), err)
	}

	atLimit := make([]float64, maxQueryLimit)
	_, _, _, _, _, _, err = backend.FeeHistory(context.Background(), 1, rpc.LatestBlockNumber, atLimit)
	if errors.Is(err, errInvalidPercentile) {
		t.Fatalf("FeeHistory with %d percentiles: got errInvalidPercentile, want it to pass the bound", len(atLimit))
	}
	if err == nil {
		t.Fatal("FeeHistory on a zero-value backend should still error (ArbOS not installed)")
	}
}
