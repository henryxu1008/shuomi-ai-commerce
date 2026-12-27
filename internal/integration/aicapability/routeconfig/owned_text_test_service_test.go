package routeconfiguration

import (
	"crypto/sha256"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestOwnedTextTestQuoteIsolation(t *testing.T) {
	p := &TextTests{cfg: TextTestConfig{OwnedText: true, UnifiedText: true, Version: "test", Operator: PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)}}
	m := credential.Metadata{OrganizationID: "acme", ConnectionID: ai.ScopedCommandID("uc-", "owner", "acme", "actor", "connection"), Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global", BaseURL: credential.OfficialOpenAIBaseURL, Revision: 1, KeyPresent: true, Enabled: true}
	target := textTestTarget{meta: m.WithIdentity(), source: credential.OfficialMiniTemplate, model: "gpt-5.4-mini", version: "reg", registration: 1, enterpriseOpenAI: true}
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: target.model, Snapshot: ai.OpenAIFixedMiniDiagnosticModel, Input: 750000, Output: 4500000, Cached: 75000}, EnterpriseMaxInput: 272000, Document: sha256.Sum256([]byte("synthetic")), Until: time.Now().Add(time.Minute)}
	op := PlatformOpenAITextProbeOperator{"acme", "project", "actor", "member"}
	const key = "00112233-4455-4677-8899-aabbccddeeff"
	q, why := p.quoteFor(target, key, rate, op, true)
	require.Empty(t, why)
	require.EqualValues(t, 240, q.worst)
	require.EqualValues(t, 128, q.input)
	require.EqualValues(t, 32, q.output)
	platform, why := p.quote(target, key, rate)
	require.Empty(t, why)
	require.NotEqual(t, q.id, platform.id)
	op.Member = "another"
	changed, why := p.quoteFor(target, key, rate, op, true)
	require.Empty(t, why)
	require.NotEqual(t, q.id, changed.id)
	rate.Price.Input++
	_, why = p.quoteFor(target, key, rate, op, true)
	require.Equal(t, "over-limit", why)
}

func TestCommerceQuoteSharesStrictProtocolAndSeparatesPayers(t *testing.T) {
	op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
	p := &TextTests{ownedCommerceProject: op.Project, cfg: TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, OpenAIEnterpriseText: true, Version: "test", Operator: op, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)}}
	m := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "owner", "ops", "actor", "connection"), Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global", BaseURL: credential.OfficialOpenAIBaseURL, Revision: 1, KeyPresent: true, Enabled: true}
	target := textTestTarget{meta: m.WithIdentity(), source: "registered-text", registeredScope: true, model: "future-text", version: "reg", registration: 1, enterpriseOpenAI: true, ability: ai.CommerceActionTestAbilityV2}
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: target.model, Snapshot: "future-text-snapshot", Input: 2000000, Output: 10000000, Cached: 200000}, EnterpriseMaxInput: 272000, Document: sha256.Sum256([]byte("synthetic")), Until: time.Now().Add(time.Minute)}
	rate.ConfirmedSnapshot = rate.Snapshot
	platform, why := p.quoteFor(target, "key", rate, op, false)
	require.Empty(t, why)
	require.EqualValues(t, 6656, platform.worst)
	other := op
	other.Member = "other"
	_, why = p.quoteFor(target, "key", rate, other, false)
	require.NotEmpty(t, why)
	_, why = p.quoteFor(target, "key", rate, op, true)
	require.NotEmpty(t, why)
	company := target
	company.meta.OrganizationID = "acme"
	company.meta = company.meta.WithIdentity()
	company.source = credential.OfficialMiniTemplate
	other.Organization = "acme"
	companyQuote, why := p.quoteFor(company, "key", rate, other, true)
	require.Empty(t, why)
	require.Equal(t, platform.wire.Digest(), companyQuote.wire.Digest())
	require.NotEqual(t, platform.id, companyQuote.id)
	_, why = p.quoteFor(company, "key", rate, op, false)
	require.NotEmpty(t, why)
	legacy := target
	legacy.ability = ai.CommerceActionTestAbility
	_, why = p.quoteFor(legacy, "key", rate, op, false)
	require.NotEmpty(t, why)
	rate.Output = 30000000
	_, why = p.quoteFor(target, "key", rate, op, false)
	require.Equal(t, "over-limit", why)
	rate.ConfirmedSnapshot = ""
	_, why = p.quoteFor(target, "key", rate, op, false)
	require.Equal(t, "unsupported-protocol", why)
}

func TestOwnedTextTestBeijingRequiresExactWorkspaceAndSeparateEndpoint(t *testing.T) {
	op := PlatformOpenAITextProbeOperator{"acme", "project", "actor", "member"}
	p := &TextTests{cfg: TextTestConfig{OwnedText: true, UnifiedText: true, BailianEnterpriseText: true, Operator: op}}
	base := credential.EnterpriseBailianCatalogBase("llm-fixture")
	m := credential.Metadata{OrganizationID: op.Organization, ConnectionID: ai.ScopedCommandID("uc-", "owner", op.Organization, "actor", "beijing"), Channel: credential.EnterpriseBailianCatalog, Provider: "bailian", Region: credential.BailianResponsesRegion, Account: "default", BaseURL: base, Revision: 1, KeyPresent: true, Enabled: true}
	target := textTestTarget{meta: m.WithIdentity(), source: m.Channel, model: "future-model", registration: 1, version: "model"}
	rate := testrates.Observation{Price: testrates.Price{Provider: m.Provider, Model: target.model, Input: 1000000, Output: 2000000}, EnterpriseMaxInput: 65536}
	q, why := p.quoteFor(target, "request", rate, op, true)
	require.Empty(t, why)
	require.EqualValues(t, 4096, q.input)
	require.EqualValues(t, 42, q.output)
	require.Equal(t, "CNY", q.currency)
	proof := ownedTestEvidence(target, rate)
	require.NotEqual(t, target.meta.EndpointDigest, proof.InferenceSHA)
	require.Equal(t, "https://llm-fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", ownedInferenceBase(target.meta))
	m.BaseURL = "https://llm-fixture.example.invalid/api/v1"
	target.meta = m.WithIdentity()
	_, why = p.quoteFor(target, "request", rate, op, true)
	require.Equal(t, "unsupported-protocol", why)
}
