package goalread

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
)

func (g *Gateway) read(ctx context.Context, t commercetool.ToolRef, b agent.Binding, s collection.Scope, q request) (json.RawMessage, error) {
	o := start(b, s)
	o.Proof.Parent = q.Parent
	o.Proof.Refs = q.Refs
	o.Proof.Project = q.Project
	o.Proof.After = q.After
	if t != DiscoverRef() {
		if q.Project == "" || b.MessageGoal.ProjectID != "" && b.MessageGoal.ProjectID != q.Project {
			return nil, research.ErrForbidden
		}
		if e := g.research.AuthorizeAnalysisProject(ctx, s, q.Project, true); e != nil {
			return nil, e
		}
	}
	var e error
	if q.IncludeSavedQueries && (t != DiscoverRef() || b.MessageGoal.ProjectID != "" || g.savedQueries == nil) {
		return nil, agent.ErrInvalid
	}
	switch t {
	case DiscoverRef():
		e = g.discover(ctx, b, s, &o)
		if e == nil && q.IncludeSavedQueries && o.Status == "NO_VISIBLE_PROJECTS" && len(o.Rows) == 0 && !o.Incomplete {
			inventory, err := g.savedQueries.ReadSavedQueries(ctx, s)
			if err != nil {
				return nil, err
			}
			if !inventory.valid() {
				return nil, agent.ErrInvalid
			}
			o.Proof.SavedQueries = &inventory
		}
	case SamplesRef():
		e = g.samples(ctx, s, q, &o)
	case InspectRef():
		e = g.inspect(ctx, s, q, &o)
	case AssessmentRef():
		e = g.assess(ctx, s, q, &o)
	default:
		return nil, agent.ErrInvalid
	}
	if e != nil {
		return nil, e
	}
	if t != DiscoverRef() {
		if e = g.research.AuthorizeAnalysisProject(ctx, s, q.Project, true); e != nil {
			return nil, e
		}
	}
	wire, e := json.Marshal(o)
	if len(wire) > 48<<10 {
		return nil, agent.ErrUnavailable
	}
	return wire, e
}
func (g *Gateway) discover(ctx context.Context, b agent.Binding, s collection.Scope, o *output) error {
	sc := pc.Scope{OrganizationID: s.OrganizationID, ActorID: s.ActorID}
	var page pc.Page
	var err error
	if p := b.MessageGoal.ProjectID; p != "" {
		if err = g.research.AuthorizeAnalysisProject(ctx, s, p, true); err != nil {
			return err
		}
		view, e := g.projects.Get(ctx, sc, p)
		if e != nil {
			return e
		}
		if view.ID != p {
			return research.ErrForbidden
		}
		page.Projects = []pc.View{view}
	} else {
		page, err = g.projects.List(ctx, sc, pc.Query{Mode: "active", Kind: "PRODUCT_RESEARCH"})
		if err != nil {
			return err
		}
	}
	if len(page.Projects) > 20 {
		return agent.ErrUnavailable
	}
	for _, v := range page.Projects {
		if v.Project.Scope != sc || !collection.ValidID(v.ID) {
			return research.ErrForbidden
		}
		if v.Kind != "PRODUCT_RESEARCH" || v.Archived {
			if b.MessageGoal.ProjectID != "" {
				return research.ErrNotFound
			}
			continue
		}
		if err = g.research.AuthorizeAnalysisProject(ctx, s, v.ID, true); err != nil {
			if b.MessageGoal.ProjectID == "" && (errors.Is(err, research.ErrNotFound) || errors.Is(err, research.ErrArchived)) {
				continue
			}
			return err
		}
		o.add(row{Title: safe(v.Title, 512)}, pin{Project: v.ID})
	}
	switch {
	case page.Next != "":
		o.Status = "PROJECT_PAGE_INCOMPLETE"
		o.Incomplete = true
	case len(o.Rows) == 0:
		o.Status = "NO_VISIBLE_PROJECTS"
	case len(o.Rows) > 1:
		o.Status = "PROJECT_CHOICE_REQUIRED"
	}
	return nil
}
func (g *Gateway) samples(ctx context.Context, s collection.Scope, q request, o *output) error {
	page, err := g.research.List(ctx, s, q.Project, q.After)
	if err != nil {
		return err
	}
	rows := page.Items
	if len(rows) > 50 {
		return agent.ErrUnavailable
	}
	next := page.NextCursor
	if len(rows) > agent.MaxObservationRefs {
		rows = rows[:agent.MaxObservationRefs]
		next = rows[len(rows)-1].ID
	}
	if next != "" && (!collection.ValidID(next) || next == q.After) {
		return agent.ErrUnavailable
	}
	o.Proof.Next = next
	o.NextAvailable = next != ""
	skipped := false
	ids := map[string]bool{}
	for _, v := range rows {
		if !collection.ValidID(v.ID) || ids[v.ID] {
			return agent.ErrUnavailable
		}
		ids[v.ID] = true
		ob := v.Observation
		if ob == nil {
			skipped = true
			continue
		} // no permission, stale or temporarily unavailable; disclose no identity.
		c := research.AnalysisChoice{CandidateID: v.ID, ExpectedRevision: v.Revision, LinkID: v.SelectedLinkID, EvidenceDigest: v.EvidenceDigest, Selection: ob.Ref.Selection}
		if !collection.ValidID(c.LinkID) || c.ExpectedRevision < 1 || !research.ValidSelection(c.Selection) || c.EvidenceDigest != ob.Ref.Digest() {
			return research.ErrConflict
		}
		k := ob.Ref.Source.Kind
		o.add(row{Title: safe(ob.Title, 512), SourceKind: k, AssessmentLookupSupported: v.Assessment}, pin{Project: q.Project, Choice: &c, Source: k, Lookup: v.Assessment})
	}
	o.Incomplete = page.Incomplete || skipped || o.NextAvailable
	switch {
	case o.Incomplete:
		o.Status = "SAMPLE_PAGE_INCOMPLETE"
	case len(o.Rows) == 0:
		o.Status = "NO_VISIBLE_SAMPLES"
	}
	o.Warnings = append(o.Warnings, "SAVED_SAMPLES_ONLY", "NOT_MARKET_WIDE")
	return nil
}
func (g *Gateway) inspect(ctx context.Context, s collection.Scope, q request, o *output) error {
	if len(q.Pins) < 2 || len(q.Pins) > 5 {
		return agent.ErrInvalid
	}
	choices := make([]research.AnalysisChoice, 0, len(q.Pins))
	pins := map[string]pin{}
	for _, p := range q.Pins {
		if p.Project != q.Project || p.Choice == nil {
			return agent.ErrInvalid
		}
		if p.Source != "amazon_data" {
			o.Status = "SOURCE_NOT_SUPPORTED"
			o.Incomplete = true
			o.Warnings = append(o.Warnings, "DEEP_READ_AMAZON_DATA_ONLY")
			return nil
		}
		if _, dup := pins[p.Choice.CandidateID]; dup {
			return agent.ErrInvalid
		}
		choices = append(choices, *p.Choice)
		pins[p.Choice.CandidateID] = p
	}
	bind, ins, e := g.inspector.Prepare(ctx, q.Project, choices)
	if e != nil {
		return e
	}
	if ins.Scope != s || ins.ProjectID != q.Project || len(ins.Candidates) != len(q.Pins) || !analysis.InspectionMatchesBinding(ins, bind) {
		return research.ErrConflict
	}
	o.Proof.InspectionDigest = bind.ResearchSelection.InspectionDigest
	// Never pool amounts or infer demand. Even matching dates/currencies do not
	// establish equivalent units, shipping, discounts, or market coverage.
	o.Warnings = append(o.Warnings, "SAVED_OBSERVATIONS_ONLY", "NO_SALES_OR_DEMAND_EVIDENCE", "VERIFY_PACK_UNIT_AND_SHIPPING")
	var first [6]string
	different := false
	missing := false
	for i, c := range ins.Candidates {
		p, ok := pins[c.Research.CandidateID]
		if !ok {
			return research.ErrConflict
		}
		delete(pins, c.Research.CandidateID)
		a := *p.Choice
		m := c.Observation
		if a.EvidenceDigest != c.Research.EvidenceDigest || a.LinkID != c.Research.SelectedLinkID || strconv.FormatInt(a.ExpectedRevision, 10) != c.Research.CandidateRevision || a.Selection.ItemID != c.Ref.ItemID || strconv.FormatInt(a.Selection.Revision, 10) != c.Ref.ItemRevision || a.Selection.PublicationID != c.Ref.PublicationID || strconv.FormatUint(a.Selection.Version, 10) != c.Ref.CatalogVersion {
			return research.ErrConflict
		}
		r := row{SourceKind: p.Source, Site: m.Site, CapturedAt: m.CapturedAt, Currency: m.Currency, Price: m.Price, PriceBasis: m.PriceBasis, Gaps: append([]string{}, c.Missing...)}
		readCatalogFacts(&r, c)
		stamp, e := time.Parse(time.RFC3339, m.CapturedAt)
		if e != nil || m.Price == nil || m.Currency == "" || m.Site == "" || !declaredPackCount.MatchString(r.Pack) || !knownSalesUnit(r.Unit) || (m.PriceBasis != "displayed_listing_offer" && m.PriceBasis != "synthetic_listing_offer") {
			missing = true
		}
		key := [6]string{m.Site, m.Currency, m.PriceBasis, stamp.UTC().Format("2006-01-02"), r.Pack, r.Unit}
		if i != 0 && first != key {
			different = true
		}
		first = key
		product := c.Ref
		p.Product = &product
		if e := g.probeSaved(ctx, s, q.Project, &r, &p); e != nil {
			return e
		}
		o.add(r, p)
	}
	if different {
		o.Status = "COMPARISON_BASIS_DIFFERS"
		o.Warnings = append(o.Warnings, "COMPARISON_BASIS_DIFFERS")
	}
	if missing {
		o.Status = "PRICE_BASIS_INCOMPLETE"
		o.Warnings = append(o.Warnings, "PRICE_BASIS_INCOMPLETE")
		o.Incomplete = true
	}
	if missing || different {
		o.Warnings = append(o.Warnings, "DO_NOT_RANK_BY_UNIT_PRICE")
	}
	return nil
}
func (g *Gateway) assess(ctx context.Context, s collection.Scope, q request, o *output) error {
	if len(q.Pins) != 1 || q.Pins[0].Choice == nil || q.Pins[0].Project != q.Project {
		return agent.ErrInvalid
	}
	p := q.Pins[0]
	c := *p.Choice
	// An assessment can be CURRENT for a link even after candidate revision
	// changes. Ask the original owner for the exact candidate and require the whole pin.
	check := func() (bool, error) {
		v, e := g.research.ReadGoalEvidence(ctx, s, q.Project, c)
		if e != nil {
			return false, e
		}
		if !v.Current || v.SourceKind != p.Source {
			return false, research.ErrConflict
		}
		return v.AssessmentAvailable, nil
	}
	available, e := check()
	if e != nil {
		return e
	}
	if !available {
		o.Status = "ASSESSMENT_UNAVAILABLE"
		o.Incomplete = true
		return nil
	}
	if len(p.Saved) == 0 || len(p.Saved) > 5 {
		return agent.ErrInvalid
	}
	o.Incomplete = p.InventoryIncomplete
	current := 0
	historical := 0
	for _, listed := range p.Saved {
		v, e := g.research.ReadAssessment(ctx, s, q.Project, c.CandidateID, listed.Ref.ID)
		if e != nil {
			return e
		}
		if v.Detail == nil || v.ID != listed.Ref.ID || v.Detail.Ref != listed.Ref || v.Applicability != listed.Applicability {
			return research.ErrConflict
		}
		d := v.Detail
		pp := p
		ar := d.Ref
		pp.Assessment = &ar
		r := assessmentRow(v)
		switch v.Applicability {
		case "CURRENT":
			if d.Market != c.Selection {
				return research.ErrConflict
			}
			current++
		case "HISTORICAL":
			historical++ // Deliberately omit all historical amounts and inputs.
		default:
			o.Incomplete = true
			continue
		}
		o.add(r, pp)
	}
	switch {
	case current > 0:
		o.Status = "CURRENT_ASSESSMENT"
		o.Warnings = append(o.Warnings, "SAVED_SCENARIO_NOT_REALIZED_PROFIT")
	case o.Incomplete:
		o.Status = "ASSESSMENT_PAGE_INCOMPLETE"
	case historical > 0:
		o.Status = "HISTORICAL_ONLY"
	default:
		o.Status = "NO_CURRENT_ASSESSMENT"
	}
	if current > 1 {
		o.Warnings = append(o.Warnings, "MULTIPLE_CURRENT_SCENARIOS")
	}
	if available, e = check(); e != nil {
		return e
	}
	if !available {
		return research.ErrConflict
	}
	return nil
}
func assessmentRow(v research.AssessmentView) row {
	r := row{Applicability: v.Applicability, CapturedAt: v.At.UTC().Format(time.RFC3339Nano)}
	d := v.Detail
	if d == nil || v.Applicability != "CURRENT" {
		return r
	}
	r.CostStatus = d.Result.Status
	r.Gaps = append([]string(nil), d.Result.Fields...)
	if d.RuleVersion == research.CostRuleVersion && d.Result.Status == "COMPUTABLE" {
		r.Contribution = d.Result.Contribution
		r.ContributionCurrency = "USD"
		in := d.Input
		r.Assumptions = &assumptions{Channel: safe(in.Channel, 512), Fulfillment: safe(in.Fulfillment, 512), Specification: safe(in.Specification, 512), Quantity: in.Quantity, SalesPrice: in.Price, RefundRate: in.RefundRate, PurchaseCurrency: in.PurchaseCurrency, ExchangeRate: in.ExchangeRate, SalesAsOf: in.SalesBasis.AsOf}
	}
	return r
}
