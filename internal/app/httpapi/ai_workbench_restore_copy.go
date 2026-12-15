package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

type restoreCopyBody struct {
	ConversationID     string                     `json:"conversationId"`
	AssistantMessageID string                     `json:"assistantMessageId"`
	ReviewID           string                     `json:"reviewId"`
	Revision           string                     `json:"revision"`
	ProductVersion     string                     `json:"productVersion"`
	PublicationID      string                     `json:"publicationId"`
	Targets            map[string]json.RawMessage `json:"targets"`
}

// Reject explicit false, empty lists and nulls. Omitted items are kept.
func (b restoreCopyBody) selection() (review.CopyTargets, bool) {
	var t review.CopyTargets
	for key, value := range b.Targets {
		switch key {
		case "title", "description":
			var yes bool
			if json.Unmarshal(value, &yes) != nil || !yes {
				return t, false
			}
			if key == "title" {
				t.Title = true
			} else {
				t.Description = true
			}
		case "positions":
			if json.Unmarshal(value, &t.Positions) != nil || len(t.Positions) == 0 {
				return t, false
			}
		default:
			return t, false
		}
	}
	return t, t.Valid()
}

func (a *aiWorkbenchApplication) restoreCopy(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("task_id")
	key, err := workbenchKey(c)
	if e := reviewBodyDeadline(c); e != nil {
		writeAIWorkbenchError(c, e)
		return
	}
	var b restoreCopyBody
	if err != nil || !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" || workbenchJSONLimit(c, &b, 2048) != nil ||
		!acquisitionHTTPUUID(b.ConversationID) || !acquisitionHTTPUUID(b.AssistantMessageID) || !acquisitionHTTPUUID(b.ReviewID) ||
		!review.ValidKey(b.PublicationID) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	targets, ok := b.selection()
	if !ok {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	revision, e := strconv.ParseUint(b.Revision, 10, 63)
	version, err := strconv.ParseUint(b.ProductVersion, 10, 63)
	if e != nil || err != nil || revision == 0 || version == 0 || strconv.FormatUint(revision, 10) != b.Revision || strconv.FormatUint(version, 10) != b.ProductVersion {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	for _, permission := range []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchTaskRead} {
		ctx, err = a.scopeIdentity(ctx, scope, permission)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
	}
	ctx, conversation, _, err := a.checkGeneralConversation(ctx, scope, b.ConversationID, authz.PermissionWorkbenchChatRead, true)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	task, err := a.store.ReadTask(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if task.Kind != aiworkbench.ContentTaskKind || task.ConversationID != b.ConversationID || a.agent == nil || a.agent.reviews == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	links := a.chatReviewLinksForAssistantIDs(ctx, scope, b.ConversationID, []string{b.AssistantMessageID})[b.AssistantMessageID]
	if len(links) != 1 || links[0].TaskID != id || links[0].ProposalID != task.ProposalID || links[0].ReviewID != b.ReviewID || links[0].Summary == nil || links[0].Summary.VersionChange == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	after := links[0].Summary.VersionChange.After
	if after.CatalogVersion != b.ProductVersion || after.PublicationID != b.PublicationID {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	view, err := a.taskView(ctx, scope, task, true)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if view.ScopeUnavailable || view.ChatOrigin == nil || view.ReviewID != b.ReviewID || view.ReviewState != "applied" || !view.ProductDetailsAvailable {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	choice := view.ChatOrigin.AppliedContent
	source := review.CopySource{ConversationID: b.ConversationID, AssistantMessageID: b.AssistantMessageID, TaskID: id, ProposalID: b.ReviewID, Revision: revision, ProductVersion: version, PublicationID: b.PublicationID, Targets: targets}
	child, err := a.agent.reviews.RestoreCopy(ctx, key, source, !conversation.Archived && choice != nil && choice.Subject == after)
	if err != nil {
		if errors.Is(err, review.ErrConflict) || errors.Is(err, review.ErrInvalid) || errors.Is(err, review.ErrTooLarge) {
			err = aiworkbench.ErrProposalStale
		}
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, 200, gin.H{"reviewId": child})
}
