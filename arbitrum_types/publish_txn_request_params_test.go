package arbitrum_types

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPublishTxnRequestParamsValidate(t *testing.T) {
	conditional := &ConditionalOptions{}
	tests := []struct {
		name        string
		params      PublishTxnRequestParams
		wantInvalid bool
		wantInMsg   string
	}{
		{name: "zero value is a plain submission", params: PublishTxnRequestParams{}},
		{name: "no receipt with conditional", params: PublishTxnRequestParams{WaitMode: NoReceiptAtBlockPersisted, Conditional: conditional}},
		{name: "provisional with timeout", params: PublishTxnRequestParams{WaitMode: ProvisionalReceiptAtExecution, Timeout: time.Second}},
		{name: "provisional without timeout", params: PublishTxnRequestParams{WaitMode: ProvisionalReceiptAtExecution}},

		{name: "no receipt with timeout", params: PublishTxnRequestParams{WaitMode: NoReceiptAtBlockPersisted, Timeout: time.Second}, wantInvalid: true, wantInMsg: "timeout"},
		{name: "provisional with conditional", params: PublishTxnRequestParams{WaitMode: ProvisionalReceiptAtExecution, Conditional: conditional}, wantInvalid: true, wantInMsg: "conditional"},
		{name: "unknown wait mode", params: PublishTxnRequestParams{WaitMode: TxWaitMode(99)}, wantInvalid: true, wantInMsg: "unknown(99)"},
		{name: "negative timeout", params: PublishTxnRequestParams{WaitMode: ProvisionalReceiptAtExecution, Timeout: -time.Second}, wantInvalid: true, wantInMsg: "negative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.params.Validate()
			if !tt.wantInvalid {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidPublishParams) {
				t.Fatalf("Validate() = %v, want ErrInvalidPublishParams", err)
			}
			if !strings.Contains(err.Error(), tt.wantInMsg) {
				t.Fatalf("Validate() = %q, want it to mention %q", err, tt.wantInMsg)
			}
		})
	}
}
