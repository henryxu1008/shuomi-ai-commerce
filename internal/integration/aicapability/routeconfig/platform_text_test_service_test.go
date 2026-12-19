package routeconfiguration

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestTextTestPricingIsByProtocolAndAccount(t *testing.T) {
	at := time.Now().UTC()
	existing := TextTestAccount{"uc-11111111-2222-8333-8444-555555555555", "openai", 2}
	cfg := TextTestConfig{Operator: PlatformOpenAITextProbeOperator{"org", "project", "actor", "member"}, Version: "new-prices", From: at.Add(-time.Hour), Until: at.Add(time.Hour), Accounts: []TextTestAccount{existing},
		Source: testrates.SourceVersion}
	prices := []testrates.Price{{Provider: "openai", Model: "never-seen-test-v2", Input: 8_000_000, Output: 40_000_000}, {Provider: "openai", Model: miniModel, Input: 750_000, Output: 4_500_000}, {Provider: "openai", Model: "unaffordable", Input: 100_000_000, Output: 900_000_000}}
	require.True(t, cfg.Valid())
	p := TextTests{cfg: cfg}
	target := textTestTarget{model: prices[0].Model, version: "r1", registration: 1, meta: credential.Metadata{Provider: "openai", Region: "global", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL, ConnectionID: existing.ConnectionID, Revision: existing.CredentialRevision}}
	quote := func(k string, now time.Time) (textTestQuote, string) {
		if why := p.eligible(target, now); why != "" {
			return textTestQuote{}, why
		}
		for _, row := range prices {
			if row.Model == target.model {
				return p.quote(target, k, testrates.Observation{Price: row, Until: at.Add(time.Minute)})
			}
		}
		return textTestQuote{}, "price-missing"
	}
	q, cause := quote("first", at)
	require.Empty(t, cause)
	require.EqualValues(t, 8704, q.worst)
	require.EqualValues(t, 192, q.output)
	second, _ := quote("second", at)
	require.NotEqual(t, q.id, second.id)
	_, cause = quote("first", cfg.Until)
	require.Equal(t, "not-configured", cause)
	target.meta.Revision++
	_, cause = quote("first", at)
	require.Equal(t, "not-configured", cause)
	target.meta.Revision--
	target.model = "unaffordable"
	_, cause = quote("first", at)
	require.Equal(t, "over-limit", cause)
	target.model = "unknown"
	_, cause = quote("first", at)
	require.Equal(t, "price-missing", cause)
	target.model = ai.OpenAIFixedMiniDiagnosticModel
	mini, cause := quote("first", at)
	require.Empty(t, cause)
	require.EqualValues(t, 240, mini.worst)
	require.EqualValues(t, 32, mini.output)
	target.model = "gpt-5.4-mini"
	prices = append(prices, testrates.Price{Provider: "openai", Model: target.model, Snapshot: miniModel, Input: 750_000, Output: 4_500_000})
	alias, cause := quote("alias", at)
	require.Empty(t, cause)
	require.Equal(t, mini.worst, alias.worst)
	require.Equal(t, mini.output, alias.output)
	target.meta.BaseURL = "https://example.invalid/v1"
	_, cause = quote("first", at)
	require.Equal(t, "unsupported-protocol", cause)
	cfg.OpenAIDocsIP = "127.0.0.1"
	require.False(t, cfg.Valid())
	cfg.OpenAIDocsIP = "198.18.2.42"
	require.True(t, cfg.Valid())
	cfg.Source = "unknown"
	require.False(t, cfg.Valid())
}
