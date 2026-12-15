package httpapi

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// A projection lives only for the current conversation read. Its category,
// never the display summary, determines which operation may be offered.
type chatContentResult struct {
	Ordinary bool `json:"-"`
	chatContentReviewLink
	Summary      *chatContentSummary `json:"summary,omitempty"`
	ProgressOnly bool                `json:"-"`
}

type chatVersionChange struct {
	Before aiworkbench.Subject `json:"before"`
	After  aiworkbench.Subject `json:"after"`
}

type chatContentSummary struct {
	VersionChange        *chatVersionChange              `json:"versionChange,omitempty"`
	Parameters           reviewproposal.ContentSelection `json:"parameters"`
	State                aiworkbench.TaskState           `json:"state"`
	Reason               string                          `json:"reason,omitempty"`
	ReviewState          string                          `json:"reviewState,omitempty"`
	Title                string                          `json:"title,omitempty"`
	Description          string                          `json:"description,omitempty"`
	SellingPointPosition int                             `json:"sellingPointPosition,omitempty"`
	RevisedSellingPoint  string                          `json:"revisedSellingPoint,omitempty"`
	FirstSellingPoint    string                          `json:"firstSellingPoint,omitempty"`
	SellingPointsCount   int                             `json:"sellingPointsCount,omitempty"`
}

func chatContentExcerpt(text string) string {
	const limit = 96
	normalized := strings.Join(strings.Fields(text), " ")
	if chars := []rune(normalized); len(chars) > limit {
		return string(chars[:limit]) + "…"
	}
	return normalized
}

// The reader may return task metadata even if Review denied access. Never
// derive an excerpt or an adoption claim from that metadata or from the run.
func chatReviewedSummary(p aiworkbench.ExecutionProposal, projection aiworkbench.AuthorizedTaskProjection, r *review.View) *chatContentSummary {
	if r == nil || r.Execution == nil || r.Content == nil || projection.Run == nil ||
		r.ID == "" || r.ID != projection.Review.ID || r.State != projection.Review.State || r.Revision != projection.Review.Revision ||
		r.Owner != p.Scope.ActorID || r.Policy != reviewproposal.ContentPolicyVersion {
		return nil
	}
	req, exec := projection.Run.State.Request, r.Execution
	binding := req.Binding
	if binding.ContextKind != "own_product" || binding.ContextID != p.OperationID || binding.CatalogVersion != p.CatalogVersion || binding.PublicationID != p.PublicationID || binding.ProductKey != p.ProductKey || !p.MatchesRequest(req) || !req.ScheduledSource.Absent() ||
		exec.Scope.OrganizationID != p.Scope.OrganizationID || exec.Scope.ActorID != p.Scope.ActorID ||
		exec.RunID != projection.Run.State.RunID || exec.RequestKey != req.Key || exec.Binding != binding ||
		exec.WorkbenchContextRef != p.WorkbenchContextRef || req.WorkbenchContextRef != p.WorkbenchContextRef ||
		r.Input.ProductKey != binding.ProductKey || strconv.FormatUint(r.Input.BaseVersion, 10) != binding.CatalogVersion ||
		exec.ContentSelection != p.ContentSelection || r.Content.Selection != p.ContentSelection || req.ContentSelection != p.ContentSelection {
		return nil
	}
	if r.State == "applied" {
		receipt := r.Receipt
		if receipt == nil || receipt.ProposalID != r.ID || receipt.Actor != p.Scope.ActorID || receipt.Revision != r.Revision ||
			receipt.ProductVersion <= r.Input.BaseVersion || receipt.PublicationID == "" {
			return nil
		}
	}
	summary := &chatContentSummary{Parameters: p.ContentSelection.WithoutExecutionConstraints(), State: projection.State, ReviewState: r.State}
	fields := p.ContentSelection.Fields()
	if len(fields) != len(r.Content.After) {
		return nil
	}
	for i, v := range r.Content.After {
		if v.Field != fields[i] {
			return nil
		}
		switch v.Field {
		case "title":
			summary.Title = chatContentExcerpt(v.Value)
		case "description":
			summary.Description = chatContentExcerpt(v.Value)
		case "selling_points":
			var points []string
			if json.Unmarshal([]byte(v.Value), &points) != nil || len(points) == 0 {
				return nil
			}
			summary.SellingPointsCount = len(points)
			if position := p.ContentSelection.SellingPointPosition; position != 0 {
				if position < 1 || position > len(points) {
					return nil
				}
				summary.SellingPointPosition = position
				summary.RevisedSellingPoint = chatContentExcerpt(points[position-1])
			} else {
				summary.FirstSellingPoint = chatContentExcerpt(points[0])
			}
		default:
			return nil
		}
	}
	return summary
}

func chatProgressReason(projection aiworkbench.TaskProjection, view workbenchTaskView) string {
	// Current mode or budget limitations can change the available actions
	// but cannot establish that an unstarted or uncertain run failed.
	switch projection.Reason {
	case "START_NOT_CLAIMED", "EXECUTION_OUTCOME_UNKNOWN":
		return projection.Reason
	}
	return view.Reason
}
