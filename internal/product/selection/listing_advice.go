package selection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ListingAdvice is a read-only view of a previously validated native run.
// Historical advice is not an instruction to apply the earlier decision.
type ListingAdvice struct {
	Status         string          `json:"status"`
	Overview       string          `json:"overview,omitempty"`
	Recommendation *Recommendation `json:"recommendation,omitempty"`
}
type Recommendation struct {
	ItemID   string           `json:"itemId"`
	Title    string           `json:"title"`
	Advice   string           `json:"advice"`
	Evidence []AdviceEvidence `json:"evidence"`
}
type AdviceEvidence struct {
	Path  string `json:"path"`
	Value string `json:"value"`
	// Qualifier describes the saved source, not an additional model citation.
	Qualifier string `json:"qualifier,omitempty"`
}

// ProjectListingAdvice is called only after current member and private history
// authorization. Recheck exact current source and Catalog heads before use.
func (i Inspector) ProjectListingAdvice(ctx context.Context, s agent.State, want collection.Scope, reader catalog.SnapshotReader) (ListingAdvice, error) {
	out := ListingAdvice{Status: "no_advice"}
	history, proposal, ok := ValidatedResult(s)
	if !ok {
		return out, nil
	}

	current, err := i.Inspect(ctx, s.Request.Binding)
	same := err == nil
	if err != nil && !errors.Is(err, collection.ErrConflict) && !errors.Is(err, agent.ErrConflict) {
		return ListingAdvice{}, err
	}
	if same && current.Scope != want {
		return ListingAdvice{}, collection.ErrForbidden
	}
	// Inspect can stop at the first changed item. Never disclose remaining
	// private products under an earlier authorization if exact inspection failed.
	if !same {
		scope, e := i.AuthorizeHistory(ctx, s.Request.Binding)
		if e != nil {
			return ListingAdvice{}, e
		}
		if scope != want {
			return ListingAdvice{}, collection.ErrForbidden
		}
	}
	// Inspect selects Collection's exact anchors. A newer Catalog publication
	// can exist even if the Collection entry still points at the frozen version.
	match, err := currentSelectionHeads(ctx, reader, want.OrganizationID, s.Request.Binding)
	if err != nil {
		return ListingAdvice{}, err
	}
	out.Status, out.Overview = "historical", proposal.Overview
	out.Recommendation = projectSelectionRecommendation(history, proposal)
	if same && match && out.Recommendation != nil &&
		selectionItemIsOwn(history, proposal.RecommendedItemID) && selectionItemIsOwn(current, proposal.RecommendedItemID) {
		out.Status = "selectable"
	}
	return out, nil
}

func currentSelectionHeads(ctx context.Context, reader catalog.SnapshotReader, org string, binding agent.Binding) (bool, error) {
	if reader == nil {
		return false, agent.ErrUnavailable
	}
	same := true
	for _, ref := range binding.Selection {
		if ref == (agent.SelectionProductRef{}) {
			break
		}
		id := catalog.SnapshotIdentity{TenantID: org, ProductKey: ref.ProductKey}
		head, err := reader.GetCurrentSnapshot(ctx, id)
		if errors.Is(err, catalog.ErrSnapshotNotReady) {
			return false, collection.ErrNotFound
		}
		if err != nil {
			return false, err
		}
		if head.Identity != id || head.Version == 0 || head.PublicationID == "" {
			return false, agent.ErrUnavailable
		}
		if head.PublicationID != ref.PublicationID || strconv.FormatUint(head.Version, 10) != ref.CatalogVersion {
			same = false
		}
	}
	return same, nil
}

func selectionItemIsOwn(inspection Inspection, item string) bool {
	for _, p := range inspection.Products {
		if p.Ref.ItemID == item {
			return p.SourceKind == "own"
		}
	}
	return false
}

func projectSelectionRecommendation(history Inspection, proposal Proposal) *Recommendation {
	for _, a := range proposal.Assessments {
		if a.ItemID != proposal.RecommendedItemID {
			continue
		}
		for _, p := range history.Products {
			if p.Ref.ItemID != a.ItemID {
				continue
			}
			r := &Recommendation{ItemID: a.ItemID, Advice: a.Advice, Title: "推荐商品"}
			facts := make(map[string]AdviceEvidence, len(p.Facts))
			sourceMarkers := map[string]bool{}
			for _, f := range p.Facts {
				if strings.HasSuffix(f.Path, ".uncertainty") {
					sourceMarkers[f.Path] = bytes.Equal(bytes.TrimSpace(f.Value), []byte("true"))
				}
				var value string
				if len(f.Value) == 0 || f.Value[0] != '"' || json.Unmarshal(f.Value, &value) != nil {
					var b bytes.Buffer
					if json.Compact(&b, f.Value) != nil {
						return nil
					}
					value = b.String()
				}
				if f.Path == "title" && value != "" {
					r.Title = value
				}
				facts[f.ID] = AdviceEvidence{Path: f.Path, Value: value}
			}
			for _, id := range a.EvidenceIDs {
				f, ok := facts[id]
				if !ok {
					return nil
				}
				if marker := sourceMarkerFor(f.Path); marker != "" {
					if uncertain, present := sourceMarkers[marker]; present && uncertain {
						f.Qualifier = "source_uncertain"
					} else if present || slices.Contains(p.Missing, marker) || slices.Contains(p.Missing, "additional_facts_omitted") {
						// Historical bounded inspections can keep a value but omit its
						// qualifier. Do not offer an unqualified recommendation.
						return nil
					}
				}
				r.Evidence = append(r.Evidence, f)
			}
			if len(r.Evidence) != 0 {
				return r
			}
		}
	}
	return nil
}

// Only the original source group that owns this value may qualify it. Do not
// reclassify a marker cited by the assessment itself as a second citation.
func sourceMarkerFor(path string) string {
	parts := strings.Split(path, ".")
	if len(parts) < 2 || parts[1] == "" || strings.Trim(parts[1], "0123456789") != "" {
		return ""
	}
	if len(parts) == 2 && parts[0] == "attributes" ||
		len(parts) == 3 && parts[0] == "variants" && slices.Contains([]string{"sku", "attributes", "price", "stock"}, parts[2]) {
		return parts[0] + "." + parts[1] + ".uncertainty"
	}
	return ""
}
