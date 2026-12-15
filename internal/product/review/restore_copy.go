package review

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// CopySource identifies an immutable applied Review, never a replacement
// execution. The client can name the source but cannot supply a value.
type CopySource struct {
	ConversationID     string      `json:"conversation_id"`
	AssistantMessageID string      `json:"assistant_message_id"`
	TaskID             string      `json:"task_id"`
	ProposalID         string      `json:"proposal_id"`
	Revision           uint64      `json:"revision,string"`
	ProductVersion     uint64      `json:"product_version,string"`
	PublicationID      string      `json:"publication_id"`
	Targets            CopyTargets `json:"targets"`
}

type Restoration struct {
	Source CopySource
	Origin ExecutionProvenance
}

func (s CopySource) valid() bool {
	return validID(s.ConversationID) && validID(s.AssistantMessageID) && validID(s.TaskID) && validID(s.ProposalID) && s.Revision > 0 && s.ProductVersion > 0 && ValidKey(s.PublicationID) && s.Targets.Valid()
}

func (r *Restoration) valid(id, owner string, in CreateInput, selection reviewproposal.ContentSelection) bool {
	p, e := r.Source, &r.Origin
	return p.valid() && p.ProposalID != id && p.ProductVersion == in.BaseVersion && e.Valid() && e.Scope.ActorID == owner && e.WorkbenchContextRef.Valid() && e.SkillVersionRef.Absent() &&
		e.Binding.ContextKind == "own_product" && e.Binding.TargetPlatform == "product" && e.Binding.ProductKey == in.ProductKey && e.Binding.PublicationID != p.PublicationID &&
		p.Targets.allowed(e.ContentSelection) && selection == p.Targets.selection(e.ContentSelection.TargetLanguage, selection.SellingPointsCount) && selection.Valid() && (!selection.SellingPoints || selection.SellingPointsCount > 0)
}

func accessExecution(exec *ExecutionProvenance, restore *Restoration) *ExecutionProvenance {
	if restore != nil {
		return &restore.Origin
	}
	return exec
}

func (p CopySource) matches(r Record, a Scope) bool {
	return r.ID == p.ProposalID && r.Org == a.Org && r.Owner == a.Actor && r.State == "applied" && r.Content != nil && r.Revision == p.Revision &&
		r.Receipt != nil && r.Receipt.Actor == a.Actor && r.Receipt.ProposalID == p.ProposalID && r.Receipt.Revision == p.Revision && r.Receipt.ProductVersion == p.ProductVersion && r.Receipt.PublicationID == p.PublicationID &&
		r.Execution != nil && r.Restoration == nil && r.Execution.Binding.ContextKind == "own_product" && r.Execution.WorkbenchContextRef.Valid() && r.Execution.SkillVersionRef.Absent() &&
		p.Targets.allowed(r.Content.Selection)
}

// CopyTargets restricts a human edit. It never grants a model permission to
// generate a combination of fields with individual point constraints.
type CopyTargets struct {
	Title       bool  `json:"title,omitempty"`
	Description bool  `json:"description,omitempty"`
	Positions   []int `json:"positions,omitempty"`
}

func (t CopyTargets) Valid() bool {
	if len(t.Positions) == 0 && (t.Positions != nil || !t.Title && !t.Description) {
		return false
	}
	last := 0
	for _, pos := range t.Positions {
		if pos <= last || pos > 10 {
			return false
		}
		last = pos
	}
	return true
}

func (t CopyTargets) allowed(s reviewproposal.ContentSelection) bool {
	if !s.Valid() || !t.Valid() || s.SEOKeywords || t.Title && !s.Title || t.Description && !s.Description || len(t.Positions) > 0 && !s.SellingPoints {
		return false
	}
	return s.SellingPointPosition == 0 || len(t.Positions) == 1 && t.Positions[0] == s.SellingPointPosition
}

func (t CopyTargets) selection(language string, count int) reviewproposal.ContentSelection {
	s := reviewproposal.ContentSelection{TargetLanguage: language, Title: t.Title, Description: t.Description}
	if len(t.Positions) > 0 {
		s.SellingPoints = true
		s.SellingPointsCount = count
		if !s.Title && !s.Description && len(t.Positions) == 1 {
			s.SellingPointPosition = t.Positions[0]
		}
	}
	return s
}

func (t CopyTargets) preserves(base, values []ContentValue) bool {
	if !t.Valid() || len(base) != len(values) {
		return false
	}
	for i, v := range values {
		if base[i].Field != v.Field || base[i].Value == v.Value {
			return false
		}
		if v.Field != "selling_points" {
			continue
		}
		before, err := contentArray(base[i].Value)
		if err != nil || !ValidRevisionPoints(before, len(before)) {
			return false
		}
		after, err := contentArray(v.Value)
		if err != nil || !ValidRevisionPoints(after, len(before)) {
			return false
		}
		changed := 0
		for j, old := range before {
			if old == after[j] {
				continue
			}
			if changed >= len(t.Positions) || t.Positions[changed] != j+1 {
				return false
			}
			changed++
		}
		if changed != len(t.Positions) {
			return false
		}
	}
	return true
}

func (t CopyTargets) restore(parent Record, base []ContentValue) (reviewproposal.ContentSelection, []ContentValue, error) {
	var empty reviewproposal.ContentSelection
	p := parent.Content
	if p == nil || !t.allowed(p.Selection) || len(p.Before) != len(p.After) {
		return empty, nil, ErrConflict
	}
	next := cloneContentValues(base)
	count := 0
	for i, current := range base {
		idx := slices.Index(p.After, current)
		if idx < 0 || p.Before[idx].Field != current.Field {
			return empty, nil, ErrConflict
		}
		old := p.Before[idx]
		if current.Field != "selling_points" {
			next[i] = old
			continue
		}
		points, err := contentArray(current.Value)
		var previous []string
		if err != nil || json.Unmarshal([]byte(old.Value), &previous) != nil {
			return empty, nil, ErrConflict
		}
		count = len(points)
		for _, pos := range t.Positions {
			if pos > count || pos > len(previous) {
				return empty, nil, ErrConflict
			}
			points[pos-1] = previous[pos-1]
		}
		value, err := encodeContentList(points)
		if err != nil {
			return empty, nil, ErrConflict
		}
		next[i].Value = value
	}
	sel := t.selection(p.Selection.TargetLanguage, count)
	if !validContentValues(sel, next, true) || !t.preserves(base, next) {
		return empty, nil, ErrConflict
	}
	return sel, next, nil
}

type pointHeadLocker interface {
	LockCurrentProduct(context.Context, catalog.SnapshotIdentity, string) (catalog.PublishedSnapshot, error)
}

func checkPointHead(ctx context.Context, tx Tx, org string, in CreateInput, pub string) error {
	lock, ok := tx.(pointHeadLocker)
	if !ok {
		return ErrUnavailable
	}
	id := catalog.SnapshotIdentity{TenantID: org, ProductKey: in.ProductKey}
	head, err := lock.LockCurrentProduct(ctx, id, pub)
	if err != nil {
		return err
	}
	if head.Identity != id || head.Version != in.BaseVersion || head.PublicationID != pub {
		return ErrConflict
	}
	return nil
}

// RestoreCopy creates a human-only proposal. An already committed operation
// can still be identified when its publication is no longer current.
func (s *Service) RestoreCopy(ctx context.Context, key string, src CopySource, current bool) (string, error) {
	if !src.valid() || !validID(key) {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	a, err := s.authorize(ctx, true, false)
	if err != nil {
		return "", err
	}
	ctx, err = s.sourceReader.AuthorizeRead(ctx)
	if err != nil {
		return "", mapSourceReadError(err)
	}
	op, err := operation(a, key, "restore_copy", src.ProposalID, src)
	if err != nil {
		return "", err
	}
	view, err := s.store.Run(ctx, op, func(tx Tx) (View, error) {
		parent, err := tx.Load(src.ProposalID)
		if err != nil {
			return View{}, err
		}
		if !src.matches(parent, a) {
			return View{}, ErrConflict
		}
		if err = s.authorizeWorkbench(ctx, parent.Execution); err != nil {
			return View{}, err
		}
		proof, err := s.resolveRecordExecutionPolicy(ctx, parent)
		if err != nil {
			return View{}, err
		}
		if v, found, e := tx.Replay(); e != nil || found {
			if e != nil {
				return View{}, e
			}
			if v.Restoration == nil || !reflect.DeepEqual(v.Restoration.Source, src) || v.Restoration.Origin != *parent.Execution || v.Owner != a.Actor {
				return View{}, ErrConflict
			}
			return v, nil
		}
		if proof.Mode == agent.ModeReadOnly {
			return View{}, ErrForbidden
		}
		if !current {
			return View{}, ErrConflict
		}
		input := CreateInput{ProductKey: parent.Input.ProductKey, BaseVersion: src.ProductVersion}
		if err = checkPointHead(ctx, tx, a.Org, input, src.PublicationID); err != nil {
			return View{}, err
		}
		base, source, err := s.source(ctx, tx.Reader(), tx.SourceReader(), a, input, appliedLookup(tx))
		if err != nil {
			return View{}, err
		}
		if base.PublicationID != src.PublicationID {
			return View{}, ErrConflict
		}
		before, err := snapshotContentValues(base.Snapshot, src.Targets.selection(parent.Content.Selection.TargetLanguage, len(base.Snapshot.SellingPoints)))
		if err != nil {
			return View{}, ErrConflict
		}
		sel, values, err := src.Targets.restore(parent, before)
		if err != nil {
			return View{}, err
		}
		evidence, err := reviewproposal.CanonicalEvidenceID(source)
		if err != nil {
			return View{}, err
		}
		candidate := reviewproposal.Candidate{Changes: contentChanges(values)}
		for i := range candidate.Changes {
			candidate.Changes[i].EvidenceIDs = []string{evidence}
		}
		proposal, err := validateContentProposal(ctx, base.Snapshot, source, sel, candidate)
		if err != nil || !proposal.Validation.Valid {
			return View{}, ErrConflict
		}
		payload, err := contentPayload(base.Snapshot, sel, proposal)
		if err != nil {
			return View{}, err
		}
		child := Record{Org: a.Org, Owner: a.Actor, ID: uuid.NewString(), Input: input, BasePublicationID: src.PublicationID, Policy: reviewproposal.ContentPolicyVersion, State: "pending", Revision: 1, Original: proposal, Content: payload, Restoration: &Restoration{Source: src, Origin: *parent.Execution}}
		if err = tx.Save(child); err != nil {
			return View{}, err
		}
		v := child.View()
		return v, tx.Complete(v)
	})
	if err != nil {
		return "", err
	}
	return view.ID, nil
}

// Authorize against the exact original candidate, never against a human edit.
func restoredOrigin(tx Tx, r Record) (Record, error) {
	if r.Restoration == nil {
		return r, nil
	}
	source := r.Restoration.Source
	parent, err := tx.Load(source.ProposalID)
	if err != nil {
		return Record{}, err
	}
	if !source.matches(parent, Scope{Org: r.Org, Actor: r.Owner}) || r.Restoration.Origin != *parent.Execution {
		return Record{}, ErrConflict
	}
	sel, values, err := source.Targets.restore(parent, r.Content.Before)
	original, e := originalContentValues(r)
	if err != nil || e != nil || sel != r.Content.Selection || !reflect.DeepEqual(original, values) {
		return Record{}, ErrConflict
	}
	return parent, nil
}
