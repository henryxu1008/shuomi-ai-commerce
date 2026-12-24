package goalread

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
)

type fx struct {
	facts               map[string][]selection.Fact
	s                   collection.Scope
	project             string
	projects            pc.Page
	samples             research.Page
	assessments         research.AssessmentPage
	assessmentCandidate string
	denied              bool
	denyInspect         bool
	pageReads           int
	audits              []commercetool.AuditRecord
}
type projects struct{ *fx }

func (f *fx) ReadGoalEvidence(ctx context.Context, s collection.Scope, project string, c research.AnalysisChoice) (research.GoalEvidence, error) {
	if e := f.AuthorizeAnalysisProject(ctx, s, project, true); e != nil {
		return research.GoalEvidence{}, e
	}
	for _, v := range f.samples.Items {
		if v.ID == c.CandidateID && v.Observation != nil && v.EvidenceDigest == c.EvidenceDigest && v.Observation.Ref.Selection == c.Selection {
			return research.GoalEvidence{Title: v.Observation.Title, SourceKind: v.Observation.Ref.Source.Kind, Current: v.SelectedLinkID == c.LinkID && v.Revision == c.ExpectedRevision, AssessmentAvailable: v.Assessment}, nil
		}
	}
	return research.GoalEvidence{}, research.ErrNotFound
}
func (f *fx) AuthorizeHistory(ctx context.Context, b agent.Binding) (collection.Scope, error) {
	return f.s, f.AuthorizeAnalysisProject(ctx, f.s, b.ContextID, true)
}

func (p projects) List(_ context.Context, s pc.Scope, q pc.Query) (pc.Page, error) {
	if s.OrganizationID != p.s.OrganizationID || s.ActorID != p.s.ActorID || q.Kind != "PRODUCT_RESEARCH" || q.Mode != "active" {
		return pc.Page{}, pc.ErrForbidden
	}
	return p.projects, nil
}
func (p projects) Get(_ context.Context, s pc.Scope, id string) (pc.View, error) {
	for _, v := range p.projects.Projects {
		if v.ID == id && v.Scope == s {
			return v, nil
		}
	}
	return pc.View{}, pc.ErrNotFound
}
func (f *fx) AuthorizeAnalysisProject(_ context.Context, s collection.Scope, id string, active bool) error {
	if !active || f.denied || s != f.s {
		return research.ErrForbidden
	}
	for _, v := range f.projects.Projects {
		if v.ID == id && v.Kind == "PRODUCT_RESEARCH" && !v.Archived {
			return nil
		}
	}
	return research.ErrNotFound
}
func (f *fx) List(_ context.Context, s collection.Scope, id, after string) (research.Page, error) {
	if s != f.s || id != f.project {
		return research.Page{}, research.ErrForbidden
	}
	f.pageReads++
	if after != "" {
		for n, v := range f.samples.Items {
			if v.ID == after {
				return research.Page{Items: f.samples.Items[n+1:]}, nil
			}
		}
		return research.Page{}, research.ErrInvalid
	}
	return f.samples, nil
}
func (f *fx) Assessments(_ context.Context, s collection.Scope, p, c string, before int64) (research.AssessmentPage, error) {
	if c != f.assessmentCandidate {
		return research.AssessmentPage{}, nil
	}
	return f.assessments, nil
}
func (f *fx) ReadAssessment(_ context.Context, s collection.Scope, p, c, id string) (research.AssessmentView, error) {
	for _, a := range f.assessments.Items {
		if a.ID == id {
			return a, nil
		}
	}
	return research.AssessmentView{}, research.ErrNotFound
}
func (f *fx) Prepare(ctx context.Context, p string, cs []research.AnalysisChoice) (agent.Binding, analysis.Inspection, error) {
	b := agent.Binding{ContextKind: agent.ResearchSelectionContextKind, ContextID: p, TargetPlatform: "product"}
	out := analysis.Inspection{Scope: f.s, ProjectID: p, Version: analysis.InspectionVersion}
	for i, c := range cs {
		var ob *research.Observation
		for _, v := range f.samples.Items {
			if v.ID == c.CandidateID && v.Revision == c.ExpectedRevision && v.EvidenceDigest == c.EvidenceDigest {
				ob = v.Observation
			}
		}
		if ob == nil {
			return b, out, research.ErrConflict
		}
		a := agent.SelectionProductRef{ItemID: c.Selection.ItemID, ItemRevision: "1", ProductKey: c.Selection.ItemID, CatalogVersion: "1", PublicationID: c.Selection.PublicationID}
		r := agent.ResearchCandidateRef{CandidateID: c.CandidateID, CandidateRevision: "1", SelectedLinkID: c.LinkID, EvidenceDigest: c.EvidenceDigest}
		b.Selection[i] = a
		b.ResearchSelection.Candidates[i] = r
		val, _ := json.Marshal(ob.Title)
		facts := append([]selection.Fact{{Path: "title", Value: val}}, f.facts[c.CandidateID]...)
		out.Candidates = append(out.Candidates, analysis.Candidate{Ref: a, Research: r, Observation: analysis.Metadata{Site: ob.Site, CapturedAt: ob.CapturedAt, Price: ob.Price, PriceBasis: ob.PriceBasis, Currency: ob.Currency}, Facts: facts})
	}
	b.ResearchSelection.InspectionDigest = collection.Digest(out)
	return b, out, nil
}
func (f *fx) ResolvePrincipal(context.Context) (commercetool.Principal, error) {
	return commercetool.Principal{TenantID: f.s.OrganizationID, UserID: f.s.ActorID, Roles: []string{"operator"}}, nil
}
func (f *fx) Authorize(_ context.Context, p commercetool.Principal, r commercetool.PermissionRequirement) error {
	if f.denied || f.denyInspect && r.Permission == authz.PermissionLocalAgentWrite {
		return research.ErrForbidden
	}
	return nil
}
func (f *fx) RecordToolCall(_ context.Context, r commercetool.AuditRecord) error {
	f.audits = append(f.audits, r)
	return nil
}
func sample(n int) research.CandidateView {
	item, pub := uuid.NewString(), uuid.NewString()
	sel := research.Selection{ItemID: item, Revision: 1, PublicationID: pub, Version: 1}
	ref := research.EvidenceRef{Selection: sel, Source: collection.Source{Kind: "amazon_data", ProductKey: item, PublicationID: pub, OperationID: pub, Version: 1}, JobID: uuid.NewString(), Checksum: strings.Repeat("a", 64)}
	price := float64(10 + n)
	ob := &research.Observation{Title: "已存收纳盒", Ref: ref, Site: "us", CapturedAt: "2026-12-01T01:02:03Z", ASIN: "B000000001", Price: &price, Currency: "USD", PriceBasis: "displayed_listing_offer"}
	return research.CandidateView{ID: uuid.NewString(), Revision: 1, SelectedLinkID: uuid.NewString(), Observation: ob, EvidenceDigest: ref.Digest(), Assessment: true}
}

type run struct {
	*fx
	g            *Gateway
	ctx          context.Context
	b            agent.Binding
	observations []agent.Observation
	t            *testing.T
}

func setup(t *testing.T, n int) *run {
	t.Helper()
	f := &fx{s: collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}, project: uuid.NewString()}
	f.projects.Projects = []pc.View{{Project: pc.Project{ID: f.project, Scope: pc.Scope{OrganizationID: "org", ActorID: "actor"}, Fields: pc.Fields{Title: "收纳市场", Kind: "PRODUCT_RESEARCH"}}}}
	for i := 0; i < n; i++ {
		f.samples.Items = append(f.samples.Items, sample(i))
	}
	g, e := New(projects{f}, f, f, commercetool.AgentDefinition{ID: "commerce.chat", Version: version, AllowedTools: []commercetool.ToolRef{DiscoverRef(), SamplesRef(), InspectRef(), AssessmentRef()}}, commercetool.InvocationDependencies{PrincipalResolver: f, Authorizer: f, Recorder: f, Now: time.Now, AuditTimeout: 2 * time.Second, Tracer: otel.Tracer("test")})
	require.NoError(t, e)
	b, e := agent.NewMessageGoalBinding(uuid.NewString(), uuid.NewString(), "member", "")
	require.NoError(t, e)
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "org", UserID: "actor", EffectiveOrganizationID: "org", EffectiveMemberID: "member"})
	return &run{fx: f, g: g, ctx: ctx, b: b, t: t}
}
func (r *run) call(t commercetool.ToolRef, prev int, refs ...string) (output, error) {
	n := len(r.observations) + 1
	m := commercetool.CallMetadata{AgentID: "commerce.chat", AgentVersion: version, AgentRunID: "run", BusinessTaskID: "task", CallID: agent.StepCallID("run", n)}
	var res commercetool.Result
	var e error
	if prev == 0 {
		res, e = r.g.Invoke(r.ctx, t, m, r.b)
	} else {
		o := r.observations[prev-1]
		res, e = r.g.InvokeObserved(r.ctx, t, m, r.b, o, agent.ObservationInput{CallID: o.CallID, Refs: refs})
	}
	if e != nil {
		return output{}, e
	}
	obs := agent.Observation{Step: n, CallID: m.CallID, Tool: t, AuditStatus: res.AuditStatus, Output: res.Output}
	r.observations = append(r.observations, obs)
	return parse(obs)
}
func (r *run) ok(t commercetool.ToolRef, prev int, refs ...string) output {
	r.t.Helper()
	o, e := r.call(t, prev, refs...)
	require.NoError(r.t, e)
	return o
}
func TestRegisteredToolsAreNotImplicitlyApproved(t *testing.T) {
	r := setup(t, 2)
	menu := commercetool.AgentDefinition{ID: "commerce.chat", Version: version, AllowedTools: []commercetool.ToolRef{DiscoverRef()}}
	g, err := New(projects{r.fx}, r.fx, r.fx, menu, r.g.deps)
	require.NoError(t, err)
	ds := g.BoundDefinitions()
	require.Len(t, ds, 1)
	require.Equal(t, DiscoverRef(), ds[0].Ref)
	r.g = g
	r.ok(DiscoverRef(), 0)
	_, err = r.call(SamplesRef(), 1, "s1")
	require.Error(t, err)
	require.Zero(t, r.pageReads)
}

func TestDiscoveryBoundedAndAmbiguityDoesNotSelect(t *testing.T) {
	for _, status := range []string{"NO_VISIBLE_PROJECTS", "PROJECT_PAGE_INCOMPLETE", "PROJECT_CHOICE_REQUIRED"} {
		t.Run(status, func(t *testing.T) {
			r := setup(t, 0)
			switch status {
			case "NO_VISIBLE_PROJECTS":
				r.projects.Projects = nil
			case "PROJECT_PAGE_INCOMPLETE":
				r.projects.Next = "more"
			case "PROJECT_CHOICE_REQUIRED":
				v := r.projects.Projects[0]
				v.ID = uuid.NewString()
				r.projects.Projects = append(r.projects.Projects, v)
			}
			o := r.ok(DiscoverRef(), 0)
			require.Equal(t, status, o.Status)
			_, e := r.call(SamplesRef(), 1, "s1")
			require.Error(t, e)
			require.Zero(t, r.pageReads)
		})
	}
}
func TestRecordedSamplesPriceBasisAndFreshReadback(t *testing.T) {
	r := setup(t, 2)
	r.b.MessageGoal.ProjectID = r.project
	r.samples.Items[1].Observation.CapturedAt = "2026-12-02T00:00:00Z"
	r.samples.Items[1].Observation.Currency = "EUR"
	// Inspector orders by item ID.
	if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
		r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
	}
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	o := r.ok(InspectRef(), 2, "s1", "s2")
	require.Len(t, o.Rows, 2)
	require.Contains(t, o.Warnings, "COMPARISON_BASIS_DIFFERS")
	require.Contains(t, o.Warnings, "NO_SALES_OR_DEMAND_EVIDENCE")
	raw, e := ModelOutput(r.observations[2])
	require.NoError(t, e)
	require.NotContains(t, string(raw), r.samples.Items[0].ID)
	require.NotContains(t, string(raw), "proof")
	label, e := DescribeSource(r.observations[2], "s2")
	require.NoError(t, e)
	require.Contains(t, label, "采集时展示价")
	require.NoError(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	require.Len(t, r.audits, 3)
	r.denyInspect = true
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.denyInspect = false
	r.samples.Items[0].Revision++
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.samples.Items[0].Revision--
	r.projects.Projects[0].Archived = true
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
}
func TestEmptyPartialUnsupportedAndPagination(t *testing.T) {
	r := setup(t, 0)
	r.ok(DiscoverRef(), 0)
	o := r.ok(SamplesRef(), 1, "s1")
	require.Equal(t, "NO_VISIBLE_SAMPLES", o.Status)
	require.False(t, o.Incomplete)
	r.samples.Incomplete = true
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	o = r.ok(SamplesRef(), 1, "s1")
	require.Equal(t, "SAMPLE_PAGE_INCOMPLETE", o.Status)
	require.True(t, o.Incomplete)
	r = setup(t, 21)
	r.ok(DiscoverRef(), 0)
	o = r.ok(SamplesRef(), 1, "s1")
	require.Len(t, o.Rows, 20)
	require.True(t, o.NextAvailable)
	require.Equal(t, "s20", o.Rows[19].Ref)
	o = r.ok(SamplesRef(), 2, "next")
	require.Len(t, o.Rows, 1)
	require.False(t, o.NextAvailable)
	r = setup(t, 2)
	v := &r.samples.Items[1]
	v.Observation.Ref.Source.Kind = collection.SourceSHEINUSData
	v.EvidenceDigest = v.Observation.Ref.Digest()
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	o = r.ok(InspectRef(), 2, "s1", "s2")
	require.Equal(t, "SOURCE_NOT_SUPPORTED", o.Status)
	require.Empty(t, o.Rows)
}
func TestAssessmentRechecksExactCurrentAndOmitsHistoricalAmounts(t *testing.T) {
	r := setup(t, 2)
	if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
		r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
	}
	v := r.samples.Items[0]
	r.assessmentCandidate = v.ID
	id := uuid.NewString()
	a := research.AssessmentRef{ID: id, Revision: 1, InputHash: strings.Repeat("a", 64), ContextHash: strings.Repeat("b", 64)}
	r.assessments.Items = []research.AssessmentView{{ID: id, Revision: 2, At: time.Now().UTC(), Applicability: "CURRENT", Detail: &research.AssessmentDetail{Ref: a, Market: v.Observation.Ref.Selection, RuleVersion: research.CostRuleVersion, Input: research.CostInput{Channel: "retail", Quantity: "2", Specification: "pack two", Price: "20.00", PurchaseCurrency: "USD"}, Result: research.CostResult{Status: "COMPUTABLE", Contribution: "4.50"}}}}
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	inspection := r.ok(InspectRef(), 2, "s1", "s2")
	require.True(t, inspection.Rows[0].AssessmentAvailable)
	require.False(t, inspection.Rows[1].AssessmentAvailable)
	_, bad := r.call(AssessmentRef(), 2, "s1")
	require.Error(t, bad)
	_, bad = r.call(AssessmentRef(), 3, "s2")
	require.Error(t, bad)
	o := r.ok(AssessmentRef(), 3, "s1")
	require.Equal(t, "CURRENT_ASSESSMENT", o.Status)
	require.Equal(t, "4.50", o.Rows[0].Contribution)
	require.Equal(t, "2", o.Rows[0].Assumptions.Quantity)
	require.NoError(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.assessments.Items[0].Applicability = "HISTORICAL"
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.ok(InspectRef(), 2, "s1", "s2")
	o = r.ok(AssessmentRef(), 5, "s1")
	require.Equal(t, "HISTORICAL_ONLY", o.Status)
	require.Empty(t, o.Rows[0].Contribution)
	require.Nil(t, o.Rows[0].Assumptions)
	r.assessments.Items[0].Detail = nil
	o = r.ok(InspectRef(), 2, "s1", "s2")
	require.Equal(t, "LOOKUP_INCOMPLETE", o.Rows[0].AssessmentState)
	require.False(t, o.Rows[0].AssessmentAvailable)
	_, bad = r.call(AssessmentRef(), 7, "s1")
	require.Error(t, bad)
}
func TestRejectsRawDuplicateCrossMemberAndWrongObservedKind(t *testing.T) {
	r := setup(t, 2)
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	for _, v := range [][]string{{"s1"}, {"s1", "s1"}, {r.samples.Items[0].ID, "s2"}, {"s1", "s3"}} {
		_, e := r.call(InspectRef(), 2, v...)
		require.Error(t, e)
	}
	_, e := r.call(InspectRef(), 1, "s1", "s2")
	require.Error(t, e)
	r.b.MessageGoal.MemberID = "other"
	_, e = r.call(InspectRef(), 2, "s1", "s2")
	require.Error(t, e)
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.b.MessageGoal.MemberID = "member"
	bad := r.observations[1]
	bad.Output = json.RawMessage(strings.ReplaceAll(string(bad.Output), "已存收纳盒", "伪造"))
	require.Error(t, r.g.Revalidate(r.ctx, r.b, []agent.Observation{r.observations[0], bad}))
}
