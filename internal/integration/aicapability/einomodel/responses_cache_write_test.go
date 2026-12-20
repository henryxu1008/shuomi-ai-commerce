package einomodel

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestPlatformResponsesCacheWriteCounters(t *testing.T) {
	const model = "gpt-6.2-sol"
	const receipt = `{"id":"resp_fixture","object":"response","status":"completed","model":"gpt-6.2-sol","service_tier":"default","output":[{"type":"reasoning"},{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"reply\":\"OK\"}"}]}],"usage":{"input_tokens":33,"input_tokens_details":{"cached_tokens":0},"output_tokens":12,"output_tokens_details":{"reasoning_tokens":6},"total_tokens":45}}`
	const zero = `,"cache_write_tokens":0`
	const details = `,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0}`
	wire, ok := NewPlatformOpenAITextTestWire(credential.OfficialOpenAIBaseURL, model, "", 192)
	require.True(t, ok)
	for _, tc := range []struct {
		name, fields string
		known        bool
	}{
		{"absent", "", true},
		{"zero", zero, true},
		{"zero-with-retention", zero + details, true},
		{"null", `,"cache_write_tokens":null`, false},
		{"positive", `,"cache_write_tokens":1`, false},
		{"negative", `,"cache_write_tokens":-1`, false},
		{"string", `,"cache_write_tokens":"0"`, false},
		{"fraction", `,"cache_write_tokens":0.0`, false},
		{"duplicate", zero + zero, false},
		{"unknown-counter", zero + `,"cache_write_cost":0`, false},
		{"orphan", details, false},
		{"null-details", zero + `,"cache_write_tokens_details":null`, false},
		{"duplicate-details", zero + details + details, false},
		{"partial", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":0}`, false},
		{"null-retention", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":null,"ttl_12h_tokens":0}`, false},
		{"signed-retention", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":-0,"ttl_12h_tokens":0}`, false},
		{"mismatch", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":1}`, false},
		{"unpriced", `,"cache_write_tokens":1,"cache_write_tokens_details":{"ttl_30m_tokens":1,"ttl_12h_tokens":0}`, false},
		{"duplicate-retention", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0,"ttl_12h_tokens":0}`, false},
		{"unknown-retention", zero + `,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0,"ttl_24h_tokens":0}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(strings.Replace(receipt, `"cached_tokens":0`, `"cached_tokens":0`+tc.fields, 1))
			out := observePlatformTest(wire.wire, raw, OpenAITextProbeObservation{Sent: true})
			require.Equal(t, tc.known, out.Passed)
			require.Equal(t, tc.known, out.Usage.Known)
			if tc.known {
				require.Equal(t, &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 33, OutputText: 12}, out.Usage.BillableUsage)
			} else {
				require.Equal(t, "probe_usage_unverified", out.Status)
			}
			for _, owned := range []bool{false, true} {
				cfg := GuardConfig{ModelID: model, ResponseModelID: model, Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, MaximumOutputTokens: 192, ownedText: owned}
				usage, _ := observeResponsesTextUsage(raw, cfg)
				require.Equal(t, tc.known, usage.Known)
				if tc.known {
					require.Equal(t, &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 33, OutputText: 12}, usage.BillableUsage)
				}
			}
		})
	}

	// A zero write must not override the price or quantity of cached reads.
	raw := []byte(strings.Replace(receipt, `"cached_tokens":0`, `"cached_tokens":8`+zero+details, 1))
	cfg := GuardConfig{ModelID: model, ResponseModelID: model, Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, MaximumOutputTokens: 192}
	usage, _ := observeResponsesTextUsage(raw, cfg)
	require.False(t, usage.Known)
	cfg.platformCachedPrice = true
	usage, _ = observeResponsesTextUsage(raw, cfg)
	require.Equal(t, &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 33, CachedInputText: 8, OutputText: 12}, usage.BillableUsage)

	// Other Responses policies still observe the original input/output totals.
	cfg.AdapterPolicyVersion = OpenAIResponsesPolicy
	raw = []byte(strings.Replace(receipt, `"cached_tokens":0`, `"cached_tokens":0,"cache_write_tokens":1`, 1))
	usage, _ = observeResponsesTextUsage(raw, cfg)
	require.True(t, usage.Known)
	require.Equal(t, &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 33, OutputText: 12}, usage.BillableUsage)
}
