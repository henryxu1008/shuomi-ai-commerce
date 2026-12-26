package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func openAIPrice(doc []byte, model string) (Price, bool) {
	return new(priceScope).openAIPrice(doc, model)
}

func verifyOpenAI(p Price, detail []byte, model string) (Price, bool) {
	return new(priceScope).verifyOpenAI(p, detail, model)
}

func bailianPrice(doc []byte, model string) (Price, bool) {
	return new(priceScope).bailianPrice(doc, model)
}

func fixtureRate(t *testing.T, provider, model, doc, detail string) Observation {
	t.Helper()
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case openAIURL, bailianURL:
			return publicReply(doc), nil
		default:
			return publicReply(detail), nil
		}
	}))
	obs, why := c.Resolve(t.Context(), provider, model, func(context.Context) bool { return true })
	require.Empty(t, why)
	cached, ok := c.Current(provider, model, time.Now())
	require.True(t, ok)
	require.True(t, cached == obs)
	return obs
}

const threshold = "For models and service tiers with **Long** rates, use **Short** for requests with up to 272,000 input tokens, including cached input. Above 272,000 input tokens, Long rates apply to all input and output tokens in that request."

func TestEnterpriseOpenAIScope(t *testing.T) {
	mini := fixtureRate(t, "openai", "gpt-5.4-mini-2026-03-17", openAIStandardFixture, openAIDetailFixture)
	require.EqualValues(t, 1_000_000_000, mini.EnterpriseMaxInput)
	require.EqualValues(t, 75_000, mini.Cached)
	shortDetail := strings.Replace(openAIDetailFixture, "### Text tokens", "### Text tokens\n\nStandard rates for `gpt-5.4-mini` (short context).", 1)
	require.Zero(t, fixtureRate(t, "openai", mini.Model, openAIStandardFixture, shortDetail).EnterpriseMaxInput)

	standard := strings.Replace(openAIStandardFixture, "# Pricing", "# Pricing\n\n"+threshold+"\n\nSpeed", 1)
	detail := strings.NewReplacer("- Default snapshot: `gpt-5.4-mini-2026-03-17`\n", "", "gpt-5.4-mini", "gpt-future",
		"### Text tokens", "### Text tokens\n\nStandard rates for `gpt-future` (short context).",
		"$0.750", "$2", "$0.075", "$0.1", "| Output | $4.5", "| Cache writes | $2.5 | 1M tokens |\n| Output | $10").Replace(openAIDetailFixture)
	good := fixtureRate(t, "openai", "gpt-future", standard, detail)
	require.EqualValues(t, 272000, good.EnterpriseMaxInput)
	for _, bad := range []string{
		openAIStandardFixture, strings.Replace(standard, "272,000", "270,000", 1), strings.Replace(standard, "including cached input", "excluding cached input", 1),
		strings.Replace(standard, "$4 | $15", "- | $15", 1), strings.Replace(standard, "$4 | $15", "$4 | $15+", 1), strings.Replace(standard, threshold, threshold+"\n\n"+threshold, 1),
		strings.Replace(standard, "$0.2 | $5 | $10", "$0.2? | $5 | $10", 1),
		strings.Replace(standard, "$0.2 | $5 | $10", "$0.2 | - | $10", 1),
	} {
		got := fixtureRate(t, "openai", "gpt-future", bad, detail)
		require.Equal(t, good.Price, got.Price)
		require.Zero(t, got.EnterpriseMaxInput)
	}
}

func TestOpenAIExactSnapshotEvidenceDoesNotChangeOrdinaryRateFallback(t *testing.T) {
	const model = "gpt-5.4-mini"
	missing := strings.Replace(openAIDetailFixture, "- Default snapshot: `gpt-5.4-mini-2026-03-17`\n", "", 1)
	same := strings.Replace(openAIDetailFixture, "- Default snapshot: `gpt-5.4-mini-2026-03-17`", "- Default snapshot: `gpt-5.4-mini`", 1)
	implicit := fixtureRate(t, "openai", model, openAIStandardFixture, missing)
	explicit := fixtureRate(t, "openai", model, openAIStandardFixture, same)
	dated := fixtureRate(t, "openai", model, openAIStandardFixture, openAIDetailFixture)
	require.Equal(t, implicit.Price, explicit.Price)
	require.Empty(t, implicit.ConfirmedSnapshot)
	require.Equal(t, model, explicit.ConfirmedSnapshot)
	require.Equal(t, model+"-2026-03-17", dated.ConfirmedSnapshot)
	require.Equal(t, implicit.EnterpriseMaxInput, explicit.EnterpriseMaxInput)
}

func TestNoEnterprisePriceOnDetailFailure(t *testing.T) {
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == openAIURL {
			return publicReply(openAIStandardFixture), nil
		}
		return publicReply(strings.Replace(openAIDetailFixture, "$0.075", "$0.080", 1)), nil
	}))
	obs, why := c.Resolve(t.Context(), "openai", "gpt-5.4-mini", func(context.Context) bool { return true })
	require.Equal(t, "price-missing", why)
	require.Zero(t, obs.EnterpriseMaxInput)
}

func TestEnterpriseBailianScope(t *testing.T) {
	for _, tc := range []struct {
		doc    string
		upper  int64
		shared bool
	}{
		{bjTable, 32000, true},
		{strings.ReplaceAll(bjTable, "32K", "4096"), 4096, true},
		{strings.ReplaceAll(bjTable, "32K", "256K"), 256000, true},
		{strings.Replace(bjTable, "非思考和思考模式", "仅非思考模式", 1), 32000, false},
		{strings.Replace(bjTable, "非思考和思考模式", "思考与非思考（默认开启思考）", 1), 32000, true},
	} {
		obs := fixtureRate(t, "bailian", "future-qwen", tc.doc, "")
		require.Equal(t, tc.upper, obs.EnterpriseMaxInput)
		require.Equal(t, tc.shared, obs.EnterpriseSharedMode)
		require.EqualValues(t, 150000, obs.Input)
		require.EqualValues(t, 1500000, obs.Output)
	}
}
