package review

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// CopyReference names the base of another review. Its output is joined to
// the next base by exact publication ID, never by arithmetic on versions.
type CopyReference struct {
	AssistantMessageID string       `json:"assistantMessageId"`
	TaskID             string       `json:"taskId"`
	ReviewID           string       `json:"reviewId"`
	Revision           uint64       `json:"revision,string"`
	BaseVersion        uint64       `json:"baseVersion,string"`
	BasePublicationID  string       `json:"basePublicationId"`
	Targets            *CopyTargets `json:"targets,omitempty"`
}

func (r CopyReference) clone() CopyReference {
	if r.Targets != nil {
		t := *r.Targets
		t.Positions = slices.Clone(t.Positions)
		r.Targets = &t
	}
	return r
}
func (s CopySource) references() []CopyReference {
	if s.Generated == nil {
		return s.History
	}
	return append(slices.Clone(s.History), *s.Generated)
}

func (t CopyTargets) empty() bool { return !t.Title && !t.Description && len(t.Positions) == 0 }

// Start with the union and subtract each explicit assignment exactly once.
// What remains comes from the current applied review's before values.
func (s CopySource) assignments() ([]CopyTargets, bool) {
	if !s.Targets.Valid() || len(s.History) > 3 || s.History != nil && len(s.History) == 0 {
		return nil, false
	}
	if n := len(s.History); n > 0 && s.History[n-1].Targets == nil {
		return nil, false
	}
	if g := s.Generated; g != nil && (g.Revision != 1 || g.BaseVersion != s.ProductVersion || g.BasePublicationID != s.PublicationID ||
		g.Targets == nil || g.Targets.Title || g.Targets.Description || len(g.Targets.Positions) != 1 ||
		!s.Targets.Title && !s.Targets.Description && len(s.Targets.Positions) < 2) {
		return nil, false
	}
	remaining := s.Targets
	remaining.Positions = slices.Clone(remaining.Positions)
	refs := s.references()
	groups := make([]CopyTargets, len(refs)+1)
	seen := map[string]bool{s.ProposalID: true, s.AssistantMessageID: true, s.TaskID: true}
	for i, r := range refs {
		if r.Revision == 0 || r.BaseVersion == 0 || !ValidKey(r.BasePublicationID) {
			return nil, false
		}
		for _, id := range []string{r.ReviewID, r.TaskID, r.AssistantMessageID} {
			if !validID(id) || seen[id] {
				return nil, false
			}
			seen[id] = true
		}
		if r.Targets == nil {
			continue
		}
		pick := *r.Targets
		if !pick.Valid() || pick.Title && !remaining.Title || pick.Description && !remaining.Description {
			return nil, false
		}
		groups[i+1] = pick
		if pick.Title {
			remaining.Title = false
		}
		if pick.Description {
			remaining.Description = false
		}
		for _, pos := range pick.Positions {
			j := slices.Index(remaining.Positions, pos)
			if j < 0 {
				return nil, false
			}
			remaining.Positions = slices.Delete(remaining.Positions, j, j+1)
		}
	}
	if len(remaining.Positions) == 0 {
		remaining.Positions = nil
	}
	groups[0] = remaining
	return groups, true
}

func (s CopySource) validOrigins(head ExecutionProvenance, others []ExecutionProvenance) bool {
	groups, ok := s.assignments()
	if !ok || head.WorkbenchContextRef.ConversationID != s.ConversationID || len(others) != len(groups)-1 || !groups[0].empty() && !groups[0].allowed(head.ContentSelection) {
		return false
	}
	for i, r := range s.references() {
		e := others[i]
		b := e.Binding
		if !e.Valid() || e.Scope != head.Scope || !e.WorkbenchContextRef.Valid() || e.WorkbenchContextRef.ConversationID != s.ConversationID || !e.SkillVersionRef.Absent() ||
			b.ContextKind != "own_product" || b.TargetPlatform != "product" || b.ContextID != head.Binding.ContextID ||
			b.ProductKey != head.Binding.ProductKey || b.PublicationID != r.BasePublicationID || b.CatalogVersion != strconv.FormatUint(r.BaseVersion, 10) ||
			e.ContentSelection.SEOKeywords || e.ContentSelection.TargetLanguage != head.ContentSelection.TargetLanguage ||
			r.Targets != nil && !r.Targets.allowed(e.ContentSelection) {
			return false
		}
		if i == len(s.History) && (!e.ContentSelection.SellingPointsOnly() || e.ContentSelection.SellingPointPosition != r.Targets.Positions[0]) {
			return false
		}
	}
	return true
}

// Acquire reviews in one order: head, its ancestors from newest to oldest,
// then a still-unpublished single point. No source may itself be a mixture.
func (s *Service) copyInputs(ctx context.Context, tx Tx, src CopySource, head Record) ([]Record, []ExecutionProvenance, error) {
	var inputs []Record
	var origins []ExecutionProvenance
	prev := head
	for i, ref := range src.references() {
		r, err := tx.Load(ref.ReviewID)
		if err != nil {
			return nil, nil, err
		}
		if r.ID != ref.ReviewID || r.Owner != head.Owner || r.Org != head.Org || r.Content == nil || r.Execution == nil || r.Restoration != nil ||
			r.Input.ProductKey != head.Input.ProductKey || r.Input.BaseVersion != ref.BaseVersion || r.BasePublicationID != ref.BasePublicationID {
			return nil, nil, ErrConflict
		}
		if i < len(src.History) {
			if r.Revision != ref.Revision || r.State != "applied" || r.Receipt == nil || r.Receipt.Actor != head.Owner || r.Receipt.ProposalID != r.ID ||
				r.Receipt.Revision != r.Revision || r.Receipt.ProductVersion != prev.Input.BaseVersion || r.Receipt.PublicationID != prev.BasePublicationID {
				return nil, nil, ErrConflict
			}
			prev = r
		}
		if err = s.authorizeWorkbench(ctx, r.Execution); err != nil {
			return nil, nil, err
		}
		inputs = append(inputs, r)
		origins = append(origins, *r.Execution)
	}
	if !src.validOrigins(*head.Execution, origins) {
		return nil, nil, ErrConflict
	}
	return inputs, origins, nil
}

func (s *Service) checkCopyPolicies(ctx context.Context, head PolicyProvenance, inputs []Record) error {
	for _, r := range inputs {
		proof, err := s.resolveRecordExecutionPolicy(ctx, r)
		if err != nil {
			return err
		}
		if head.Identity != proof.Identity || head.Mode != proof.Mode || head.ModeRevision != proof.ModeRevision || proof.Mode == agent.ModeReadOnly {
			return ErrForbidden
		}
	}
	return nil
}

func (s *Service) authorizeCopy(ctx context.Context, exec *ExecutionProvenance, restoration *Restoration) error {
	if err := s.authorizeWorkbench(ctx, accessExecution(exec, restoration)); err != nil {
		return err
	}
	if restoration != nil {
		for i := range restoration.OtherOrigins {
			if err := s.authorizeWorkbench(ctx, &restoration.OtherOrigins[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (src CopySource) compose(head Record, inputs []Record, base []ContentValue) (reviewproposal.ContentSelection, []ContentValue, error) {
	var empty reviewproposal.ContentSelection
	groups, ok := src.assignments()
	if !ok || len(inputs)+1 != len(groups) {
		return empty, nil, ErrConflict
	}
	all := append([]Record{head}, inputs...)
	next := cloneContentValues(base)
	count := 0
	for i, current := range base {
		var points []string
		if current.Field == "selling_points" {
			var err error
			points, err = contentArray(current.Value)
			if err != nil {
				return empty, nil, ErrConflict
			}
			count = len(points)
		}
		latest := true
		for j, r := range all {
			p := r.Content
			if p == nil || len(p.Before) != len(p.After) {
				return empty, nil, ErrConflict
			}
			idx := slices.IndexFunc(p.After, func(v ContentValue) bool { return v.Field == current.Field })
			if idx < 0 {
				continue
			}
			chosen := groups[j]
			value := p.Before[idx]
			if j > len(src.History) {
				if r.State != "pending" || r.Revision != 1 || len(p.Decisions) != 0 || r.Receipt != nil || value != current {
					return empty, nil, ErrConflict
				}
				value = p.After[idx]
			} else if latest {
				if p.After[idx] != current {
					return empty, nil, ErrConflict
				}
				latest = false
			}
			if value.Field != current.Field {
				return empty, nil, ErrConflict
			}
			if current.Field == "title" && chosen.Title || current.Field == "description" && chosen.Description {
				next[i] = value
			}
			if current.Field == "selling_points" && len(chosen.Positions) > 0 {
				var from []string
				if json.Unmarshal([]byte(value.Value), &from) != nil {
					return empty, nil, ErrConflict
				}
				for _, pos := range chosen.Positions {
					if pos > len(points) || pos > len(from) {
						return empty, nil, ErrConflict
					}
					points[pos-1] = from[pos-1]
				}
			}
		}
		if points != nil {
			encoded, err := encodeContentList(points)
			if err != nil {
				return empty, nil, ErrConflict
			}
			next[i].Value = encoded
		}
	}
	sel := src.Targets.selection(head.Content.Selection.TargetLanguage, count)
	if !validContentValues(sel, next, true) || !src.Targets.preserves(base, next) {
		return empty, nil, ErrConflict
	}
	return sel, next, nil
}

func (s *Service) restoredOrigin(ctx context.Context, tx Tx, r Record, writing bool) (Record, []Record, error) {
	if r.Restoration == nil {
		return r, nil, nil
	}
	src := r.Restoration.Source
	parent, err := tx.Load(src.ProposalID)
	if err != nil {
		return Record{}, nil, err
	}
	if !src.matches(parent, Scope{Org: r.Org, Actor: r.Owner}) || r.Restoration.Origin != *parent.Execution {
		return Record{}, nil, ErrConflict
	}
	inputs, origins, err := s.copyInputs(ctx, tx, src, parent)
	if err != nil {
		return Record{}, nil, err
	}
	if !slices.Equal(origins, r.Restoration.OtherOrigins) {
		return Record{}, nil, ErrConflict
	}
	if writing {
		sel, values, err := src.compose(parent, inputs, r.Content.Before)
		original, e := originalContentValues(r)
		if err != nil || e != nil || sel != r.Content.Selection || !reflect.DeepEqual(original, values) {
			return Record{}, nil, ErrConflict
		}
	}
	return parent, inputs, nil
}
