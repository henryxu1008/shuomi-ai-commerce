package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
)

var errOwnIntakeInputRejected = errors.New("workbench own product input rejected before save")

type ownIntakeInput struct {
	DraftRevision int64                       `json:"draftRevision,omitempty"`
	Command       json.RawMessage             `json:"command"`
	Images        []collection.OwnIntakeImage `json:"images"`
}

type ownIntakeView struct {
	Draft     *proposalView `json:"draft,omitempty"`
	State     string        `json:"state"`
	MessageID string        `json:"messageId"`
	Key       string        `json:"key,omitempty"`
	ItemID    string        `json:"itemId,omitempty"`
	Title     string        `json:"title,omitempty"`
}

func (a *aiWorkbenchApplication) ownProductIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	if a.ownIntake == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	conversationID, message := c.Param("conversation_id"), c.Param("message_id")
	if !acquisitionHTTPUUID(conversationID) || action != "own-intake-open" && !acquisitionHTTPUUID(message) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	permission := authz.PermissionWorkbenchCollectionManage
	if action == "own-intake-read" {
		permission = authz.PermissionWorkbenchCollectionRead
	}
	ctx, err := a.scopeIdentity(ctx, scope, permission)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	members := c.Request.Header.Values("X-Expected-Member-ID")
	if len(members) != 1 || identity.EffectiveMemberID == "" || members[0] != identity.EffectiveMemberID {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	conversation, err := a.store.Get(ctx, scope, conversationID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, allowed := a.authorizedConversation(ctx, scope, conversation); !allowed || !messageListingConversation(conversation) ||
		conversation.BusinessScope.TrialQuoteOnly {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action != "own-intake-read" && conversation.Archived {
		writeAIWorkbenchError(c, aiworkbench.ErrConversationArchived)
		return
	}
	view, err := a.runOwnIntake(c, ctx, scope, conversationID, message, identity.EffectiveMemberID, action)
	if errors.Is(err, errOwnIntakeInputRejected) {
		workbenchReply(c, http.StatusBadRequest, gin.H{"code": "INVALID_REQUEST", "commandAccepted": false})
		return
	}
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	workbenchReply(c, http.StatusOK, view)
}

func (a *aiWorkbenchApplication) runOwnIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, message, member, action string) (ownIntakeView, error) {
	switch action {
	case "own-intake-open":
		id, err := workbenchKey(c)
		if err != nil || workbenchEmptyBody(c) != nil {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		if err := a.store.OpenOwnIntake(ctx, scope, conversation, id); err != nil {
			return ownIntakeView{}, err
		}
		return ownIntakeView{State: "editing", MessageID: id}, nil
	case "own-intake-proposal":
		return a.writeProposal(c, ctx, workstore.OwnDraftCard{Scope: scope, Member: member, Conversation: conversation, Message: message})
	case "own-intake-save":
		return a.freezeAndSaveOwnIntake(c, ctx, scope, conversation, message, member)
	case "own-intake-continue":
		key, err := workbenchKey(c)
		if err != nil || workbenchEmptyBody(c) != nil {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
		if err != nil {
			return ownIntakeView{}, err
		}
		if record == nil || record.Key != key {
			return ownIntakeView{}, aiworkbench.ErrNotFound
		}
		prior, err := a.projectOwnIntake(ctx, message, record)
		if err != nil || prior.State != "pending" {
			return prior, err
		}
		return a.executeOwnIntake(ctx, message, *record)
	default:
		record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
		if err != nil {
			return ownIntakeView{}, err
		}
		view, err := a.projectOwnIntake(ctx, message, record)
		card := workstore.OwnDraftCard{Scope: scope, Member: member, Conversation: conversation, Message: message}
		if err == nil && record == nil {
			if a.canPropose(ctx, card) {
				view.Draft, err = a.projectProposal(ctx, card)
			} else if existing, e := a.store.HasOwnDraft(ctx, card); e != nil || existing {
				if e != nil {
					return ownIntakeView{}, e
				}
				view.State = "draft_unavailable"
			}
		}
		return view, err
	}
}

func (a *aiWorkbenchApplication) freezeAndSaveOwnIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) (ownIntakeView, error) {
	key, err := workbenchKey(c)
	var input ownIntakeInput
	if err != nil || workbenchJSONLimit(c, &input, workstore.MaxOwnIntakeBytes) != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	command, err := collectionhttp.ParseMutation(input.Command)
	if err != nil {
		return ownIntakeView{}, a.ownIntakeInputError(ctx, scope, conversation, message, member, err)
	}
	digest, err := a.ownIntake.PrepareOwnIntake(ctx, key, command, input.Images)
	if err != nil {
		return ownIntakeView{}, a.ownIntakeInputError(ctx, scope, conversation, message, member, err)
	}
	input.Command, err = json.Marshal(command)
	if err != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	record, first, err := a.store.FreezeOwnIntakeRevision(ctx, scope, conversation, message, member,
		workstore.OwnIntakeRecord{Key: key, InputHash: digest, Input: string(raw)}, input.DraftRevision)
	if err != nil {
		return ownIntakeView{}, err
	}
	if !first {
		return a.projectOwnIntake(ctx, message, &record)
	}
	return a.executeOwnIntake(ctx, message, record)
}

// An invalid submission leaves editing available only while no confirmation for
// this message already exists. A later valid submission still has to win FreezeOwnIntake.
func (a *aiWorkbenchApplication) ownIntakeInputError(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, cause error) error {
	if !errors.Is(cause, collection.ErrInvalid) {
		return cause
	}
	record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
	if err != nil {
		return err
	}
	if record == nil {
		return errOwnIntakeInputRejected
	}
	return cause
}

func ownIntakeCommand(record workstore.OwnIntakeRecord) (collection.Mutation, []collection.OwnIntakeImage, error) {
	var input ownIntakeInput
	if json.Unmarshal([]byte(record.Input), &input) != nil {
		return collection.Mutation{}, nil, aiworkbench.ErrUnavailable
	}
	command, err := collectionhttp.ParseMutation(input.Command)
	if err != nil || collection.Digest(command) != record.InputHash {
		return collection.Mutation{}, nil, aiworkbench.ErrUnavailable
	}
	return command, input.Images, nil
}

func (a *aiWorkbenchApplication) executeOwnIntake(ctx context.Context, message string, record workstore.OwnIntakeRecord) (ownIntakeView, error) {
	command, images, err := ownIntakeCommand(record)
	if err != nil {
		return ownIntakeView{}, err
	}
	digest, err := a.ownIntake.PrepareOwnIntake(ctx, record.Key, command, images)
	if err != nil {
		return ownIntakeView{}, err
	}
	if digest != record.InputHash {
		return ownIntakeView{}, aiworkbench.ErrUnavailable
	}
	if _, err := a.ownIntake.Mutate(ctx, record.Key, command); err != nil {
		return ownIntakeView{}, err
	}
	return a.projectOwnIntake(ctx, message, &record)
}

func (a *aiWorkbenchApplication) projectOwnIntake(ctx context.Context, message string, record *workstore.OwnIntakeRecord) (ownIntakeView, error) {
	view := ownIntakeView{State: "editing", MessageID: message}
	if record == nil {
		return view, nil
	}
	view.State, view.Key = "pending", record.Key
	proof, err := a.readOwnIntakeProof(ctx, *record)
	if errors.Is(err, collection.ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return ownIntakeView{}, err
	}
	if proof.Item == nil {
		view.State, view.Key = "recheck", ""
		return view, nil
	}
	view.State, view.Key, view.ItemID, view.Title = "saved", "", proof.Item.ID, proof.Item.Title
	return view, nil
}

func (a *aiWorkbenchApplication) readOwnIntakeProof(ctx context.Context, record workstore.OwnIntakeRecord) (collection.OwnCreateProof, error) {
	command, _, err := ownIntakeCommand(record)
	if err != nil {
		return collection.OwnCreateProof{}, err
	}
	return a.ownIntake.ReadOwnCreateProof(ctx, record.Key, command)
}
