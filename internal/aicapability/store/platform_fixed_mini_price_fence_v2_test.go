package store

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

func TestFixedMiniPriceFenceV2SelectionCannotFallBack(t *testing.T) {
	seal := aicapability.FixedMiniPriceFenceV2Seal{
		NamespaceOID: 101, ViewOID: 102, FunctionOID: 103, CurrentOID: 104, RevisionsOID: 105,
		SchemaOwnerOID: 106, FunctionOwnerOID: 107, PriceOwnerOID: 108, RuntimeOID: 109,
	}
	invalid := seal
	invalid.FunctionOID = 0
	const (
		mini      = aicapability.OpenAIFixedMiniDiagnosticPurpose
		v2        = aicapability.OpenAIFixedMiniPriceFenceV2
		responses = aicapability.OpenAIFixedMiniResponsesVersion
		legacy    = aicapability.OpenAIFixedMiniDiagnosticVersion
	)
	for _, tc := range []struct {
		name, purpose, receiptMode, wire string
		pin                              *aicapability.FixedMiniPriceFenceV2Seal
		limit                            int64
		want                             bool
	}{
		{"explicit Responses v2 only", mini, v2, responses, &seal, 240, true},
		{"receipt v2 cannot take legacy", mini, v2, responses, nil, 240, false},
		{"receipt v2 needs valid function OID", mini, v2, responses, &invalid, 240, false},
		{"legacy receipt cannot take v2", mini, "", legacy, &seal, 240, false},
		{"legacy wire cannot request v2", mini, v2, legacy, &seal, 240, false},
		{"unrecognized receipt fence", mini, "unreviewed", responses, &seal, 240, false},
		{"v2 does not expand ceiling", mini, v2, responses, &seal, 241, false},
		{"v2 cannot activate ordinary Chat", aicapability.OpenAIPlainChatVerificationPurpose, v2, responses, &seal, 240, false},
		{"ordinary Chat remains v1", aicapability.OpenAIPlainChatVerificationPurpose, "", aicapability.OpenAIPlainChatVerificationVersion, nil, 240, true},
		{"legacy fixed Mini remains v1", mini, "", legacy, nil, 768, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := &aicapability.OpenAITextProbeEvidence{Purpose: tc.purpose}
			if tc.purpose == mini || tc.receiptMode != "" {
				evidence.Mini = &aicapability.OpenAIFixedMiniReceipt{PriceFenceVersion: tc.receiptMode}
			}
			fact := aicapability.InvocationRecord{PromptVersion: tc.wire, PlatformVerification: &aicapability.PlatformVerificationEvidence{OpenAI: evidence}}
			policy := aicapability.OpenAITextProbeBudgetPolicy{FixedMiniPriceFenceV2: tc.pin, LimitUSD: tc.limit}
			if got := fixedMiniPriceFencePolicy(fact, policy); got != tc.want {
				t.Fatalf("fence selection=%v, want %v", got, tc.want)
			}
		})
	}
}
