package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/commercegoal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

func (a *aiWorkbenchApplication) canConfirmNativeOwn(ctx context.Context, scope aiworkbench.Scope, member string) bool {
	for _, permission := range []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionRead, authz.PermissionWorkbenchCollectionManage} {
		checked, err := a.scopeIdentity(ctx, scope, permission)
		if err != nil {
			return false
		}
		id, ok := authidentity.AuthenticatedIdentityFromContext(checked)
		if !ok || id.EffectiveMemberID != member {
			return false
		}
		ctx = checked
	}
	return true
}

// Reconstruct only the original native run, never send to a model or adopt
// any market observation. The original completed command binds its profile,
// member, prompt, scope and the matching assistant placeholder.
func (a *aiWorkbenchApplication) nativeOwnDraft(ctx context.Context, origin aiworkbench.PlanningCommand, notes string) (intake.Candidate, string, bool) {
	if a.nativeOwnIntake == nil || a.commerceGoals == nil || origin.FrozenScope == nil || origin.FrozenScope.Scope.Kind != "general" || origin.FrozenScope.Scope.TrialQuoteOnly || origin.WorkScope.CommerceGoalRouteRevision == "" || origin.State != aiworkbench.PlanningComplete {
		return intake.Candidate{}, "", false
	}
	p, ok := aiworkbench.DecodeCommerceGoalProfile(origin.ModelProfile)
	if !ok || !p.TextOnly || !p.Model.CountedCommerceAction() || p.Model.OutputSchemaVersion != ai.CommerceDecisionSchemaV2 {
		return intake.Candidate{}, "", false
	}
	project, ok := goalProject(origin.FrozenScope, p)
	if !ok {
		return intake.Candidate{}, "", false
	}
	b, e := agent.NewMessageGoalBinding(origin.ConversationID, origin.UserMessageID, origin.MemberID, project)
	if e != nil {
		return intake.Candidate{}, "", false
	}
	owner := agent.Scope{OrganizationID: origin.Scope.OrganizationID, ActorID: origin.Scope.ActorID}
	run, found, e := a.commerceGoals.store.Lookup(ctx, owner, b, origin.UserMessageID)
	expected := commercegoal.Request(origin.UserMessageID, b, notes, p.Limits, p.Model)
	if e != nil || !found || run.State.Scope != owner || run.State.Request != expected {
		return intake.Candidate{}, "", false
	}
	draft, ok := commercegoal.OwnPreparation(p, run)
	return draft, run.State.RunID, ok
}

func (a *aiWorkbenchApplication) nativeOwnView(ctx context.Context, origin aiworkbench.PlanningCommand, runID string, draft intake.Candidate) (ownIntakeView, error) {
	fresh, err := a.scopeIdentity(ctx, origin.Scope, authz.PermissionWorkbenchCollectionRead)
	if err != nil {
		return ownIntakeView{}, err
	}
	record, err := a.store.ReadNativeOwnIntake(fresh, origin)
	if err != nil {
		return ownIntakeView{}, err
	}
	if record != nil {
		operation, err := workstore.NativeOwnOperationRecord(origin, runID, *record)
		if err != nil {
			return ownIntakeView{}, err
		}
		record = &operation
	}
	view, err := projectOwnIntakeProof(origin.AssistantMessageID, record, func(r workstore.OwnIntakeRecord) (collection.OwnCreateProof, error) {
		command, _, e := ownIntakeCommand(r)
		if e != nil {
			return collection.OwnCreateProof{}, e
		}
		return a.nativeOwnIntake.ReadCurrentOwnCreateProof(fresh, r.Key, command)
	})
	if err == nil && record == nil {
		view.Preparation = &draft
	}
	if view.State == "pending" {
		// Native recovery is read-only: do not offer the legacy continue action.
		// An absent ACK is not evidence that a second mutation is safe.
		view.Key = ""
		view.State = "native_pending"
	}
	return view, err
}

// Every suggested row receives a decision. Null explicitly removes a row;
// a source ID binds that original row to exactly one final edited variant.
// Additional final variants are user-added rows, never generated combinations.
type nativeOwnRowDecision struct {
	Index    *int            `json:"index"`
	SourceID json.RawMessage `json:"sourceId"`
}
type nativeOwnConfirmationInput struct {
	Command       json.RawMessage             `json:"command"`
	Images        []collection.OwnIntakeImage `json:"images"`
	SuggestedRows []nativeOwnRowDecision      `json:"suggestedRows"`
}

func normalizeNativeOwnRows(original int, variants []collection.OwnVariant, decisions []nativeOwnRowDecision) ([]nativeOwnRowDecision, bool) {
	if decisions == nil || len(decisions) != original {
		return nil, false
	}
	byID := map[string]bool{}
	for _, v := range variants {
		byID[v.SourceID] = true
	}
	seen := map[int]bool{}
	normalized := make([]nativeOwnRowDecision, original)
	for _, d := range decisions {
		if d.Index == nil || *d.Index < 0 || *d.Index >= original || seen[*d.Index] || len(d.SourceID) == 0 {
			return nil, false
		}
		i := *d.Index
		seen[i] = true
		var canonical json.RawMessage
		if strings.TrimSpace(string(d.SourceID)) == "null" {
			canonical = json.RawMessage("null")
		} else {
			var id string
			if json.Unmarshal(d.SourceID, &id) != nil || id == "" || !byID[id] {
				return nil, false
			}
			delete(byID, id)
			canonical, _ = json.Marshal(id)
		}
		normalized[i] = nativeOwnRowDecision{Index: &i, SourceID: canonical}
	}
	return normalized, true
}

func (a *aiWorkbenchApplication) serveNativeOwnIntake(c *gin.Context, ctx context.Context, origin aiworkbench.PlanningCommand, notes string, conv aiworkbench.Conversation, action string) {
	unavailable := func() { writeAIWorkbenchError(c, aiworkbench.ErrNotFound) }
	if origin.FrozenScope == nil || conv.Archived || conv.BusinessScope == nil || origin.FrozenScope.Scope != *conv.BusinessScope ||
		a.scopes.reader.Check(ctx, *origin.FrozenScope, origin.MemberID, action != "own-intake-read") != nil ||
		(action != "own-intake-read" && action != "own-intake-save") {
		unavailable()
		return
	}
	draft, runID, ok := a.nativeOwnDraft(ctx, origin, notes)
	if !ok {
		unavailable()
		return
	}
	if action == "own-intake-read" {
		view, err := a.nativeOwnView(ctx, origin, runID, draft)
		if err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
		workbenchReply(c, http.StatusOK, view)
		return
	}
	if !a.canConfirmNativeOwn(ctx, origin.Scope, origin.MemberID) {
		unavailable()
		return
	}
	rejectInput := func() {
		prior, err := a.store.ReadNativeOwnIntake(ctx, origin)
		if err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
		if prior != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		}
		workbenchReply(c, http.StatusBadRequest, gin.H{"code": "INVALID_REQUEST", "commandAccepted": false})
	}
	key, err := workbenchKey(c)
	var input nativeOwnConfirmationInput
	if err != nil || workbenchJSONLimit(c, &input, workstore.MaxOwnIntakeBytes) != nil || len(input.Images) != 0 {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	cmd, err := collectionhttp.ParseMutation(input.Command)
	if err != nil || cmd.Product == nil {
		rejectInput()
		return
	}
	decisions, ok := normalizeNativeOwnRows(len(draft.Rows), cmd.Product.Variants, input.SuggestedRows)
	if !ok {
		rejectInput()
		return
	}
	input.SuggestedRows = decisions
	digest, err := a.nativeOwnIntake.PrepareOwnTextIntake(ctx, key, cmd)
	if err != nil {
		if errors.Is(err, collection.ErrInvalid) {
			rejectInput()
		} else {
			writeAIWorkbenchError(c, messageListingError(err))
		}
		return
	}
	input.Command, err = json.Marshal(cmd)
	if err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	raw, err := json.Marshal(input)
	if err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	record, first, err := a.store.FreezeNativeOwnIntake(ctx, origin, runID, workstore.OwnIntakeRecord{Key: key, InputHash: digest, Input: string(raw)}, func(check context.Context) bool {
		current, currentRun, ok := a.nativeOwnDraft(check, origin, notes)
		return ok && currentRun == runID && reflect.DeepEqual(current, draft) && a.canConfirmNativeOwn(check, origin.Scope, origin.MemberID) && a.scopes.reader.Check(check, *origin.FrozenScope, origin.MemberID, true) == nil
	})
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	if first {
		// Only the successful first insert authorizes one attempt. All later
		// requests, including lost ACKs, only read the original create proof.
		operation, err := workstore.NativeOwnOperationRecord(origin, runID, record)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		frozen, images, err := ownIntakeCommand(operation)
		if err != nil || len(images) != 0 {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		hash, err := a.nativeOwnIntake.PrepareOwnTextIntake(ctx, operation.Key, frozen)
		if err != nil || hash != record.InputHash {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		if !a.canConfirmNativeOwn(ctx, origin.Scope, origin.MemberID) {
			unavailable()
			return
		}
		if _, err = a.nativeOwnIntake.Mutate(ctx, operation.Key, frozen); err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
	}
	view, err := a.nativeOwnView(ctx, origin, runID, draft)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	workbenchReply(c, http.StatusOK, view)
}
