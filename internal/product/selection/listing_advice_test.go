package selection

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

type adviceHeads func(catalog.SnapshotIdentity) (catalog.PublishedSnapshot, error)

func (f adviceHeads) GetCurrentSnapshot(_ context.Context, id catalog.SnapshotIdentity) (catalog.PublishedSnapshot, error) {
	return f(id)
}

func TestListingAdviceChecksEveryCandidateAndUsesOnlyCitedFacts(t *testing.T) {
	i, ctx, choices, store := inspectionFixture(t)
	binding, original, err := i.Prepare(ctx, uuid.NewString(), choices)
	require.NoError(t, err)
	scope := original.Scope
	winner, other := original.Products[0], original.Products[1]
	// The native validator allows a partial comparison. It must not invent an
	// assessment for the unassessed candidate or ignore that candidate's access.
	proposal := Proposal{Overview: "Read the retained comparison", RecommendedItemID: winner.Ref.ItemID,
		Assessments: []Assessment{{ItemID: winner.Ref.ItemID, Advice: "Check the quoted price", EvidenceIDs: []string{winner.Facts[2].ID}}}}
	state := func(h Inspection, proposal Proposal) agent.State {
		wire, e := json.Marshal(h)
		require.NoError(t, e)
		payload, e := json.Marshal(proposal)
		require.NoError(t, e)
		s := agent.State{Phase: agent.HumanReviewRequired, Request: agent.Request{Binding: binding, PolicyVersion: agentconfig.SelectionPolicyVersion, PromptVersion: agentconfig.SelectionPromptVersion},
			DomainProposal: &agent.DomainProposal{Kind: agentconfig.SelectionProposalKind, Payload: payload},
			History:        []agent.Observation{{Tool: agentconfig.SelectionInspectToolRef(), CallID: "inspect-evidence", AuditStatus: commercetool.AuditStatusRecorded, Output: wire}}}
		s.Validation = &agent.Validation{Valid: true, PolicyVersion: agentconfig.SelectionPolicyVersion, CandidateHash: collection.Digest(s.DomainProposal)}
		return s
	}
	var changed, denied string
	reads := []string{}
	heads := adviceHeads(func(id catalog.SnapshotIdentity) (catalog.PublishedSnapshot, error) {
		require.Equal(t, scope.OrganizationID, id.TenantID)
		reads = append(reads, id.ProductKey)
		if id.ProductKey == denied {
			return catalog.PublishedSnapshot{}, collection.ErrForbidden
		}
		head := catalog.PublishedSnapshot{Identity: id, Version: 1, PublicationID: "publication-" + id.ProductKey}
		if id.ProductKey == changed {
			head.Version++
			head.PublicationID += "-revised"
		}
		return head, nil
	})
	check := func(history Inspection, p Proposal, status string) ListingAdvice {
		t.Helper()
		got, e := i.ProjectListingAdvice(ctx, state(history, p), scope, heads)
		require.NoError(t, e)
		require.Equal(t, status, got.Status)
		return got
	}
	got := check(original, proposal, "selectable")
	require.Equal(t, []string{winner.Ref.ProductKey, other.Ref.ProductKey}, reads)
	require.Equal(t, winner.Ref.ProductKey, got.Recommendation.Title)
	require.Equal(t, proposal.Assessments[0].Advice, got.Recommendation.Advice)
	require.Equal(t, []AdviceEvidence{{Path: "variants.0.price", Value: `{"amount":12,"currency":"CNY"}`}}, got.Recommendation.Evidence)
	changed = other.Ref.ProductKey
	require.Equal(t, got.Recommendation, check(original, proposal, "historical").Recommendation)
	// An earlier changed head must not mask a later lost permission.
	changed, denied = winner.Ref.ProductKey, other.Ref.ProductKey
	hidden, e := i.ProjectListingAdvice(ctx, state(original, proposal), scope, heads)
	require.ErrorIs(t, e, collection.ErrForbidden)
	require.Equal(t, ListingAdvice{}, hidden)
	changed, denied = "", ""
	var copied Inspection
	copied.Products = append([]Product{}, original.Products...)
	copied.Products[0].SourceKind = "acquisition"
	check(copied, proposal, "historical")
	item := store.items[winner.Ref.ItemID]
	item.Source.Kind = "market"
	store.items[item.ID] = item
	check(original, proposal, "historical")
	item.Source.Kind = "own"
	store.items[item.ID] = item
	noWinner := proposal
	noWinner.RecommendedItemID = ""
	require.Nil(t, check(original, noWinner, "historical").Recommendation)
	invalid := proposal
	invalid.Assessments = append([]Assessment{}, proposal.Assessments...)
	invalid.Assessments[0].EvidenceIDs = []string{other.Facts[0].ID}
	require.Equal(t, ListingAdvice{Status: "no_advice"}, check(original, invalid, "no_advice"))
	missing, e := i.ProjectListingAdvice(ctx, state(original, proposal), scope, nil)
	require.ErrorIs(t, e, agent.ErrUnavailable)
	require.Equal(t, ListingAdvice{}, missing)
}

// Exercise the original inspect projection and proposal validator: citing a
// price or attribute alone is legal and must not strip the source warning.
func TestListingAdvicePreservesOnlyTheCitedValuesOwnSourceQualifier(t *testing.T) {
	i, ctx, choices, _ := inspectionFixture(t)
	_, original, err := i.Prepare(ctx, uuid.NewString(), choices)
	require.NoError(t, err)
	r := original.Products[0].Ref
	detail := collection.ItemDetail{Item: collection.Item{Source: collection.Source{Kind: "own"}}, Product: catalog.ProductSnapshot{
		Title: "Saved product",
		Attributes: []catalog.Attribute{
			{Name: "fiber", Value: "cotton", Trace: catalog.Trace{IsInferred: true}},
			{Name: "color", Value: "red"},
		},
		Variants: []catalog.Variant{
			{Price: &catalog.Price{Amount: 12, Currency: "CNY"}, Trace: catalog.Trace{NeedsReview: true}},
			{Price: &catalog.Price{Amount: 27, Currency: "CNY"}},
		},
	}}
	original.Products[0] = project(r, detail)
	// A marker on the SAME path on the other product must not qualify ours.
	detail.Product.Variants[1].Trace.NeedsReview = true
	original.Products[1] = project(original.Products[1].Ref, detail)
	recommend := func(in Inspection, path string) *Recommendation {
		t.Helper()
		raw, err := json.Marshal(in)
		require.NoError(t, err)
		parsed, err := ParseInspection(raw)
		require.NoError(t, err)
		for _, f := range parsed.Products[0].Facts {
			if f.Path != path {
				continue
			}
			p := Proposal{RecommendedItemID: r.ItemID, Overview: "Compare the saved facts", Assessments: []Assessment{{
				ItemID: r.ItemID, Advice: "Verify before listing", EvidenceIDs: []string{f.ID},
			}}}
			require.NoError(t, ValidateProposal(parsed, p))
			return projectSelectionRecommendation(parsed, p)
		}
		t.Fatalf("missing fixture path %s", path)
		return nil
	}
	for _, tc := range []struct{ path, qualifier string }{
		{"variants.0.price", "source_uncertain"}, {"attributes.0", "source_uncertain"},
		{"variants.1.price", ""}, {"attributes.1", ""}, {"title", ""},
		{"variants.0.uncertainty", ""},
	} {
		rr := recommend(original, tc.path)
		require.NotNil(t, rr)
		require.Len(t, rr.Evidence, 1, "a source qualifier is not a second citation")
		require.Equal(t, tc.path, rr.Evidence[0].Path)
		require.Equal(t, tc.qualifier, rr.Evidence[0].Qualifier)
	}
	// Old records can record a dropped marker under Missing or truncate that
	// list itself. Neither case is evidence that this source was confirmed.
	var kept []Fact
	for _, f := range original.Products[0].Facts {
		if f.Path != "variants.0.uncertainty" {
			kept = append(kept, f)
		}
	}
	original.Products[0].Facts = kept
	for _, missing := range []string{"variants.0.uncertainty", "additional_facts_omitted"} {
		original.Products[0].Missing = []string{missing}
		require.Nil(t, recommend(original, "variants.0.price"))
		require.NotNil(t, recommend(original, "title"), "unrelated non-group fields are not qualified")
	}
}
