package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

type proposalContext struct {
	Card      workstore.OwnDraftCard
	Revision  int64
	Request   string
	Hash      string
	Materials intake.Materials
	Analysis  *aiworkbench.OwnAnalysis `json:",omitempty"`
}

// Both methods use the original Run. Read must verify the original invocation
// proof and is deliberately independent of the dispatch path.
type proposalRunner interface {
	StartProposal(context.Context, proposalContext, [][]byte) error
	ReadProposal(context.Context, proposalContext) (*proposalReceipt, error)
}

type proposalReceipt struct {
	Run        string          `json:"run"`
	Invocation string          `json:"invocation"`
	Digest     string          `json:"digest"`
	Result     intake.Proposal `json:"result"`
}

type chatProposalService struct {
	preflight    func(context.Context, proposalContext, [][]byte) error
	structured   bool
	organization string
	ready        func(context.Context, workstore.OwnDraftCard) bool
	allowSend    func(context.Context, proposalContext) bool
	private      *ChatImageStorage
	read         ownIntakeMediaReader
	runner       proposalRunner
}

type proposalSelection struct {
	Digest string   `json:"digest"`
	Fields []string `json:"fields"`
}
type proposalCommand struct {
	Protocol         string             `json:"protocol,omitempty"`
	Previous         string             `json:"previous,omitempty"`
	Expected         int64              `json:"expected"`
	Kind             string             `json:"kind"`
	Input            *proposalInput     `json:"input,omitempty"`
	Form             json.RawMessage    `json:"form,omitempty"`
	Files            [][]byte           `json:"files,omitempty"`
	RemoveReferences bool               `json:"removeReferences,omitempty"`
	Select           *proposalSelection `json:"select,omitempty"`
	Save             *ownIntakeInput    `json:"save,omitempty"`
	RetryOnce        bool               `json:"retryOnce,omitempty"`
}

var (
	errNoProposal      = errors.New("intake finished without a usable proposal")
	errProposalNotSent = errors.New("intake model was not dispatched")
)

type proposalView struct {
	CanRetryOnce      bool                 `json:"canRetryOnce,omitempty"`
	Retried           bool                 `json:"retried,omitempty"`
	CanReanalyze      bool                 `json:"canReanalyze,omitempty"`
	Reason            string               `json:"reason,omitempty"`
	Reanalyzed        bool                 `json:"reanalyzed,omitempty"`
	Available         bool                 `json:"available"`
	CanAnalyze        bool                 `json:"canAnalyze"`
	Outcome           string               `json:"outcome,omitempty"`
	PhotosPending     bool                 `json:"photosPending,omitempty"`
	ReferencesPending bool                 `json:"referencesPending,omitempty"`
	Revision          int64                `json:"revision"`
	Copy              *proposalWorkingCopy `json:"copy,omitempty"`
	Request           string               `json:"request,omitempty"`
	Proposal          *proposalReceipt     `json:"proposal,omitempty"`
	Adopted           []string             `json:"adopted,omitempty"`
	LastAction        string               `json:"lastAction,omitempty"`
}

func (a *aiWorkbenchApplication) canPropose(ctx context.Context, c workstore.OwnDraftCard) bool {
	svc := a.proposals
	if svc == nil || svc.organization != c.Scope.OrganizationID || svc.runner == nil || svc.ready == nil || svc.read == nil || !svc.private.available() {
		return false
	}
	for _, p := range []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionManage, authz.PermissionWorkbenchAgentUse, authz.PermissionLocalAgentWrite} {
		if _, err := a.scopeIdentity(ctx, c.Scope, p); err != nil {
			return false
		}
	}
	return true
}

func (w proposalWorkingCopy) context(card workstore.OwnDraftCard, d workstore.OwnDraft) proposalContext {
	return proposalContext{card, d.ModelRevision, d.Request, d.ModelHash, w.Input.materials(w.References), d.Analysis}
}

func (w proposalWorkingCopy) modelHash() string {
	data, _ := json.Marshal(struct {
		Input proposalInput
		Refs  []aiworkbench.ChatImage
	}{w.Input, w.References.Images})
	return intakeDigest(data)
}

func draftCopy(d workstore.OwnDraft) (proposalWorkingCopy, error) {
	var w proposalWorkingCopy
	if d.Revision != 0 && (json.Unmarshal([]byte(d.Data), &w) != nil || !w.matches(d)) {
		return w, aiworkbench.ErrUnavailable
	}
	return w, nil
}

func (a *aiWorkbenchApplication) projectProposal(ctx context.Context, c workstore.OwnDraftCard) (*proposalView, error) {
	d, err := a.store.OwnDraft(ctx, c)
	if err != nil {
		return nil, err
	}
	return a.projectRevision(ctx, c, d)
}
func (a *aiWorkbenchApplication) projectRevision(ctx context.Context, c workstore.OwnDraftCard, d workstore.OwnDraft) (*proposalView, error) {
	view := &proposalView{Available: a.proposals.ready(ctx, c), Revision: d.Revision, LastAction: d.Key, Request: d.Request}
	if d.Revision == 0 {
		return view, nil
	}
	w, err := draftCopy(d)
	if err != nil {
		return nil, err
	}
	view.Copy = &w
	context := w.context(c, d)
	if a.proposals.structured && d.Request == "" {
		context = context.forAnalysis(confirmedFailure{})
	}
	view.CanAnalyze = view.Available && d.Request == "" && a.proposals.allowSend(ctx, context)
	view.Retried = d.Analysis != nil && d.Analysis.ManualRetry
	view.Reanalyzed = d.Analysis != nil && d.Analysis.Previous != "" && !view.Retried
	if err = a.proposalPhotos(ctx, w.Input); err != nil {
		if errors.Is(err, aiworkbench.ErrUnavailable) {
			view.PhotosPending = true
			return view, nil
		}
		return nil, err
	}
	if _, err = w.References.bytes(ctx, a.proposals.private, c); err != nil {
		view.ReferencesPending = true
		return view, nil
	}
	if d.Request != "" {
		result, err := a.proposals.runner.ReadProposal(ctx, w.context(c, d))
		if err != nil || result == nil {
			switch {
			case errors.Is(err, errNoProposal):
				view.Outcome = "invalid"
				var rejected proposalRejection
				if errors.As(err, &rejected) {
					view.Reason = rejected.hint
				}
				var failure confirmedFailure
				if a.proposals.structured && !view.Retried && errors.As(err, &failure) && view.Available && a.proposals.allowSend(ctx, context.forAnalysis(failure)) {
					latest, e := a.store.OwnDraft(ctx, c)
					frozen, ferr := a.store.ReadOwnIntake(ctx, c.Scope, c.Conversation, c.Message, c.Member)
					if e == nil && latest.Revision == d.Revision && latest.Request == d.Request && ferr == nil && frozen == nil {
						view.CanReanalyze = d.Analysis == nil
						view.CanRetryOnce = d.Analysis != nil
					}
				}
			case errors.Is(err, errProposalNotSent):
				view.Outcome = "not_sent"
			}
			return view, nil
		}
		view.Proposal = result
		if d.Kind == "adopt" {
			var info adoptionProof
			if json.Unmarshal([]byte(d.Receipt), &info) != nil || info.Run != result.Run || info.Invocation != result.Invocation || info.Selection.Digest != result.Digest {
				return nil, aiworkbench.ErrUnavailable
			}
			view.Adopted = info.Selection.Fields
		}
	}
	return view, nil
}

type adoptionProof struct {
	Run, Invocation string
	Selection       proposalSelection
}

func adoptionReceipt(s *proposalSelection, result *proposalReceipt) (string, error) {
	if result == nil || s == nil || s.Digest != result.Digest || result.Run == "" || result.Invocation == "" || len(s.Fields) == 0 {
		return "", aiworkbench.ErrIdempotencyConflict
	}
	p := result.Result
	allowed := map[string]bool{"title": p.Title != nil, "brand": p.Brand != nil, "description": p.Description != nil, "photos": len(p.Photos) > 0, "variants": len(p.Variants) > 0}
	for name := range p.Attributes {
		allowed["attribute:"+name] = true
	}
	for i, v := range p.Variants {
		suffix := ":" + strconv.Itoa(i+1)
		allowed["price"+suffix] = v.PriceSuggestion != nil && v.PriceSuggestion.Currency != ""
		allowed["sku"+suffix] = v.SKU != ""
		allowed["stock"+suffix] = v.StockSuggestion != nil
	}
	for _, field := range s.Fields {
		if !allowed[field] {
			return "", aiworkbench.ErrInvalid
		}
		delete(allowed, field)
	}
	raw, err := json.Marshal(adoptionProof{result.Run, result.Invocation, *s})
	return string(raw), err
}

// A competing tab may see the winner, never an acknowledgement of
// its own key. Only project a claim with the identical parent and command.
func (a *aiWorkbenchApplication) readWinningRetry(ctx context.Context, card workstore.OwnDraftCard, in proposalCommand, digest string, d workstore.OwnDraft) (ownIntakeView, error) {
	if !in.RetryOnce || in.Kind != "claim" || d.Kind != "claim" || d.Expected != in.Expected || d.CommandHash != digest || d.Analysis == nil || !d.Analysis.ManualRetry || d.Analysis.Previous != in.Previous {
		return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
	}
	v, err := a.projectRevision(ctx, card, d)
	return ownIntakeView{State: "editing", MessageID: card.Message, Draft: v}, err
}

func (a *aiWorkbenchApplication) writeProposal(c *gin.Context, ctx context.Context, card workstore.OwnDraftCard) (ownIntakeView, error) {
	var in proposalCommand
	key, err := workbenchKey(c)
	if err != nil || !a.canPropose(ctx, card) || workbenchJSONLimit(c, &in, 4<<20) != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	d, err := a.store.OwnDraft(ctx, card)
	if err != nil {
		return ownIntakeView{}, err
	}
	frozen, err := a.store.ReadOwnIntake(ctx, card.Scope, card.Conversation, card.Message, card.Member)
	if err != nil || frozen != nil {
		return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
	}
	payload, _ := json.Marshal(in)
	digest := intakeDigest(payload)
	original, e := a.store.OwnDraftByKey(ctx, card, key)
	if e != nil {
		return ownIntakeView{}, e
	}
	if original.Revision > 0 {
		if original.CommandHash != digest {
			return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
		}
		if len(in.Files) > 0 {
			old, e := draftCopy(d)
			if e != nil {
				return ownIntakeView{}, e
			}
			if _, e = old.References.bytes(ctx, a.proposals.private, card); e != nil && old.References.Key == key {
				if _, e = storeReferences(ctx, a.proposals.private, card, key, in.Files); e != nil {
					return ownIntakeView{}, e
				}
			}
		}
		v, e := a.projectRevision(ctx, card, original)
		return ownIntakeView{State: "editing", MessageID: card.Message, Draft: v}, e
	}
	if d.Revision != in.Expected {
		return a.readWinningRetry(ctx, card, in, digest, d)
	}
	w, err := draftCopy(d)
	if err != nil {
		return ownIntakeView{}, err
	}
	act := workstore.OwnDraftAction{CommandHash: digest, Key: key, Expected: d.Revision, Kind: in.Kind}
	if (in.Select != nil) != (in.Kind == "adopt") || (len(in.Files) != 0 || in.RemoveReferences) != (in.Kind == "reference") || in.Save != nil && in.Kind != "edit" {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	var group [][]byte
	if in.Kind != "claim" && (in.Protocol != "" || in.Previous != "" || in.RetryOnce) {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	switch in.Kind {
	case "claim":
		if in.Input != nil || in.Form != nil || d.Revision == 0 {
			return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
		}
		approved, e := a.authorizeProposal(ctx, in, w.context(card, d))
		if e != nil {
			return ownIntakeView{}, e
		}
		if approved.Analysis != nil {
			act.Receipt = approved.Analysis.Receipt()
			act.ModelHash = approved.Hash
		}
		group, err = a.proposalBytes(ctx, card, w)
		if err != nil {
			return ownIntakeView{}, err
		}
		if a.proposals.preflight != nil {
			approved.Request = key
			if err = a.proposals.preflight(ctx, approved, group); err != nil {
				return ownIntakeView{}, err
			}
		}
	case "edit", "reference", "adopt":
		if in.Input == nil || len(in.Form) == 0 || in.Form[0] != '{' || len(in.Form) > 96<<10 || !in.Input.materials(intakeReferences{}).Valid() {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		// Until the original upload is confirmed, replacement under a new
		// key cannot assume that the previous capacity write did not happen.
		if !in.RemoveReferences && len(w.References.Images) > 0 {
			if _, e := w.References.bytes(ctx, a.proposals.private, card); e != nil {
				if in.Kind == "reference" {
					return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
				}
				return ownIntakeView{}, e
			}
		}
		if err = a.proposalPhotos(ctx, *in.Input); err != nil {
			return ownIntakeView{}, err
		}
		prior := w
		form, e := readProposalForm(in.Form, *in.Input)
		if e != nil || in.Input.Photos == nil {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		w.Input, w.Form = *in.Input, in.Form
		if in.Kind == "reference" {
			if in.RemoveReferences {
				if len(in.Files) != 0 {
					return ownIntakeView{}, aiworkbench.ErrInvalid
				}
				w.References = intakeReferences{}
			} else {
				images, e := inspectChatImages(in.Files)
				if e != nil || !w.Input.materials(intakeReferences{Images: images}).Valid() {
					return ownIntakeView{}, aiworkbench.ErrInvalid
				}
				w.References = intakeReferences{Key: key, Images: images}
			}
		}
		if in.Kind == "adopt" {
			if d.Request == "" || !w.matches(d) {
				return ownIntakeView{}, aiworkbench.ErrIdempotencyConflict
			}
			if _, err = a.proposalBytes(ctx, card, w); err != nil {
				return ownIntakeView{}, err
			}
			result, e := a.proposals.runner.ReadProposal(ctx, w.context(card, d))
			if e != nil {
				return ownIntakeView{}, e
			}
			act.Receipt, err = adoptionReceipt(in.Select, result)
			before, e := readProposalForm(prior.Form, prior.Input)
			if err == nil && (e != nil || !before.accepts(form, w.Input, result.Result, in.Select.Fields)) {
				return ownIntakeView{}, aiworkbench.ErrInvalid
			}
			if err != nil {
				return ownIntakeView{}, err
			}
		}
		if in.Save != nil {
			item := in.Save
			if item.DraftRevision != 0 {
				return ownIntakeView{}, aiworkbench.ErrInvalid
			}
			for _, p := range item.Images {
				if !slices.Contains(w.Input.Photos, p) {
					return ownIntakeView{}, aiworkbench.ErrInvalid
				}
			}
			cmd, e := collectionhttp.ParseMutation(item.Command)
			if e != nil || !form.confirms(cmd.Product) {
				return ownIntakeView{}, aiworkbench.ErrInvalid
			}
			act.SaveHash, err = a.ownIntake.PrepareOwnIntake(ctx, key, cmd, item.Images)
			if err != nil {
				return ownIntakeView{}, err
			}
		}
	default:
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	if !w.Input.materials(w.References).Valid() {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(w)
	if err != nil || len(raw) > 144<<10 {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	if act.ModelHash == "" {
		act.ModelHash = w.modelHash()
	}
	act.Data = string(raw)
	next, won, err := a.store.AppendOwnDraft(ctx, card, act)
	if in.RetryOnce && errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
		if latest, e := a.store.OwnDraft(ctx, card); e == nil {
			return a.readWinningRetry(ctx, card, in, digest, latest)
		}
	}
	if err != nil {
		return ownIntakeView{}, err
	}
	// Only the winning, fully validated reference can reserve private storage.
	if won && len(in.Files) > 0 {
		if _, err = storeReferences(ctx, a.proposals.private, card, key, in.Files); err != nil {
			return ownIntakeView{}, err
		}
	}
	if won && in.Kind == "claim" {
		if !a.canPropose(ctx, card) {
			return ownIntakeView{}, aiworkbench.ErrNotFound
		}
		// The original invocation and request are authoritative on any error.
		// Dispatch is never attempted from a read or a duplicate claim.
		if err = a.proposals.runner.StartProposal(ctx, w.context(card, next), group); err != nil {
			return ownIntakeView{}, err
		}
	}
	v, err := a.projectRevision(ctx, card, next)
	return ownIntakeView{State: "editing", MessageID: card.Message, Draft: v}, err
}
