package einomodel

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestBailianSystemOneChoiceDistinguishesTrustedZeroAndInvalidAnswer(t *testing.T) {
	identity := decisionChoiceIdentity()
	identity.Profile.ModelID = aicapability.BailianSystemOneChoiceModel
	const wire = `{"model":"decision-model","request_id":"systemone-fixture-1","answers":{"intent":{"type":"choice","choice":"PRODUCT_TASK"}},"usage":{"input_tokens":0}}`
	for _, tt := range []struct {
		name, body string
		trusted    bool
		err        error
	}{
		{"explicit zero", wire, true, nil},
		{"missing", strings.Replace(wire, `{"input_tokens":0}`, `{}`, 1), false, ErrUsageUnknown},
		{"null", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":null`, 1), false, ErrUsageUnknown},
		{"negative", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":-1`, 1), false, ErrUsageUnknown},
		{"fraction", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":1.5`, 1), false, ErrUsageUnknown},
		{"overflow", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":9223372036854775808`, 1), false, ErrUsageUnknown},
		{"duplicate counter", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":0,"input_tokens":1`, 1), false, ErrUsageUnknown},
		{"additional usage", strings.Replace(wire, `"input_tokens":0`, `"input_tokens":0,"cached_tokens":1`, 1), false, ErrUsageUnknown},
		{"invalid model", strings.Replace(wire, "decision-model", "decision-model-preview", 1), false, ErrUsageUnknown},
		{"missing provider identity", strings.Replace(wire, "systemone-fixture-1", "", 1), false, ErrUsageUnknown},
		{"invalid choice", strings.Replace(wire, "PRODUCT_TASK", "LIST_ALL_PRODUCTS", 1), true, aicapability.ErrDecisionChoice},
		{"extra choice", strings.Replace(wire, `"answers":{"intent"`, `"answers":{"extra":{},"intent"`, 1), true, aicapability.ErrDecisionChoice},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outcome, err := decodeBailianSystemOneChoice([]byte(tt.body), identity)
			require.ErrorIs(t, err, tt.err)
			require.Equal(t, tt.trusted, outcome.UsageKnown)
			if tt.trusted {
				require.Equal(t, "systemone-fixture-1", outcome.ProviderRequestID)
				require.Equal(t, aicapability.BillableModelUsage{
					MappingVersion: aicapability.BailianSystemOneChoiceUsageV1, Complete: true,
				}, outcome.Usage)
				require.Zero(t, outcome.TotalTokens)
			}
			if tt.err == nil {
				require.Equal(t, "PRODUCT_TASK", outcome.Answer.Value)
			}
		})
	}
}
