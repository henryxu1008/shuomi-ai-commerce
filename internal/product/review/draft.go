package review

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

const MaxDraftBytes = 256 << 10

// Identity comes only from the authenticated session. These identifiers
// compare the editor's base with the currently locked Review proposal.
type DraftInput struct {
	Action           string            `json:"action"`
	ProductKey       string            `json:"product_key"`
	BaseVersion      string            `json:"base_version"`
	ExpectedRevision string            `json:"expected_revision"`
	ExpectedState    string            `json:"expected_state"`
	DraftVersion     string            `json:"draft_version,omitempty"`
	MutationID       string            `json:"mutation_id,omitempty"`
	Values           map[string]string `json:"values,omitempty"`
	Scope            string            `json:"scope,omitempty"`
}
type DraftView struct {
	DraftVersion string            `json:"draft_version"`
	MutationID   string            `json:"mutation_id,omitempty"`
	Values       map[string]string `json:"values,omitempty"`
	Scope        string            `json:"scope,omitempty"`
}

// StoredDraft has a single current value per private editor. A clear writes
// an empty value at a new version, so an old device cannot recreate it at 0.
type StoredDraft struct {
	Version    uint64            `json:"-"`
	MutationID string            `json:"-"`
	Binding    string            `json:"binding"`
	Values     map[string]string `json:"values,omitempty"`
	Scope      string            `json:"scope,omitempty"`
}
type draftTx interface {
	LoadDraft(id, member string) (StoredDraft, error)
	SaveDraft(id, member string, next StoredDraft) error
}

func draftNumber(value string, allowZero bool) bool {
	n, err := strconv.ParseUint(value, 10, 63)
	return err == nil && (allowZero || n > 0) && strconv.FormatUint(n, 10) == value
}

func (in DraftInput) validate() error {
	if !ValidKey(in.ProductKey) || !draftNumber(in.ExpectedRevision, false) || !draftNumber(in.BaseVersion, false) || !validState(in.ExpectedState) {
		return ErrInvalid
	}
	switch in.Action {
	case "read":
		if in.MutationID != "" || in.DraftVersion != "" || in.Scope != "" || in.Values != nil {
			return ErrInvalid
		}
		return nil
	case "clear":
		if in.Scope != "" || in.Values != nil {
			return ErrInvalid
		}
	case "save":
		if len(in.Values) == 0 {
			return ErrInvalid
		}
		for _, v := range in.Values {
			if !utf8.ValidString(v) {
				return ErrInvalid
			}
		}
		if raw, err := json.Marshal(in); err != nil || len(raw) > MaxDraftBytes {
			return ErrTooLarge
		}
	default:
		return ErrInvalid
	}
	if !validID(in.MutationID) || !draftNumber(in.DraftVersion, true) {
		return ErrInvalid
	}
	return nil
}

// Edits may include empty strings or incomplete lists. Only the existing
// formal decision path validates the finished copy or changes a Product.
func (r Record) allowsDraft(scope string, values map[string]string) bool {
	if len(values) == 0 {
		return false
	}
	if r.Content == nil {
		_, title := values["title"]
		return r.Policy == "title-review-v1" && scope == "" && len(values) == 1 && title
	}
	selection := r.Content.Selection
	allowed := map[string]bool{}
	if pos := selection.SellingPointPosition; pos != 0 {
		if scope != "point-"+strconv.Itoa(pos) {
			return false
		}
		allowed[scope] = true
	} else if restored := r.Restoration; restored != nil {
		if scope != "all" {
			return false
		}
		targets := restored.Source.Targets
		allowed["title"], allowed["description"] = targets.Title, targets.Description
		for _, pos := range targets.Positions {
			allowed["point-"+strconv.Itoa(pos)] = true
		}
	} else {
		for _, item := range r.Content.After {
			if scope == "all" || scope == item.Field {
				allowed[item.Field] = true
			}
			if item.Field == "selling_points" && !allowed[item.Field] {
				points, err := contentArray(item.Value)
				if err != nil {
					return false
				}
				for i := range points {
					if scope == "point-"+strconv.Itoa(i+1) {
						allowed[scope] = true
						break
					}
				}
			}
		}
	}
	for key := range values {
		if !allowed[key] {
			return false
		}
	}
	return true
}

func (s *Service) Draft(ctx context.Context, id, expectedMember string, in DraftInput) (DraftView, error) {
	return withSourceRenewal(ctx, func(ctx context.Context) (DraftView, error) {
		a, err := s.authorize(ctx, true, false)
		if err != nil {
			return DraftView{}, err
		}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		if !ok || !ValidKey(expectedMember) || identity.EffectiveMemberID != expectedMember || identity.UserID != a.Actor || identity.EffectiveOrganizationID != a.Org {
			return DraftView{}, ErrForbidden
		}
		if !validID(id) {
			return DraftView{}, ErrInvalid
		}
		if err = in.validate(); err != nil {
			return DraftView{}, err
		}
		ctx, err = s.sourceReader.AuthorizeRead(ctx)
		if err != nil {
			return DraftView{}, mapSourceReadError(err)
		}
		gated, release, err := s.changeGate(ctx, a, id)
		if err != nil {
			return DraftView{}, err
		}
		defer release()

		// Reuse the Review transaction and proposal lock. Drafts have no formal
		// operation receipt, decision history entry or publication.
		var result DraftView
		op := Operation{Scope: a, Key: "draft:" + id}
		_, err = s.store.Run(ctx, op, func(tx Tx) (View, error) {
			r, e := s.loadForChange(ctx, tx, a, id, gated, true)
			if e != nil {
				return View{}, e
			}
			if r.Input.ProductKey != in.ProductKey || strconv.FormatUint(r.Input.BaseVersion, 10) != in.BaseVersion ||
				strconv.FormatUint(r.Revision, 10) != in.ExpectedRevision || r.State != in.ExpectedState ||
				(r.State != "pending" && r.State != "accepted") || r.Revision >= 99 {
				return View{}, ErrConflict
			}
			if _, e = s.validatePatch(ctx, tx, &r, a); e != nil {
				return View{}, e
			}
			// A different proposal can supersede this Product while this
			// proposal remains pending at the editor's original revision.
			if e = checkPointHead(ctx, tx, r.Org, r.Input, r.BasePublicationID); e != nil {
				return View{}, e
			}
			store, ok := tx.(draftTx)
			if !ok {
				return View{}, ErrUnavailable
			}
			// Keep a digest, never a second copy of the proposal, origin or evidence.
			roles := slices.Clone(identity.Roles)
			slices.Sort(roles)
			raw, e := json.Marshal([]any{r, a.Actor, identity.EffectiveMemberID, roles})
			if e != nil {
				return View{}, ErrUnavailable
			}
			digest := sha256.Sum256(raw)
			result, e = r.syncDraft(store, identity.EffectiveMemberID, hex.EncodeToString(digest[:]), in)
			return View{}, e
		})
		if err != nil {
			return DraftView{}, err
		}
		return result, nil
	})
}

func (r Record) syncDraft(tx draftTx, member, binding string, in DraftInput) (DraftView, error) {
	current, err := tx.LoadDraft(r.ID, member)
	if err != nil {
		return DraftView{}, err
	}
	if current.Version > 0 && (!validID(current.MutationID) || len(current.Binding) != sha256.Size*2 ||
		current.Values == nil && current.Scope != "" || current.Binding == binding && current.Values != nil && !r.allowsDraft(current.Scope, current.Values)) {
		return DraftView{}, ErrUnavailable
	}
	view := DraftView{DraftVersion: strconv.FormatUint(current.Version, 10)}
	if current.Binding == binding {
		view.MutationID, view.Values, view.Scope = current.MutationID, current.Values, current.Scope
	}
	if in.Action == "read" {
		return view, nil
	}
	if in.MutationID == current.MutationID {
		if current.Binding != binding || in.DraftVersion != strconv.FormatUint(current.Version-1, 10) ||
			in.Scope != current.Scope || !maps.Equal(in.Values, current.Values) {
			return DraftView{}, ErrConflict
		}
		return view, nil
	}
	if view.DraftVersion != in.DraftVersion || current.Version >= math.MaxInt64 {
		return DraftView{}, ErrConflict
	}
	if in.Action == "save" && !r.allowsDraft(in.Scope, in.Values) {
		return DraftView{}, ErrInvalid
	}
	next := StoredDraft{Version: current.Version + 1, MutationID: in.MutationID, Binding: binding, Values: in.Values, Scope: in.Scope}
	if err = tx.SaveDraft(r.ID, member, next); err != nil {
		return DraftView{}, err
	}
	return DraftView{DraftVersion: strconv.FormatUint(next.Version, 10), MutationID: next.MutationID, Values: next.Values, Scope: next.Scope}, nil
}
