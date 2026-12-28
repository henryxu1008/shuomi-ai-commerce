package routeconfig

import (
	"context"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type commerceReceiptCatalog struct {
	sharedCatalogFixture
	receipt, observed CommerceActionConfiguration
	pending           bool
	onRefresh         func()
}

func (*commerceReceiptCatalog) ModelOperations(string) []ai.Operation {
	return []ai.Operation{ai.OperationCommerceGoalDecision}
}

func (*commerceReceiptCatalog) CommerceActionChoices(context.Context, string) ([]ModelQualification, error) {
	return nil, nil
}

func (c *commerceReceiptCatalog) QualifyOwnedCommerceAction(_ context.Context, org string, ref ModelBindingReference) (ModelQualification, error) {
	e := c.receipt
	q := ModelQualification{OrganizationID: org, Category: ModelCategoryText, Reference: ref, Channel: "openai-direct",
		Source: "enterprise", Model: e.Model, Ready: true, ProfileVersion: e.ModelVersion, BoundEvidenceVersion: e.ReceiptProof, CommerceConfiguration: &e}
	if c.pending {
		q.Ready, q.CommerceConfiguration, q.Reason = false, nil, "MODEL_CAPACITY_MISSING"
	}
	return q, nil
}

func (c *commerceReceiptCatalog) RefreshCommerceDocuments(ctx context.Context, channel, model string, allow func(context.Context) bool) {
	if allow(ctx) && model == c.receipt.Model {
		c.pending = false
		if c.onRefresh != nil {
			c.onRefresh()
		}
	}
}

func (c *commerceReceiptCatalog) CommerceExecutionDocumentsCurrent(CommerceActionConfiguration) (CommerceActionConfiguration, string, bool) {
	return c.observed, "", true
}

// An ordinary reply proof and an action proof have different opaque references
// even when both refer to a single registered model in the Chat picker.
type commercePickerCatalog struct {
	*commerceReceiptCatalog
	action   ModelBindingReference
	ordinary []ModelOption
}

func (c *commercePickerCatalog) CommerceActionChoices(ctx context.Context, org string) ([]ModelQualification, error) {
	q, err := c.QualifyOwnedCommerceAction(ctx, org, c.action)
	return []ModelQualification{q}, err
}

func (c *commercePickerCatalog) TextOptions(context.Context, string) ([]ModelOption, error) {
	return c.ordinary, nil
}

func (c *commercePickerCatalog) QualifyExplicitText(_ context.Context, org string, ref ModelBindingReference) (ModelQualification, error) {
	return ModelQualification{OrganizationID: org, Source: "enterprise", Category: ModelCategoryText, Reference: ref, Channel: "openai-direct", Model: c.receipt.Model, Reason: "OPEN_CONSUMER_MISSING"}, nil
}

func TestCommerceDecisionKeepsReceiptButRequiresCurrentMatchingDocuments(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	const org = "org-a"
	conn := ai.ScopedCommandID("uc-", "fixture", org, "actor", "key")
	sha := strings.Repeat("a", 64)
	e := CommerceActionConfiguration{
		SchemaVersion: ai.CommerceDecisionSchemaV2, ConnectionID: conn, CredentialReference: "credential", CredentialRevision: 1, RegistrationRevision: 1,
		Model: "future-model", ModelVersion: "v1", ReceiptProof: ai.ScopedCommandID("ability-", "fixture", org, conn, "proof"),
		PriceMaxInput: 65536, InputMicros: 1000000, OutputMicros: 2000000, CachedMicros: 100000,
		Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: "future-model", Snapshot: "future-model-2026-01-01",
			ContextTokens: 128000, InputTokens: 96000, OutputTokens: 32000, ModelCardSHA: sha, PriceDocumentSHA: sha, SourceSHA: sha,
			ObservedAt: now.Add(-48 * time.Hour).Unix(), ValidUntil: now.Add(-24 * time.Hour).Unix()},
	}
	require.True(t, e.Valid(now), "a successful test is not a live execution grant")
	require.False(t, e.Valid(now.Add(-49*time.Hour)))
	ref := CommerceActionReference(org, conn, e.Model, e.ModelVersion, e.CredentialReference, e.Capacity.Snapshot)
	choice := sharedChoiceFixture()
	choice.ModelPurposes = map[string]PurposeSelection{string(ai.OperationCommerceGoalDecision): {Reference: ref, Model: e.Model}}
	repo := &sharedRepositoryFixture{current: Revision{ID: "revision", Scope: Scope{OrganizationID: org, Capability: SharedModelCapability}, SchemaVersion: 1, Payload: Payload{SharedModels: &choice}}}
	catalog := &commerceReceiptCatalog{receipt: e, observed: e}
	service := &SharedModelService{Catalog: catalog, Repository: repo}
	t.Run("one Chat choice per owned registration", func(t *testing.T) {
		other := ai.ScopedCommandID("uc-", "fixture", org, "actor", "other")
		ordinary := func(id, version string) ModelOption {
			return ModelOption{Category: ModelCategoryText, Reference: OwnedTextReference(org, id, e.Model, version, "text-proof")}
		}
		c := &commercePickerCatalog{commerceReceiptCatalog: &commerceReceiptCatalog{receipt: e}, action: ref, ordinary: []ModelOption{ordinary(conn, e.ModelVersion), ordinary(other, e.ModelVersion), ordinary(conn, "v2")}}
		picker := SharedModelService{Catalog: c, Repository: repo}
		for _, pending := range []bool{false, true} {
			c.pending = pending
			v, err := picker.ModelPurposes(ctx, org, string(ai.OperationCommerceGoalDecision))
			require.NoError(t, err)
			require.Len(t, v.Options, 3)
			require.Equal(t, ref, v.Rows[0].Current.Reference)
			require.Equal(t, ref, v.Options[0].Reference)
			require.Equal(t, !pending, v.Options[0].Ready)
			if pending {
				require.Empty(t, v.Options[0].Quote)
				require.Equal(t, "MODEL_CAPACITY_MISSING", v.Options[0].Reason)
			} else {
				require.NotEmpty(t, v.Options[0].Quote)
			}
			require.Equal(t, c.ordinary[1].Reference, v.Options[1].Reference)
			require.Equal(t, c.ordinary[2].Reference, v.Options[2].Reference)
		}
	})
	q, rev, err := service.ReadModelPurpose(ctx, org, ai.OperationCommerceGoalDecision, "")
	require.NoError(t, err)
	require.Equal(t, e, *q.CommerceConfiguration)
	frozen, err := q.TextReplyRevision(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, rev, frozen)
	original, err := sharedDigest(struct {
		Org, Purpose string
		Ref          ModelBindingReference
		Evidence     CommerceActionConfiguration
	}{org, string(ai.OperationCommerceGoalDecision), ref, e})
	require.NoError(t, err)
	require.Equal(t, original, frozen, "a historical receipt with capacity keeps its original digest")
	blocked := func() {
		t.Helper()
		result, _, err := service.CommerceDecisionRoute(ctx, org)
		require.ErrorIs(t, err, ErrCommerceDocumentsRefresh)
		require.Nil(t, result.Text)
	}
	blocked()
	live := e
	live.Capacity.ObservedAt, live.Capacity.ValidUntil = now.Add(-time.Minute).Unix(), now.Add(time.Hour).Unix()
	live.Capacity.ModelCardSHA, live.Capacity.PriceDocumentSHA, live.Capacity.SourceSHA = strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	live.PriceMaxInput, live.InputMicros, live.Capacity.OutputTokens = 32768, 1250000, 8192
	catalog.observed = live
	current, digest, err := service.CommerceDecisionRoute(ctx, org)
	require.NoError(t, err)
	require.Equal(t, rev, digest)
	require.Equal(t, live.Capacity, current.Text.OwnedCommerceAction.Capacity)
	require.Equal(t, live.InputMicros, current.Text.OwnedCommerceAction.InputMicros)
	require.Equal(t, live.PriceMaxInput, current.Text.MaximumPromptTokens)
	require.Equal(t, live.Capacity.OutputTokens, current.Text.MaximumCompletionTokens)
	for _, change := range []func(*CommerceActionConfiguration){
		func(o *CommerceActionConfiguration) {
			o.ConnectionID = ai.ScopedCommandID("uc-", "fixture", org, "actor", "other")
		},
		func(o *CommerceActionConfiguration) {
			o.ReceiptProof = ai.ScopedCommandID("ability-", "fixture", org, conn, "other")
		},
		func(o *CommerceActionConfiguration) { o.CredentialRevision++ },
		func(o *CommerceActionConfiguration) { o.RegistrationRevision++ },
		func(o *CommerceActionConfiguration) { o.CredentialReference += "-other" },
		func(o *CommerceActionConfiguration) { o.ModelVersion += "-other" },
		func(o *CommerceActionConfiguration) { o.SchemaVersion = "" },
		func(o *CommerceActionConfiguration) { o.Capacity.Snapshot += "-other" },
		func(o *CommerceActionConfiguration) {
			o.Capacity.PublicModel += "-other"
			o.Model = o.Capacity.PublicModel
		},
		func(o *CommerceActionConfiguration) { o.Capacity.ObservedAt = now.Add(time.Minute).Unix() },
		func(o *CommerceActionConfiguration) { o.PriceMaxInput = ai.CommerceActionTestInput - 1 },
		func(o *CommerceActionConfiguration) { o.OriginWithoutCapacity = true },
	} {
		catalog.observed = live
		change(&catalog.observed)
		blocked()
	}
	// A receipt originally missing capacity can be selected once public
	// documents arrive. Losing the cache does not erase its protocol proof.
	catalog.observed, catalog.receipt, catalog.pending = live, live, true
	catalog.receipt.OriginWithoutCapacity, catalog.observed.OriginWithoutCapacity = true, true
	blocked()
	require.True(t, catalog.pending, "ordinary route reads cannot refresh documents")
	require.Empty(t, service.RefreshCommerceDecisionDocuments(ctx, org, func(context.Context) bool { return false }))
	require.True(t, catalog.pending)
	allow := func(context.Context) bool { return true }
	recovered := service.RefreshCommerceDecisionDocuments(ctx, org, allow)
	require.NotEmpty(t, recovered)
	receiptOnly, err := sharedDigest(struct {
		Org, Purpose string
		Ref          ModelBindingReference
		ReceiptProof string
	}{org, string(ai.OperationCommerceGoalDecision), ref, e.ReceiptProof})
	require.NoError(t, err)
	require.Equal(t, receiptOnly, recovered, "the route is reproducible from the original receipt even without any public facts")
	_, ready, err := service.CommerceDecisionRoute(ctx, org)
	require.NoError(t, err)
	require.Equal(t, recovered, ready)
	// Public limits filled in after the test are not part of this receipt.
	catalog.receipt.Capacity.OutputTokens--
	catalog.receipt.Capacity.SourceSHA = strings.Repeat("e", 64)
	catalog.observed.Capacity = catalog.receipt.Capacity
	fresh, same, err := service.CommerceDecisionRoute(ctx, org)
	require.NoError(t, err)
	require.Equal(t, recovered, same)
	require.Equal(t, catalog.observed.Capacity.OutputTokens, fresh.Text.MaximumCompletionTokens)
	catalog.pending = true
	catalog.onRefresh = func() {
		catalog.receipt.ReceiptProof = ai.ScopedCommandID("ability-", "fixture", org, conn, "replacement")
		catalog.observed.ReceiptProof = catalog.receipt.ReceiptProof
	}
	require.Empty(t, service.RefreshCommerceDecisionDocuments(ctx, org, allow), "a different proof cannot inherit this preparation")
	catalog.pending, catalog.receipt.ReceiptProof = true, ""
	_, _, err = service.CommerceDecisionRoute(ctx, org)
	require.NotErrorIs(t, err, ErrCommerceDocumentsRefresh)
	require.Empty(t, service.RefreshCommerceDecisionDocuments(ctx, org, allow))
	require.True(t, catalog.pending)
	require.Zero(t, repo.commits)
}
