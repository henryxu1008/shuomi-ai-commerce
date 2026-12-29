package routeconfiguration

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestVisionQuoteNativeCountUsesRemainingBudget(t *testing.T) {
	op := PlatformOpenAITextProbeOperator{"org", "project", "user", "member"}
	p := TextTests{cfg: TextTestConfig{OpenAIEnterpriseText: true, UnifiedText: true, OwnedText: true, Operator: op}}
	target := textTestTarget{model: "future-model", ability: "vision", enterpriseOpenAI: true, version: "v1", source: "registered-text", meta: credential.Metadata{Provider: "openai", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL, Region: "global", OrganizationID: credential.PlatformOwner, Revision: 1, KeyPresent: true, Enabled: true, ConnectionID: ai.ScopedCommandID("uc-", "owner", "org", "actor", "connection")}}
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: target.model, Input: 10_000_000, Output: 50_000_000}, EnterpriseMaxInput: 200000}
	for _, owned := range []bool{false, true} {
		if owned {
			target.meta.OrganizationID, target.source = op.Organization, credential.OfficialMiniTemplate
		}
		target.meta = target.meta.WithIdentity()
		q, why := p.quoteFor(target, "key", rate, op, owned)
		require.Empty(t, why)
		require.EqualValues(t, 840, q.input)
		require.EqualValues(t, 32, q.output)
		require.EqualValues(t, 10000, q.worst)
		if !owned {
			for _, reason := range []string{"input-count-exceeded", "input-count-unknown"} {
				calls := 0
				p.secrets = scopedDirectoryStore{credential.PlatformOwner: &scopedDirectoryAccount{meta: target.meta, key: "synthetic-only"}}
				p.transport = unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, "/v1/responses/input_tokens", r.URL.Path)
					if reason == "input-count-unknown" {
						return nil, io.ErrUnexpectedEOF
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"object":"response.input_tokens","input_tokens":841}`))}, nil
				})
				f := ai.InvocationRecord{InvocationID: ai.TextTestInvocationID("fixture"), PlatformVerification: &ai.PlatformVerificationEvidence{TextTest: &ai.TextTestEvidence{Expires: time.Now().Add(time.Minute)}}}
				require.True(t, p.send(t.Context(), target, q, &f, func(context.Context) bool { return true }))
				require.Equal(t, reason, f.ErrorCode)
				require.Equal(t, ai.InvocationFailed, f.Outcome)
				require.False(t, f.PlatformVerification.Sent)
				require.Zero(t, f.PlatformVerification.TextTest.InputCount)
				require.Equal(t, 1, calls)
			}
		}
		changed := rate
		changed.Output = 312_500_000
		_, why = p.quoteFor(target, "key", changed, op, owned)
		require.Equal(t, "over-limit", why)
	}
}
