package goalread

import (
	"context"
	"errors"
	"reflect"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
)

// ErrHistorical is returned only after EVERY recorded source has been checked.
// It permits a generic "historical" notice, never disclosure of the old answer.
var ErrHistorical = errors.New("saved evidence is historical")

func (g *Gateway) pinnedReadback(ctx context.Context, t commercetool.ToolRef, s collection.Scope, q request, o output) (handled, historical bool, err error) {
	if len(o.Rows) == 0 || o.Incomplete && (t != InspectRef()) || t == DiscoverRef() && o.Status != "READY" {
		return false, false, nil
	}
	sc := pc.Scope{OrganizationID: s.OrganizationID, ActorID: s.ActorID}
	if t == DiscoverRef() {
		if len(o.Proof.Pins) != 1 {
			return true, false, agent.ErrInvalid
		}
		p := o.Proof.Pins[0].Project
		if q.BoundProject != "" && q.BoundProject != p {
			return true, false, research.ErrForbidden
		}
		if e := g.research.AuthorizeAnalysisProject(ctx, s, p, true); e != nil {
			return true, false, e
		}
		v, e := g.projects.Get(ctx, sc, p)
		if e != nil {
			return true, false, e
		}
		if v.ID != p || v.Scope != sc || v.Archived || v.Kind != "PRODUCT_RESEARCH" || o.Rows[0].Title != safe(v.Title, 512) {
			return true, false, research.ErrConflict
		}
		return true, false, nil
	}
	if q.Project == "" || o.Proof.Project != q.Project {
		return true, false, research.ErrForbidden
	}
	if e := g.research.AuthorizeAnalysisProject(ctx, s, q.Project, true); e != nil {
		return true, false, e
	}
	for n, p := range o.Proof.Pins {
		if p.Choice == nil || p.Project != q.Project {
			return true, false, agent.ErrInvalid
		}
		c := *p.Choice
		v, e := g.research.ReadGoalEvidence(ctx, s, q.Project, c)
		if e != nil {
			return true, false, e
		}
		if v.SourceKind != p.Source {
			return true, false, research.ErrConflict
		}
		historical = historical || !v.Current
		switch t {
		case SamplesRef():
			row := row{Ref: o.Rows[n].Ref, Title: safe(v.Title, 512), SourceKind: v.SourceKind, AssessmentLookupSupported: v.AssessmentAvailable}
			if !reflect.DeepEqual(row, o.Rows[n]) {
				return true, false, research.ErrConflict
			}
		case AssessmentRef():
			if len(q.Pins) != 1 || q.Pins[0].Choice == nil || *q.Pins[0].Choice != c || !v.AssessmentAvailable || p.Assessment == nil || !research.ValidAssessmentRef(*p.Assessment) {
				return true, false, research.ErrForbidden
			}
			a, e := g.research.ReadAssessment(ctx, s, q.Project, c.CandidateID, p.Assessment.ID)
			if e != nil {
				return true, false, e
			}
			if a.Detail == nil || a.Detail.Ref != *p.Assessment || a.ID != p.Assessment.ID {
				return true, false, research.ErrForbidden
			}
			if o.Rows[n].Applicability == "CURRENT" && a.Applicability == "HISTORICAL" {
				historical = true
				continue
			}
			r := assessmentRow(a)
			r.Ref = o.Rows[n].Ref
			if !reflect.DeepEqual(r, o.Rows[n]) || a.Applicability == "CURRENT" && a.Detail.Market != c.Selection {
				return true, false, research.ErrConflict
			}
		case InspectRef():
			for _, saved := range p.Saved {
				view, err := g.research.ReadAssessment(ctx, s, q.Project, c.CandidateID, saved.Ref.ID)
				if err != nil {
					return true, false, err
				}
				if view.Detail == nil || view.Detail.Ref != saved.Ref || view.ID != saved.Ref.ID {
					return true, false, research.ErrForbidden
				}
				if saved.Applicability == "CURRENT" && view.Applicability == "HISTORICAL" {
					historical = true
				} else if saved.Applicability != view.Applicability {
					return true, false, research.ErrConflict
				}
			}
			match := false
			for _, prior := range q.Pins {
				if prior.Choice != nil && *prior.Choice == c && prior.Source == p.Source {
					match = true
					break
				}
			}
			if !match {
				return true, false, agent.ErrInvalid
			}
		default:
			return true, false, agent.ErrInvalid
		}
	}
	if t == InspectRef() {
		if !historical {
			return false, false, nil
		} // re-read exact current Catalog + Research facts, not a collection page
		if len(o.Proof.Pins) < 2 || len(o.Proof.Pins) > agent.MaxSelectionProducts || len(q.Pins) != len(o.Proof.Pins) {
			return true, false, agent.ErrInvalid
		}
		bound := agent.Binding{ContextKind: agent.ResearchSelectionContextKind, ContextID: q.Project, TargetPlatform: "product"}
		bound.ResearchSelection.InspectionDigest = o.Proof.InspectionDigest
		for n, p := range o.Proof.Pins {
			c := *p.Choice
			if p.Product == nil || p.Product.ItemID != c.Selection.ItemID || p.Product.PublicationID != c.Selection.PublicationID || p.Product.ItemRevision != strconv.FormatInt(c.Selection.Revision, 10) || p.Product.CatalogVersion != strconv.FormatUint(c.Selection.Version, 10) {
				return true, false, agent.ErrInvalid
			}
			bound.Selection[n] = *p.Product
			bound.ResearchSelection.Candidates[n] = agent.ResearchCandidateRef{CandidateID: c.CandidateID, CandidateRevision: strconv.FormatInt(c.ExpectedRevision, 10), SelectedLinkID: c.LinkID, EvidenceDigest: c.EvidenceDigest}
		}
		if !bound.Valid() {
			return true, false, agent.ErrInvalid
		}
		actual, e := g.inspector.AuthorizeHistory(ctx, bound)
		if e != nil {
			return true, false, e
		}
		if actual != s {
			return true, false, research.ErrForbidden
		}
	}
	if e := g.research.AuthorizeAnalysisProject(ctx, s, q.Project, true); e != nil {
		return true, false, e
	}
	return true, historical, nil
}
