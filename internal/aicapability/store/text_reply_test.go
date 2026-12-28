package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func replyFixture(op ai.Operation, owned bool) (cred.Metadata, ai.ModelProfile, ai.InvocationRecord) {
	owner := cred.PlatformOwner
	if owned {
		owner = "enterprise"
	}
	conn := ai.ScopedCommandID("uc-", "fixture", owner, "operator", "one")
	m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Account: "default", Provider: "openai", Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	const model = "future-model"
	p := ai.ModelProfile{ConnectionID: conn, CredentialVersion: m.Reference, EndpointIdentityDigest: m.EndpointDigest, ProviderID: m.Provider, ModelID: model, ClientName: ai.PlatformTextBindingID(conn, model), PromptVersion: "chat-task-v1", OutputSchemaVersion: "chat-schema-v1", RoutingPolicyVersion: strings.Repeat("b", 64), UsageMappingVersion: "openai-text-v1", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy}
	key := ""
	if owned {
		p.BillingMode = ai.ModelUsageOnly
		p.OwnedTextEvidence = "proof"
		p.ClientName = d.OwnedTextReference(owner, conn, model, "registered", p.OwnedTextEvidence).ID
		if op == ai.OperationCommerceGoalDecision {
			p.PromptVersion, p.OutputSchemaVersion = ai.CommerceDecisionPromptV2, ai.CommerceDecisionSchemaV2
			p.ModelID = model + "-2026-12-01"
			p.ClientName = d.CommerceActionReference(owner, conn, model, "registered", m.Reference, p.ModelID).ID
		}
		key = p.ClientName
	} else {
		p.BillingMode = ai.ModelPlatformPoints
		p.Currency, p.CostPricingVersion = "USD", "tariff"
		p.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: "tariff", FXVersion: "fx-1", Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Model: model, Channel: m.Channel, UsageVersion: p.UsageMappingVersion, Rates: ai.OfficialModelRates{InputText: 1000000, CachedInputText: 100000, OutputText: 2000000}}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	f := ai.InvocationRecord{InvocationID: "reply", TenantID: "enterprise", UserID: "actor", MemberID: "member", InputHash: strings.Repeat("a", 64), OutputHash: strings.Repeat("b", 64),
		StartedAt: now.Add(-time.Minute), FinishedAt: now.Add(-time.Second), Operation: op, Capability: ai.CapabilityAIWorkbenchChatPlanning, ProviderID: m.Provider, ModelID: p.ModelID, CredentialReference: m.Reference,
		RoutingKey: key, ConfigurationVersion: p.RoutingPolicyVersion, PromptVersion: p.PromptVersion, PromptKey: p.OutputSchemaVersion, PolicyVersion: p.CostPricingVersion, BillingMode: p.BillingMode,
		OfficialTariff: p.OfficialTariff, Currency: p.Currency, Attempt: 1, MaximumPromptTokens: 128, MaximumCompletionTokens: 64, PromptTokens: 14, CompletionTokens: 3, TotalTokens: 17, UsageKnown: true, Outcome: ai.InvocationSucceeded,
		BillableUsage: &ai.BillableModelUsage{MappingVersion: p.UsageMappingVersion, Complete: true, InputText: 14, OutputText: 3}}
	if owned {
		f.PolicyVersion = p.UsageMappingVersion
	} else {
		f.EstimatedCostKnown = true
		f.EstimatedCostMicros = 20
	}
	if op == ai.OperationAIWorkbenchChatPlan {
		f.PromptVersion, f.PromptKey = p.SharedPlainReplyPrompt(), ai.PlainReplyOutput
	} else {
		f.AgentRunID = "run"
	}
	if op == ai.OperationProductContentDecision {
		f.Capability = ai.CapabilityProductEnrichText
	}
	return m, p, f
}

func replyRow(t *testing.T, f ai.InvocationRecord) invocationRow {
	t.Helper()
	row := invocationRowFromRecord(f)
	if f.Operation == ai.OperationCommerceGoalDecision {
		b, err := json.Marshal(commerceTaskPricing{Version: commerceTaskPriceVersion, Tariff: f.OfficialTariff, Budget: ai.InvocationTaskBudget{Qualification: strings.Repeat("a", 64)}})
		require.NoError(t, err)
		row.OfficialTariffJSON = string(b)
	}
	return row
}

func TestLatestTextReplyUsesExactBusinessRouteAndSettledUsage(t *testing.T) {
	for _, tc := range []struct {
		op    ai.Operation
		owned bool
	}{{ai.OperationAIWorkbenchChatPlan, true}, {ai.OperationAIWorkbenchChatPlan, false}, {ai.OperationProductContentDecision, false}, {ai.OperationCommerceGoalDecision, true}} {
		t.Run(string(tc.op), func(t *testing.T) {
			db := textTestLedger(t)
			r := NewGormInvocationRecorder(db)
			m, p, f := replyFixture(tc.op, tc.owned)
			row := replyRow(t, f)
			require.NoError(t, db.Create(&row).Error)
			read := func(m cred.Metadata, p ai.ModelProfile, version string, want bool) {
				t.Helper()
				got, ok, err := r.LatestTextReply(t.Context(), m, "enterprise", "future-model", version, p, tc.op, syntheticReply(tc.op))
				require.NoError(t, err)
				require.Equal(t, want, ok)
				if ok {
					require.Equal(t, f.InvocationID, got.InvocationID)
				} else {
					require.Empty(t, got)
				}
			}
			read(m, p, "registered", true)
			other := p
			other.RoutingPolicyVersion = "other"
			read(m, other, "registered", false)
			if tc.op == ai.OperationCommerceGoalDecision {
				read(m, p, "another-registration", false)
			}
			other = p
			rotated := m
			rotated.Revision++
			rotated = rotated.WithIdentity()
			other.CredentialVersion = rotated.Reference
			if tc.op == ai.OperationCommerceGoalDecision {
				other.ClientName = d.CommerceActionReference("enterprise", m.ConnectionID, "future-model", "registered", rotated.Reference, p.ModelID).ID
			}
			read(rotated, other, "registered", false)

			require.NoError(t, db.Exec("UPDATE ai_invocations SET settlement_due_at=?", time.Now()).Error)
			read(m, p, "registered", false)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET settlement_due_at=NULL").Error)
			// The owner must examine the latest attempt before filtering by
			// terminal status. An earlier success cannot outvote an unknown.
			later := f
			later.InvocationID = "pending"
			later.StartedAt = time.Now().UTC()
			later.Outcome = ai.InvocationDispatched
			later.UsageKnown, later.BillableUsage, later.FinishedAt, later.OutputHash = false, nil, time.Time{}, ""
			later.PromptTokens, later.CompletionTokens, later.TotalTokens = 0, 0, 0
			later.EstimatedCostKnown, later.EstimatedCostMicros = false, 0
			next := replyRow(t, later)
			require.NoError(t, db.Create(&next).Error)
			read(m, p, "registered", false)
		})
	}
}
func TestLatestTextReplyRejectsCacheEmptyOutputAndWrongProtocol(t *testing.T) {
	for name, change := range map[string]func(*ai.InvocationRecord){
		"cached": func(f *ai.InvocationRecord) { f.CacheStatus = ai.CacheStatusHit },
		"empty": func(f *ai.InvocationRecord) {
			f.CompletionTokens = 0
			f.TotalTokens = f.PromptTokens
			f.BillableUsage.OutputText = 0
		},
		"other-prompt": func(f *ai.InvocationRecord) { f.PromptVersion = "other" },
		"other-org":    func(f *ai.InvocationRecord) { f.TenantID = "other" },
		"failed":       func(f *ai.InvocationRecord) { f.Outcome = ai.InvocationUsageObservedFailed },
		"no-output":    func(f *ai.InvocationRecord) { f.OutputHash = "" },
		"other-route":  func(f *ai.InvocationRecord) { f.RoutingKey = "unexpected" },
	} {
		t.Run(name, func(t *testing.T) {
			db := textTestLedger(t)
			m, p, f := replyFixture(ai.OperationAIWorkbenchChatPlan, false)
			change(&f)
			row := replyRow(t, f)
			require.NoError(t, db.Create(&row).Error)
			_, ok, err := NewGormInvocationRecorder(db).LatestTextReply(t.Context(), m, "enterprise", "future-model", "registered", p, f.Operation, syntheticReply(f.Operation))
			require.NoError(t, err)
			require.False(t, ok)
		})
	}
}
func TestLatestTextReplyDoesNotReviveAfterNewerManualFailure(t *testing.T) {
	for _, owned := range []bool{false, true} {
		db := textTestLedger(t)
		m, p, f := replyFixture(ai.OperationAIWorkbenchChatPlan, owned)
		row := replyRow(t, f)
		require.NoError(t, db.Create(&row).Error)
		r := NewGormInvocationRecorder(db)
		manual := textTestFixture()
		if owned {
			manual = ownedTestFixture()
			manual.TenantID = f.TenantID
		}
		manual.CredentialReference, manual.ModelID, manual.ConfigurationVersion = m.Reference, f.ModelID, "registered"
		manual.PlatformVerification.ConnectionID = m.ConnectionID
		manual.PlatformVerification.TextTest.Ability = "vision"
		insertProbe(t, db, manual)
		check := func(want bool) {
			t.Helper()
			_, ok, err := r.LatestTextReply(t.Context(), m, f.TenantID, f.ModelID, "registered", p, f.Operation, syntheticReply(f.Operation))
			require.NoError(t, err)
			require.Equal(t, want, ok)
		}
		check(true)
		manual.InvocationID = "new-unconfirmed-text"
		manual.PlatformVerification.TextTest.Ability = ""
		insertProbe(t, db, manual)
		check(false)
		require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome='failed' WHERE invocation_id=?", manual.InvocationID).Error)
		check(false)
	}
}

func TestLatestTextReplyHonorsNativePromptAndNewerBusinessFailure(t *testing.T) {
	db := textTestLedger(t)
	m, p, f := replyFixture(ai.OperationAIWorkbenchChatPlan, false)
	f.PromptKey, f.PromptVersion = p.OutputSchemaVersion, p.PromptVersion
	// Supplier input caching still has genuine output tokens.
	f.BillableUsage.CachedInputText = 2
	row := replyRow(t, f)
	require.NoError(t, db.Create(&row).Error)
	r := NewGormInvocationRecorder(db)
	check := func(want bool) {
		t.Helper()
		_, ok, e := r.LatestTextReply(t.Context(), m, f.TenantID, f.ModelID, "registered", p, f.Operation, syntheticReply(f.Operation))
		require.NoError(t, e)
		require.Equal(t, want, ok)
	}
	check(true)
	p.CostPricingVersion = "changed"
	check(false)
	p.CostPricingVersion = f.PolicyVersion
	_, _, failed := replyFixture(ai.OperationProductContentDecision, false)
	failed.StartedAt = f.StartedAt.Add(time.Second)
	failed.Outcome = ai.InvocationUsageObservedFailed
	failed.InvocationID = "other"
	failed.TenantID = "other-tenant"
	row = replyRow(t, failed)
	require.NoError(t, db.Create(&row).Error)
	check(true)
	failed.TenantID = f.TenantID
	failed.InvocationID = "same"
	row = replyRow(t, failed)
	require.NoError(t, db.Create(&row).Error)
	check(false)
}

func TestLatestTextReplyRejectsMalformedUsageAndIncompleteCommerceGrant(t *testing.T) {
	for _, mutate := range []func(*invocationRow){
		func(r *invocationRow) { r.BillableUsageJSON = "null" },
		func(r *invocationRow) { r.OfficialTariffJSON = "null" },
		func(r *invocationRow) { r.TotalTokens++ },
	} {
		db := textTestLedger(t)
		m, p, f := replyFixture(ai.OperationCommerceGoalDecision, true)
		row := replyRow(t, f)
		mutate(&row)
		require.NoError(t, db.Create(&row).Error)
		got, ok, err := NewGormInvocationRecorder(db).LatestTextReply(t.Context(), m, f.TenantID, "future-model", "registered", p, f.Operation, syntheticReply(f.Operation))
		require.Error(t, err)
		require.False(t, ok)
		require.Empty(t, got)
	}
}

func TestNewerToolDecisionDoesNotInvalidateConfirmedReply(t *testing.T) {
	db := textTestLedger(t)
	r := NewGormInvocationRecorder(db)
	m, p, f := replyFixture(ai.OperationCommerceGoalDecision, true)
	reply := replyRow(t, f)
	require.NoError(t, db.Create(&reply).Error)
	// The same route can also return a valid tool preparation. That is
	// neither an answer nor a failure of the preceding answer.
	f.StartedAt = f.StartedAt.Add(time.Millisecond)
	f.FinishedAt = f.FinishedAt.Add(time.Millisecond)
	for i := 0; i < 18; i++ {
		f.InvocationID = fmt.Sprintf("tool-%02d", i)
		tool := replyRow(t, f)
		require.NoError(t, db.Create(&tool).Error)
	}
	var ids []string
	check := func(_ context.Context, call ai.InvocationRecord) (bool, error) {
		ids = append(ids, call.InvocationID)
		return call.InvocationID == "reply", nil
	}
	got, ok, e := r.LatestTextReply(t.Context(), m, f.TenantID, "future-model", "registered", p, f.Operation, check)
	require.NoError(t, e)
	require.True(t, ok)
	require.Equal(t, "reply", got.InvocationID)
	require.Len(t, ids, 19)
	require.Equal(t, "tool-17", ids[0])
	require.Equal(t, "reply", ids[18])
	require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome='failed' WHERE invocation_id='tool-02'").Error)
	_, ok, e = r.LatestTextReply(t.Context(), m, f.TenantID, "future-model", "registered", p, f.Operation, check)
	require.NoError(t, e)
	require.False(t, ok)
}

func syntheticReply(op ai.Operation) func(context.Context, ai.InvocationRecord) (bool, error) {
	if op != ai.OperationCommerceGoalDecision {
		return nil
	}
	return func(context.Context, ai.InvocationRecord) (bool, error) { return true, nil }
}

func TestOwnedBoundedCommerceReplyNeedsExactRegistrationAndDelivery(t *testing.T) {
	for _, channel := range []string{"anthropic-official-messages-v1", cred.EnterpriseBailianCatalog} {
		t.Run(channel, func(t *testing.T) {
			db := textTestLedger(t)
			rec := NewGormInvocationRecorder(db)
			m, p, f := replyFixture(ai.OperationCommerceGoalDecision, true)
			desc, _ := providerpreset.PlatformTextProfile(channel)
			m.Provider, m.Channel, m.Region, m.BaseURL = desc.BillingService, channel, desc.Region, desc.BaseURL()
			if channel == cred.EnterpriseBailianCatalog {
				m.Provider, m.Region, m.BaseURL = "bailian", cred.BailianResponsesRegion, cred.EnterpriseBailianCatalogBase("llm-test")
			}
			m = m.WithIdentity()
			require.True(t, m.OwnedTextAccount())
			p.ProviderID, p.EndpointIdentityDigest, p.CredentialVersion, p.ModelID = m.Provider, m.EndpointDigest, m.Reference, "future-model"
			p.ClientName = d.CommerceActionReference(m.OrganizationID, m.ConnectionID, p.ModelID, "registered", m.Reference, p.ModelID).ID
			p.UsageMappingVersion = ai.ReferenceTextTotalsV1
			f.ProviderID, f.ModelID, f.CredentialReference, f.RoutingKey = p.ProviderID, p.ModelID, p.CredentialVersion, p.ClientName
			f.PolicyVersion, f.BillableUsage.MappingVersion = p.UsageMappingVersion, p.UsageMappingVersion
			row := replyRow(t, f)
			require.NoError(t, db.Create(&row).Error)
			read := func(version string, delivered, want bool) {
				t.Helper()
				_, ok, err := rec.LatestTextReply(t.Context(), m, m.OrganizationID, p.ModelID, version, p, f.Operation, func(_ context.Context, actual ai.InvocationRecord) (bool, error) {
					return actual.InvocationID == f.InvocationID && delivered, nil
				})
				require.NoError(t, err)
				require.Equal(t, want, ok)
			}
			read("registered", true, true)
			read("registered", false, false)
			read("replaced", true, false)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome='failed'").Error)
			read("registered", true, false)
		})
	}
}

func TestOwnedReplyRecheckOnlyIgnoresItsOwnActiveClaim(t *testing.T) {
	for _, op := range []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision} {
		t.Run(string(op), func(t *testing.T) {
			db := textTestLedger(t)
			r := NewGormInvocationRecorder(db)
			m, p, f := replyFixture(ai.OperationCommerceGoalDecision, true)
			row := replyRow(t, f)
			require.NoError(t, db.Create(&row).Error)
			_, _, pending := replyFixture(op, true)
			pending.InvocationID = "own"
			pending.StartedAt = f.StartedAt.Add(time.Second)
			pending.Outcome = ai.InvocationDispatched
			pending.UsageKnown, pending.BillableUsage, pending.FinishedAt, pending.OutputHash = false, nil, time.Time{}, ""
			pending.PromptTokens, pending.CompletionTokens, pending.TotalTokens = 0, 0, 0
			item := replyRow(t, pending)
			require.NoError(t, db.Create(&item).Error)
			check := func(ctx context.Context, want bool) {
				t.Helper()
				_, ok, err := r.LatestTextReply(ctx, m, f.TenantID, "future-model", "registered", p, f.Operation, syntheticReply(f.Operation))
				require.NoError(t, err)
				require.Equal(t, want, ok)
			}
			check(t.Context(), false)
			active := ai.WithOwnedTextClaim(t.Context(), pending)
			check(active, true)
			wrong := pending
			wrong.InputHash = strings.Repeat("e", 64)
			check(ai.WithOwnedTextClaim(t.Context(), wrong), false)
			wrong = pending
			wrong.UserID = "different"
			check(ai.WithOwnedTextClaim(t.Context(), wrong), false)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome=? WHERE invocation_id='own'", ai.InvocationFailed).Error)
			check(active, false)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome=? WHERE invocation_id='own'", ai.InvocationDispatched).Error)
			pending.InvocationID = "other"
			other := replyRow(t, pending)
			require.NoError(t, db.Create(&other).Error)
			check(active, false)
		})
	}
}
