package routeconfiguration

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestOwnedReplyOnlyBindsExactCurrentCommerceEvidence(t *testing.T) {
	m := cred.Metadata{OrganizationID: "org-a", ConnectionID: ai.ScopedCommandID("uc-", "test", "org-a", "conn", "future"), Account: "default", Provider: "openai", Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	require.True(t, m.OwnedTextAccount())
	target := textTestTarget{meta: m, registration: 2, model: "future-model", version: "registered-v1", source: cred.OfficialMiniTemplate, enterpriseOpenAI: true}
	snapshot := "future-model-2026-01-02"
	now := time.Now().Unix()
	digest := strings.Repeat("a", 64)
	evidence := d.CommerceActionConfiguration{SchemaVersion: ai.CommerceDecisionSchemaV2, CredentialReference: m.Reference, ConnectionID: m.ConnectionID, CredentialRevision: m.Revision, RegistrationRevision: 2, Model: target.model, ModelVersion: target.version, PriceMaxInput: 65536, InputMicros: 2, OutputMicros: 4, ReceiptProof: "proof-a", Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: target.model, Snapshot: snapshot, ContextTokens: 131072, InputTokens: 65536, OutputTokens: 32768, PriceDocumentSHA: digest, ModelCardSHA: digest, SourceSHA: digest, ObservedAt: now - 30, ValidUntil: now + 600}}
	q := d.ModelQualification{Ready: true, OrganizationID: m.OrganizationID, Category: d.ModelCategoryText, Channel: m.Channel, Source: "enterprise", Model: target.model, ProfileVersion: target.version, BoundEvidenceVersion: evidence.ReceiptProof, CommerceConfiguration: &evidence, Reference: d.CommerceActionReference(m.OrganizationID, m.ConnectionID, target.model, target.version, m.Reference, snapshot)}
	p, ok := ownedReplyProfile(t.Context(), target, q)
	require.True(t, ok)
	require.Equal(t, snapshot, p.ModelID)
	require.Equal(t, q.Reference.ID, p.ClientName)
	require.NotEmpty(t, p.RoutingPolicyVersion)
	old := evidence
	old.Capacity.ObservedAt, old.Capacity.ValidUntil = now-7*86400, now-6*86400
	q.CommerceConfiguration = &old
	aged, ok := ownedReplyProfile(t.Context(), target, q)
	require.True(t, ok)
	require.Equal(t, p.ClientName, aged.ClientName)
	require.False(t, old.Capacity.CurrentAt(time.Now()))
	t.Run("original protocol receipt after public documents are lost", func(t *testing.T) {
		live := evidence
		live.OriginWithoutCapacity = true
		live.ReceiptProof = ai.ScopedCommandID("ability-", "fixture", m.OrganizationID, m.ConnectionID, "proof")
		warm := q
		warm.CommerceConfiguration, warm.BoundEvidenceVersion = &live, live.ReceiptProof
		sent, ok := ownedReplyProfile(t.Context(), target, warm)
		require.True(t, ok)
		receipt := ai.TextTestEvidence{Ability: ai.CommerceActionTestAbilityV2, CredentialRevision: m.Revision, RegistrationRevision: target.registration, ReplyOK: true,
			Owned: &ai.OwnedTextTestEvidence{Template: target.source, InferenceSHA: m.EndpointDigest, Snapshot: snapshot, MaxInput: live.PriceMaxInput}}
		cold, ok := protocolReplyProfile(target, &receipt, live.ReceiptProof)
		require.True(t, ok)
		require.Equal(t, sent, cold)
		require.Error(t, cold.Validate(), "a lookup identity is never a runnable profile")
		for _, alter := range []func(*ai.TextTestEvidence){
			func(r *ai.TextTestEvidence) { r.Ability = ai.CommerceActionTestAbility },
			func(r *ai.TextTestEvidence) { r.RegistrationRevision++ },
			func(r *ai.TextTestEvidence) { r.CredentialRevision++ },
			func(r *ai.TextTestEvidence) { r.Owned.MaxInput = 0 },
			func(r *ai.TextTestEvidence) { r.Owned.Snapshot = "gpt-5.4-mini" },
			func(r *ai.TextTestEvidence) { r.Owned.CommerceCapacity = live.Capacity },
		} {
			r, o := receipt, *receipt.Owned
			r.Owned = &o
			alter(&r)
			_, ok := protocolReplyProfile(target, &r, live.ReceiptProof)
			require.False(t, ok)
		}
		other, ok := protocolReplyProfile(target, &receipt, ai.ScopedCommandID("ability-", "fixture", m.OrganizationID, m.ConnectionID, "different"))
		require.True(t, ok)
		require.NotEqual(t, sent.RoutingPolicyVersion, other.RoutingPolicyVersion)
	})
	for _, change := range []func(*d.CommerceActionConfiguration){
		func(e *d.CommerceActionConfiguration) { e.RegistrationRevision++ },
		func(e *d.CommerceActionConfiguration) { e.CredentialRevision++ },
		func(e *d.CommerceActionConfiguration) { e.ModelVersion = "different" },
		func(e *d.CommerceActionConfiguration) { e.SchemaVersion = "" },
		func(e *d.CommerceActionConfiguration) { e.Capacity.Snapshot = "different" },
		func(e *d.CommerceActionConfiguration) { e.Capacity.ObservedAt, e.Capacity.ValidUntil = now+60, now+120 },
		func(e *d.CommerceActionConfiguration) { e.PriceMaxInput = 0 },
	} {
		other := evidence
		change(&other)
		q.CommerceConfiguration = &other
		_, ok := ownedReplyProfile(t.Context(), target, q)
		require.False(t, ok)
	}
}
