package routeconfiguration

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestCommerceDecisionEvidenceIsExactAndUnambiguous(t *testing.T) {
	conn := ai.ScopedCommandID("uc-", "account", "org", "actor", "synthetic")
	e := CommerceDecisionEvidence{OrganizationID: "org", CredentialOwner: credential.PlatformOwner, Reference: (d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: "synthetic-first"}, Version: "m1"}).Reference(conn), ConnectionID: conn, CredentialReference: "channel-credential-v1:" + strings.Repeat("b", 64), Model: "synthetic-first", Protocol: "openai-responses", SchemaVersion: ai.CommerceDecisionSchema, SchemaSHA256: CommerceDecisionSchemaDigest(), UsageMappingVersion: "openai-text-v1", ProofSHA256: strings.Repeat("c", 64), Capacity: ai.TextCapacityEvidence{Version: "cap1", PriceVersion: "price1", EndpointDigest: strings.Repeat("d", 64), ValidUntil: time.Now().Add(time.Hour).Unix(), ContextTokens: 64000, InputTokens: 32000, OutputTokens: 1024, WireBytes: 16384, ContextFraming: 8, BillingFraming: 8, OutputIncludesReasoning: true}}
	require.NoError(t, ValidateCommerceDecisionEvidence([]CommerceDecisionEvidence{e}))
	require.Error(t, ValidateCommerceDecisionEvidence([]CommerceDecisionEvidence{e, e}))
	for _, mutate := range []func(*CommerceDecisionEvidence){func(c *CommerceDecisionEvidence) { c.SchemaVersion = "text" }, func(c *CommerceDecisionEvidence) { c.Protocol = "openai-compatible" }, func(c *CommerceDecisionEvidence) { c.CredentialOwner = "another-org" }, func(c *CommerceDecisionEvidence) { c.ProofSHA256 = "" }, func(c *CommerceDecisionEvidence) { c.Model = "another-model" }, func(c *CommerceDecisionEvidence) { c.Capacity.PriceVersion = string(ai.ModelUsageOnly) }} {
		other := e
		mutate(&other)
		require.Error(t, ValidateCommerceDecisionEvidence([]CommerceDecisionEvidence{other}))
	}
}

func TestCommerceDecisionSelectsOnlyQualifiedCurrentModel(t *testing.T) {
	ctx := t.Context()
	const org = "org"
	const op = ai.OperationCommerceGoalDecision
	second := d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: "another-future-model", PriceID: "second", Organizations: []string{org}}, Version: "second-v1", PublicationVersion: "pub-second"}
	c, store := setupTitleCatalog(t, second)
	s := &d.SharedModelService{Catalog: c, Repository: store}
	conn := store.accounts[credential.PlatformOwner].reg.ConnectionID
	channel := store.heads[d.PlatformRegisteredTextScope(conn)].Payload.PlatformChannel
	a, b := channel.TextModels[0].Reference(conn), second.Reference(conn)
	require.NotContains(t, s.EnabledPurposes(org), string(op), "ordinary Chat is not a decision grant")
	// A stored default may only be inherited for the one qualified purpose.
	scope := d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}
	save := *store.heads[scope].Payload.SharedModels
	save.Text = a
	store.put(scope, d.Payload{SharedModels: &save})
	_, _, err := s.CommerceDecisionRoute(ctx, org)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	for _, m := range channel.TextModels {
		ref := m.Reference(conn)
		base, e := c.QualifyExplicitText(ctx, org, ref)
		require.NoError(t, e)
		require.True(t, base.Ready, base.Reason)
		p := base.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
		c.CommerceDecisionEvidence = append(c.CommerceDecisionEvidence, CommerceDecisionEvidence{
			OrganizationID: org, CredentialOwner: credential.PlatformOwner, Reference: ref, ConnectionID: conn, CredentialReference: p.CredentialVersion, Model: m.Model,
			Protocol: "openai-responses", SchemaVersion: ai.CommerceDecisionSchema, SchemaSHA256: CommerceDecisionSchemaDigest(), UsageMappingVersion: p.UsageMappingVersion, ProofSHA256: strings.Repeat("a", 64),
			Capacity: ai.TextCapacityEvidence{Version: "qualified-bounds-v1", PriceVersion: base.Price.PriceVersion, EndpointDigest: p.EndpointIdentityDigest, ValidUntil: c.now().Add(time.Hour).Unix(), ContextTokens: 64000, InputTokens: 16000, OutputTokens: 256, WireBytes: 8192, ContextFraming: 8, BillingFraming: 8, OutputIncludesReasoning: true},
		})
	}
	require.NoError(t, ValidateCommerceDecisionEvidence(c.CommerceDecisionEvidence))
	require.Contains(t, s.EnabledPurposes(org), string(op))
	require.NotContains(t, s.EnabledPurposes("other"), string(op))
	read := func(expected d.ModelBindingReference) string {
		q, digest, err := s.CommerceDecisionRoute(ctx, org)
		require.NoError(t, err)
		require.True(t, q.Ready)
		require.Equal(t, expected, q.Reference)
		require.Equal(t, q.Reference.ID, q.TextProfiles[string(op)].ClientName)
		pol, err := (SharedTextReader{Service: s}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: op})
		require.NoError(t, err)
		require.Equal(t, digest, pol.Profile.RoutingPolicyVersion)
		require.True(t, pol.Profile.CommerceDecisionShape())
		require.Equal(t, int64(256), pol.Profile.MaximumCompletionTokens)
		require.Equal(t, org, pol.PlatformTextOrganization)
		require.Equal(t, credential.PlatformOwner, pol.CredentialOwner)
		require.Equal(t, q.Price, pol.Profile.OfficialTariff)
		return digest
	}
	// The named ordinary Chat consumer may use its own text qualification;
	// selecting the separate business profile cannot replace that binding.
	_, _, err = s.ReadCategory(ctx, org, d.ModelCategoryText)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	ordinary, _, err := s.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, "")
	require.NoError(t, err)
	require.Equal(t, a, ordinary.Reference)
	original := read(a)
	// Existing operator-qualified action routes are independent of a
	// separately chosen ordinary Chat. Neither can displace the other.
	save.ModelPurposes = map[string]d.PurposeSelection{string(ai.OperationAIWorkbenchChatPlan): {Reference: b, Model: second.Model}}
	store.put(scope, d.Payload{SharedModels: &save})
	require.Equal(t, original, read(a))
	separate, _, err := s.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, "")
	require.NoError(t, err)
	require.Equal(t, b, separate.Reference)
	save.ModelPurposes = nil
	store.put(scope, d.Payload{SharedModels: &save})
	view, err := s.ModelPurposes(ctx, org, string(op))
	require.NoError(t, err)
	phantom := d.ModelBindingReference{ID: "openai-mini", Version: "approved-default-v1"}
	require.False(t, slices.ContainsFunc(view.Options, func(o d.ModelOption) bool { return o.Reference == phantom }))
	i := slices.IndexFunc(view.Options, func(o d.ModelOption) bool { return o.Reference == b })
	require.NotEqual(t, -1, i)
	opts := view.Options[i]
	require.True(t, opts.Ready)
	require.NotEmpty(t, opts.Quote)
	unsupported := slices.IndexFunc(view.Options, func(o d.ModelOption) bool { return o.Reference == store.owned.Reference() })
	require.NotEqual(t, -1, unsupported)
	require.False(t, view.Options[unsupported].Ready)
	require.Empty(t, view.Options[unsupported].Quote)
	require.NotEmpty(t, view.Options[unsupported].Reason)
	_, err = s.ChooseModelPurpose(ctx, org, "actor", "select-second", d.ModelPurposeInput{ExpectedRevision: view.Revision, Purpose: string(op), Reference: &b, Quote: opts.Quote}, func(context.Context) error { return nil })
	require.NoError(t, err)
	pinned := read(b)
	ordinary, _, err = s.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, "")
	require.NoError(t, err)
	require.Equal(t, a, ordinary.Reference)
	require.NotEqual(t, original, pinned)
	readBlocked := func(reason string) {
		q, digest, err := s.CommerceDecisionRoute(ctx, org)
		require.ErrorIs(t, err, d.ErrNeedsConfiguration)
		require.False(t, q.Ready)
		require.Equal(t, b, q.Reference)
		require.Empty(t, digest)
		if reason != "" {
			require.Equal(t, reason, q.Reason)
		}
	}
	e := c.CommerceDecisionEvidence[1]
	c.CommerceDecisionEvidence[1].ProofSHA256 = strings.Repeat("d", 64)
	require.NotEqual(t, pinned, read(b))
	c.CommerceDecisionEvidence[1] = e
	c.CommerceDecisionEvidence[1].Capacity.ValidUntil = c.now().Unix()
	readBlocked("MODEL_EVIDENCE_MISSING")
	c.CommerceDecisionEvidence[1] = e
	c.CommerceDecisionEvidence[1].CredentialReference = "channel-credential-v1:" + strings.Repeat("b", 64)
	readBlocked("CREDENTIAL_NOT_ADMITTED")
	c.CommerceDecisionEvidence[1] = e
	c.CommerceDecisionEvidence[1].Capacity.PriceVersion += "2"
	readBlocked("PRICE_APPLICABILITY_MISSING")
	c.CommerceDecisionEvidence[1] = e
	originalEnabled := c.PurposeEnabled
	c.PurposeEnabled = func(o string, op ai.Operation) bool {
		return op != ai.OperationCommerceGoalDecision && originalEnabled(o, op)
	}
	readBlocked("OPEN_CONSUMER_MISSING")
	c.PurposeEnabled = originalEnabled
	c.CommerceDecisionEvidence = c.CommerceDecisionEvidence[:1]
	readBlocked("MODEL_EVIDENCE_MISSING")
	c.CommerceDecisionEvidence = append(c.CommerceDecisionEvidence, e)
	// Existing per-organization publication and actual account state remain authoritative.
	channel.TextModels[1].Organizations = nil
	readBlocked("")
	channel.TextModels[1].Organizations = []string{org}
	store.accounts[credential.PlatformOwner].meta.Enabled = false
	readBlocked("")
	view, err = s.ModelPurposes(ctx, org, string(op))
	require.NoError(t, err)
	require.Len(t, view.Rows, 1)
	require.NotNil(t, view.Rows[0].Current)
	require.Equal(t, b, view.Rows[0].Current.Reference)
	require.Equal(t, second.Model, view.Rows[0].Current.Model)
	require.False(t, view.Rows[0].Current.Ready)
	require.Empty(t, view.Rows[0].Current.Quote)
	require.NotNil(t, view.Rows[0].Default)
	require.Equal(t, a, view.Rows[0].Default.Reference)
	require.False(t, view.Rows[0].Default.Ready)
	fixed := store.heads[d.PlatformChannelScope(conn)].Payload.PlatformChannel.Reference()
	i = slices.IndexFunc(view.Options, func(o d.ModelOption) bool { return o.Reference == fixed })
	require.NotEqual(t, -1, i, "a genuinely published legacy model remains visible")
	require.Equal(t, OpenAIQueryModel, view.Options[i].Model)
	require.False(t, view.Options[i].Ready)
	require.Empty(t, view.Options[i].Quote)
	store.accounts[credential.PlatformOwner].meta.Enabled = true
	require.Equal(t, pinned, read(b))
	ordinary, _, err = s.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatPlan, "")
	require.NoError(t, err)
	require.Equal(t, a, ordinary.Reference)
}

// The isolated catalog has no model definitions, credentials or publications.
// The purpose's availability is independent of its model configuration.
type emptyCommercePurposeCatalog struct{ *SharedCatalog }

func (emptyCommercePurposeCatalog) ModelOperations(string) []ai.Operation {
	return []ai.Operation{ai.OperationCommerceGoalDecision}
}

func TestCommerceDecisionOmitsUnregisteredDefaultButPreservesHistory(t *testing.T) {
	const org = "org"
	purpose := string(ai.OperationCommerceGoalDecision)
	catalog, err := NewCatalog(nil)
	require.NoError(t, err)
	c := &SharedCatalog{Catalog: catalog}
	store := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}}
	s := &d.SharedModelService{Catalog: emptyCommercePurposeCatalog{c}, Repository: store}
	ref := d.ModelBindingReference{ID: "openai-mini", Version: "approved-default-v1"}
	q, err := c.QualifyModel(t.Context(), org, d.ModelCategoryText, ref)
	require.NoError(t, err)
	require.True(t, q.UnregisteredPlaceholder)
	require.False(t, q.Ready)
	view, err := s.ModelPurposes(t.Context(), org, purpose)
	require.NoError(t, err)
	require.Empty(t, view.Options)
	require.Len(t, view.Rows, 1)
	require.Nil(t, view.Rows[0].Default)
	require.Nil(t, view.Rows[0].Current)

	// A saved reference predating persisted text labels is still a real
	// historical choice, even if there is no longer any admitted definition.
	// Neither version may silently lose its readback or become selectable.
	for _, version := range []int{1, 2} {
		save := d.SharedModelSelection{
			SchemaVersion: version, UnitVersion: ai.AIPointMicrounitV1, DefaultChannel: "openai-direct",
			Text: ref, Image: d.ModelBindingReference{ID: "openai-flare", Version: "approved-default-v1"}, Multimodal: ref,
		}
		store.put(d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}, d.Payload{SharedModels: &save})
		view, err = s.ModelPurposes(t.Context(), org, purpose)
		require.NoError(t, err)
		require.Empty(t, view.Options)
		require.Len(t, view.Rows, 1)
		require.NotNil(t, view.Rows[0].Default)
		require.Equal(t, ref, view.Rows[0].Default.Reference)
		require.Equal(t, OpenAIQueryModel, view.Rows[0].Default.Model)
		require.False(t, view.Rows[0].Default.Ready)
		require.Empty(t, view.Rows[0].Default.Quote)
		require.Equal(t, view.Rows[0].Default, view.Rows[0].Current)
		_, err = s.ChooseModelPurpose(t.Context(), org, "actor", "no-reselect", d.ModelPurposeInput{ExpectedRevision: view.Revision, Purpose: purpose, Reference: &ref, Quote: "invalid"}, func(context.Context) error { return nil })
		require.Error(t, err)
	}

	store.put(d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}, d.Payload{SharedModels: &d.SharedModelSelection{
		SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Text: ref, TextModel: "historical-default", TextChannelName: "Old channel",
		ModelPurposes: map[string]d.PurposeSelection{purpose: {Reference: ref, Model: "historical-specified", ChannelName: "Legacy"}},
	}})
	view, err = s.ModelPurposes(t.Context(), org, purpose)
	require.NoError(t, err)
	require.Empty(t, view.Options, "historical choices are not valid new options")
	require.Len(t, view.Rows, 1)
	require.True(t, view.Rows[0].Specified)
	require.NotNil(t, view.Rows[0].Default)
	require.Equal(t, "historical-default", view.Rows[0].Default.Model)
	require.False(t, view.Rows[0].Default.Ready)
	require.NotNil(t, view.Rows[0].Current)
	require.Equal(t, "historical-specified", view.Rows[0].Current.Model)
	require.False(t, view.Rows[0].Current.Ready)
}

func TestCommerceDecisionQualificationKeepsEnterpriseUsageOnly(t *testing.T) {
	const org = "seller-a"
	conn := ai.ScopedCommandID("uc-", "owned", "org", "actor", "scope")
	ref := d.OwnedTextReference(org, conn, "synthetic-enterprise", "m1", "owned-text-receipt")
	p := ai.ModelProfile{ClientName: ref.ID, ConnectionID: conn, ModelID: "synthetic-enterprise", ProviderID: "openai", AdapterKind: "openai-responses", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		EndpointIdentityDigest: governed.EndpointIdentityDigest(ai.OfficialOpenAITextEndpoint), CredentialVersion: "channel-credential-v1:" + strings.Repeat("a", 64), RoutingPolicyVersion: "route",
		PromptVersion: "ai-workbench-chat-plan-v4", OutputSchemaVersion: "ai-workbench-plan-decision-v1", OwnedTextEvidence: "owned-text-receipt", OwnedTextSnapshot: "synthetic-enterprise-2026-12-18", UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly,
		MaximumPromptTokens: 12000, MaximumCompletionTokens: 512, MaximumInputBytes: 16000, MaximumOutputBytes: 8192, DeadlineBound: time.Second}
	require.True(t, p.OwnedEnterpriseText())
	e := CommerceDecisionEvidence{OrganizationID: org, CredentialOwner: org, Reference: ref, Model: p.ModelID, ConnectionID: conn, CredentialReference: p.CredentialVersion, Protocol: p.AdapterKind, SchemaVersion: ai.CommerceDecisionSchema,
		SchemaSHA256: CommerceDecisionSchemaDigest(), UsageMappingVersion: p.UsageMappingVersion, ProofSHA256: strings.Repeat("b", 64),
		Capacity: ai.TextCapacityEvidence{Version: "bounds-v1", PriceVersion: string(ai.ModelUsageOnly), ValidUntil: time.Now().Add(time.Hour).Unix(), EndpointDigest: p.EndpointIdentityDigest, ContextTokens: 8192, InputTokens: 6500, OutputTokens: 256, WireBytes: 10000, ContextFraming: 500, BillingFraming: 10, OutputIncludesReasoning: true}}
	require.NoError(t, ValidateCommerceDecisionEvidence([]CommerceDecisionEvidence{e}))
	c := &SharedCatalog{CommerceDecisionEvidence: []CommerceDecisionEvidence{e}, PurposeEnabled: func(o string, _ ai.Operation) bool { return o == org }}
	q := d.ModelQualification{OrganizationID: org, Category: d.ModelCategoryText, Reference: ref, Channel: "openai-direct", Source: "enterprise", Model: p.ModelID, Ready: true, ProfileVersion: "original", Text: &p, TextProfiles: map[string]ai.ModelProfile{string(ai.OperationAIWorkbenchChatPlan): p}}
	resolved, err := c.QualifyCommerceDecision(t.Context(), org, q)
	require.NoError(t, err)
	require.True(t, resolved.Ready, resolved.Reason)
	require.Len(t, resolved.TextProfiles, 1)
	require.Equal(t, 6000, resolved.Text.MaximumInputBytes)
	require.Equal(t, ai.ModelUsageOnly, resolved.Text.BillingMode)
	require.Empty(t, resolved.Price)
	require.Empty(t, resolved.Text.PlatformTextLimits)
	require.False(t, resolved.PlainChatReady)
	require.True(t, resolved.Text.CommerceDecisionShape())
	require.Empty(t, q.Text.CommerceDecisionEvidence)
	q.CredentialOwner = credential.PlatformOwner
	bad, err := c.QualifyCommerceDecision(t.Context(), org, q)
	require.NoError(t, err)
	require.False(t, bad.Ready)
}
