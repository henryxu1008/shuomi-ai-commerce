package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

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
	for _, permission := range []string{authz.PermissionWorkbenchCollectionRead, authz.PermissionWorkbenchCollectionManage} {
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
func (a *aiWorkbenchApplication) nativeOwnDraft(ctx context.Context, origin aiworkbench.PlanningCommand, notes string) (intake.Candidate, bool) {
	if a.nativeOwnIntake == nil || a.commerceGoals == nil || origin.FrozenScope == nil || origin.FrozenScope.Scope.Kind != "general" || origin.FrozenScope.Scope.TrialQuoteOnly || origin.WorkScope.CommerceGoalRouteRevision == "" || origin.State != aiworkbench.PlanningComplete {
		return intake.Candidate{}, false
	}
	p, ok := aiworkbench.DecodeCommerceGoalProfile(origin.ModelProfile)
	if !ok || !p.TextOnly || !p.Model.CountedCommerceAction() || p.Model.OutputSchemaVersion != ai.CommerceDecisionSchemaV2 {
		return intake.Candidate{}, false
	}
	project, ok := goalProject(origin.FrozenScope, p)
	if !ok {
		return intake.Candidate{}, false
	}
	b, e := agent.NewMessageGoalBinding(origin.ConversationID, origin.UserMessageID, origin.MemberID, project)
	if e != nil {
		return intake.Candidate{}, false
	}
	owner := agent.Scope{OrganizationID: origin.Scope.OrganizationID, ActorID: origin.Scope.ActorID}
	run, found, e := a.commerceGoals.store.Lookup(ctx, owner, b, origin.UserMessageID)
	expected := commercegoal.Request(origin.UserMessageID, b, notes, p.Limits, p.Model.OutputSchemaVersion)
	if e != nil || !found || run.State.Scope != owner || run.State.Request != expected {
		return intake.Candidate{}, false
	}
	return commercegoal.OwnPreparation(p, run)
}

func (a *aiWorkbenchApplication) nativeOwnView(ctx context.Context, origin aiworkbench.PlanningCommand, draft intake.Candidate) (ownIntakeView, error) {
	fresh, err := a.scopeIdentity(ctx, origin.Scope, authz.PermissionWorkbenchCollectionRead)
	if err != nil {
		return ownIntakeView{}, err
	}
	record, err := a.store.ReadNativeOwnIntake(fresh, origin)
	if err != nil {
		return ownIntakeView{}, err
	}
	view, err := projectOwnIntakeWithOwner(fresh, a.nativeOwnIntake, origin.AssistantMessageID, record)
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

func (a *aiWorkbenchApplication) serveNativeOwnIntake(c *gin.Context, ctx context.Context, origin aiworkbench.PlanningCommand, notes string, conv aiworkbench.Conversation, action string) {
	unavailable := func() { writeAIWorkbenchError(c, aiworkbench.ErrNotFound) }
	if origin.FrozenScope == nil || conv.Archived || conv.BusinessScope == nil || origin.FrozenScope.Scope != *conv.BusinessScope ||
		a.scopes.reader.Check(ctx, *origin.FrozenScope, origin.MemberID, action != "own-intake-read") != nil ||
		(action != "own-intake-read" && action != "own-intake-save") {
		unavailable()
		return
	}
	draft, ok := a.nativeOwnDraft(ctx, origin, notes)
	if !ok {
		unavailable()
		return
	}
	if action == "own-intake-read" {
		view, err := a.nativeOwnView(ctx, origin, draft)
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
	var input ownIntakeInput
	if err != nil || workbenchJSONLimit(c, &input, workstore.MaxOwnIntakeBytes) != nil || input.DraftRevision != 0 || len(input.Images) != 0 {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	cmd, err := collectionhttp.ParseMutation(input.Command)
	if err != nil || cmd.Product == nil || (len(draft.Rows) == 1 && len(cmd.Product.Variants) != 1) {
		rejectInput()
		return
	}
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
	record, first, err := a.store.FreezeNativeOwnIntake(ctx, origin, workstore.OwnIntakeRecord{Key: key, InputHash: digest, Input: string(raw)}, func(check context.Context) bool {
		current, ok := a.nativeOwnDraft(check, origin, notes)
		return ok && reflect.DeepEqual(current, draft) && a.canConfirmNativeOwn(check, origin.Scope, origin.MemberID) && a.scopes.reader.Check(check, *origin.FrozenScope, origin.MemberID, true) == nil
	})
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	if first {
		// Only the successful first insert authorizes one attempt. All later
		// requests, including lost ACKs, only read the original create proof.
		frozen, images, err := ownIntakeCommand(record)
		if err != nil || len(images) != 0 {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		hash, err := a.nativeOwnIntake.PrepareOwnTextIntake(ctx, record.Key, frozen)
		if err != nil || hash != record.InputHash {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		if _, err = a.nativeOwnIntake.Mutate(ctx, record.Key, frozen); err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
	}
	view, err := a.nativeOwnView(ctx, origin, draft)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	workbenchReply(c, http.StatusOK, view)
}
