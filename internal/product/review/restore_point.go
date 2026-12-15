package review

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// PointSource identifies an immutable applied Review, never a replacement
// execution. The client can name the source but cannot supply a value.
type PointSource struct {
	ConversationID     string `json:"conversation_id"`
	AssistantMessageID string `json:"assistant_message_id"`
	TaskID             string `json:"task_id"`
	ProposalID         string `json:"proposal_id"`
	Revision           uint64 `json:"revision,string"`
	ProductVersion     uint64 `json:"product_version,string"`
	PublicationID      string `json:"publication_id"`
	Position           int    `json:"position"`
}

type Restoration struct {
	Source PointSource
	Origin ExecutionProvenance
}

func (s PointSource) valid() bool {
	return validID(s.ConversationID) && validID(s.AssistantMessageID) && validID(s.TaskID) && validID(s.ProposalID) && s.Revision > 0 && s.ProductVersion > 0 && ValidKey(s.PublicationID) && s.Position >= 1 && s.Position <= 10
}

func (r *Restoration) valid(id, owner string, in CreateInput, selection reviewproposal.ContentSelection) bool {
	p, e := r.Source, &r.Origin
	return p.valid() && p.ProposalID != id && p.ProductVersion == in.BaseVersion && e.Valid() && e.Scope.ActorID == owner && e.WorkbenchContextRef.Valid() && e.SkillVersionRef.Absent() &&
		e.Binding.ContextKind == "own_product" && e.Binding.TargetPlatform == "product" && e.Binding.ProductKey == in.ProductKey && e.Binding.PublicationID != p.PublicationID &&
		e.ContentSelection.SellingPoints && !e.ContentSelection.SEOKeywords && (e.ContentSelection.SellingPointPosition == 0 || e.ContentSelection.SellingPointPosition == p.Position) &&
		selection.SellingPointsOnly() && selection.SellingPointPosition == p.Position && selection.TargetLanguage == e.ContentSelection.TargetLanguage
}

func accessExecution(exec *ExecutionProvenance, restore *Restoration) *ExecutionProvenance {
	if restore != nil {
		return &restore.Origin
	}
	return exec
}

func (p PointSource) matches(r Record, a Scope) bool {
	return r.ID == p.ProposalID && r.Org == a.Org && r.Owner == a.Actor && r.State == "applied" && r.Content != nil && r.Revision == p.Revision &&
		r.Receipt != nil && r.Receipt.Actor == a.Actor && r.Receipt.ProposalID == p.ProposalID && r.Receipt.Revision == p.Revision && r.Receipt.ProductVersion == p.ProductVersion && r.Receipt.PublicationID == p.PublicationID &&
		r.Execution != nil && r.Restoration == nil && r.Execution.Binding.ContextKind == "own_product" && r.Execution.WorkbenchContextRef.Valid() && r.Execution.SkillVersionRef.Absent() &&
		r.Content.Selection.SellingPoints && !r.Content.Selection.SEOKeywords && (r.Content.Selection.SellingPointPosition == 0 || r.Content.Selection.SellingPointPosition == p.Position)
}

func restoredPoint(parent Record, pos int, base []string) (reviewproposal.ContentSelection, string, error) {
	s := reviewproposal.ContentSelection{TargetLanguage: parent.Content.Selection.TargetLanguage, SellingPoints: true, SellingPointsCount: len(base), SellingPointPosition: pos}
	if !s.Valid() || !ValidRevisionPoints(base, len(base)) {
		return s, "", ErrConflict
	}
	for i, v := range parent.Content.Before {
		if v.Field != "selling_points" {
			continue
		}
		var old, current []string
		if json.Unmarshal([]byte(v.Value), &old) != nil || len(old) < pos || json.Unmarshal([]byte(parent.Content.After[i].Value), &current) != nil || !reflect.DeepEqual(current, base) {
			return s, "", ErrConflict
		}
		current[pos-1] = old[pos-1]
		raw, err := json.Marshal(current)
		if err != nil {
			return s, "", ErrConflict
		}
		value, err := ScopedSellingPoints(s, base, string(raw))
		if err != nil {
			return s, "", ErrConflict
		}
		return s, value, nil
	}
	return s, "", ErrConflict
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

// RestorePoint creates a human-only proposal. An already committed operation
// can still be identified when its publication is no longer current.
func (s *Service) RestorePoint(ctx context.Context, key string, src PointSource, current bool) (string, error) {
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
	op, err := operation(a, key, "restore_point", src.ProposalID, src)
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
			if v.Restoration == nil || v.Restoration.Source != src || v.Restoration.Origin != *parent.Execution || v.Owner != a.Actor {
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
		sel, value, err := restoredPoint(parent, src.Position, base.Snapshot.SellingPoints)
		if err != nil {
			return View{}, err
		}
		evidence, err := reviewproposal.CanonicalEvidenceID(source)
		if err != nil {
			return View{}, err
		}
		candidate := reviewproposal.Candidate{Changes: []reviewproposal.FieldChange{{Field: "selling_points", Value: value, EvidenceIDs: []string{evidence}}}}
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
	var points []string
	if json.Unmarshal([]byte(r.Content.Before[0].Value), &points) != nil {
		return Record{}, ErrConflict
	}
	sel, value, err := restoredPoint(parent, source.Position, points)
	if err != nil || sel != r.Content.Selection || len(r.Original.Changes) != 1 || value != r.Original.Changes[0].Value {
		return Record{}, ErrConflict
	}
	return parent, nil
}
