package goalread

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
)

// A candidate page's Assessment bit is an eligibility/feature flag, NOT a
// saved assessment. Probe only the selected 2–5 items (one bounded owner page
// each); do not disclose amounts or invent records for missing data.
func (g *Gateway) probeSaved(ctx context.Context, s collection.Scope, project string, r *row, p *pin) error {
	r.AssessmentState = "LOOKUP_UNAVAILABLE"
	if !p.Lookup {
		return nil
	}
	page, e := g.research.Assessments(ctx, s, project, p.Choice.CandidateID, 0)
	if e != nil {
		if errors.Is(e, research.ErrUnsupported) || errors.Is(e, research.ErrUnavailable) {
			p.InventoryIncomplete = true
			return nil
		}
		return e
	}
	if len(page.Items) > 5 {
		return agent.ErrUnavailable
	}
	seen := map[string]bool{}
	p.InventoryIncomplete = page.NextBefore != 0
	for _, a := range page.Items {
		if a.Detail == nil {
			p.InventoryIncomplete = true
			continue
		}
		d := a.Detail
		if !research.ValidAssessmentRef(d.Ref) || a.ID != d.Ref.ID || seen[a.ID] {
			return research.ErrConflict
		}
		seen[a.ID] = true
		switch a.Applicability {
		case "CURRENT":
			if d.Market != p.Choice.Selection {
				return research.ErrConflict
			}
			r.CurrentSaved++
		case "HISTORICAL":
			r.HistoricalSaved++
		default:
			p.InventoryIncomplete = true
			continue
		}
		p.Saved = append(p.Saved, savedPin{Ref: d.Ref, Applicability: a.Applicability})
	}
	r.AssessmentAvailable = len(p.Saved) > 0
	switch {
	case p.InventoryIncomplete:
		r.AssessmentState = "LOOKUP_INCOMPLETE"
	case r.CurrentSaved > 0:
		r.AssessmentState = "CURRENT_AVAILABLE"
	case r.HistoricalSaved > 0:
		r.AssessmentState = "HISTORICAL_ONLY"
	default:
		r.AssessmentState = "NO_VISIBLE_SAVED_ASSESSMENT"
	}
	return nil
}
