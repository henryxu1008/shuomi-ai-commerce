package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	sigjson "sigs.k8s.io/json"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

type restoreCopyBody struct {
	History            json.RawMessage            `json:"history"`
	Generated          json.RawMessage            `json:"generated"`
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

func strictCopyJSON(raw json.RawMessage, target any) bool {
	violations, err := sigjson.UnmarshalStrict(raw, target, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	return err == nil && len(violations) == 0
}

func copyRef(raw json.RawMessage) (review.CopyReference, bool) {
	var ref review.CopyReference
	var fields map[string]json.RawMessage
	if !strictCopyJSON(raw, &ref) || json.Unmarshal(raw, &fields) != nil {
		return ref, false
	}
	for k, v := range map[string]uint64{"baseVersion": ref.BaseVersion, "revision": ref.Revision} {
		if v == 0 || string(fields[k]) != "\""+strconv.FormatUint(v, 10)+"\"" {
			return ref, false
		}
	}
	if value, ok := fields["targets"]; ok {
		var b restoreCopyBody
		if !strictCopyJSON(value, &b.Targets) {
			return ref, false
		}
		if _, valid := b.selection(); !valid {
			return ref, false
		}
	}
	return ref, acquisitionHTTPUUID(ref.ReviewID) && acquisitionHTTPUUID(ref.TaskID) && acquisitionHTTPUUID(ref.AssistantMessageID)
}

func (b restoreCopyBody) references(src *review.CopySource) bool {
	if b.History != nil {
		var list []json.RawMessage
		if !strictCopyJSON(b.History, &list) || len(list) < 1 || len(list) > 3 {
			return false
		}
		for _, raw := range list {
			r, ok := copyRef(raw)
			if !ok {
				return false
			}
			src.History = append(src.History, r)
		}
	}
	if b.Generated != nil {
		r, ok := copyRef(b.Generated)
		if !ok {
			return false
		}
		src.Generated = &r
	}
	return src.Valid()
}

func (a *aiWorkbenchApplication) restoreCopy(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, lookupOnly bool) {
	id := c.Param("task_id")
	key, err := workbenchKey(c)
	if e := reviewBodyDeadline(c); e != nil {
		writeAIWorkbenchError(c, e)
		return
	}
	var b restoreCopyBody
	if err != nil || !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" || workbenchJSONLimit(c, &b, 16<<10) != nil ||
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
	for _, permission := range []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchTaskRead, authz.PermissionWorkbenchChatRead} {
		ctx, err = a.scopeIdentity(ctx, scope, permission)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
	}
	conversation, err := a.readGeneralConversation(ctx, scope, b.ConversationID, true)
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
	src := review.CopySource{ConversationID: b.ConversationID, AssistantMessageID: b.AssistantMessageID, TaskID: id, ProposalID: b.ReviewID, Revision: revision, ProductVersion: version, PublicationID: b.PublicationID, Targets: targets}
	if !b.references(&src) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	ids := []string{b.AssistantMessageID}
	for _, r := range src.History {
		ids = append(ids, r.AssistantMessageID)
	}
	if r := src.Generated; r != nil {
		ids = append(ids, r.AssistantMessageID)
	}
	all, err := a.readChatReviewLinks(ctx, scope, b.ConversationID, ids)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	links := all[b.AssistantMessageID]
	if len(links) != 1 || links[0].TaskID != id || links[0].ProposalID != task.ProposalID || links[0].ReviewID != b.ReviewID || links[0].Summary == nil || links[0].Summary.VersionChange == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	after := links[0].Summary.VersionChange.After
	if after.CatalogVersion != b.ProductVersion || after.PublicationID != b.PublicationID {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	expected := links[0].Summary.VersionChange.Before
	for _, r := range src.History {
		prior := all[r.AssistantMessageID]
		if len(prior) != 1 || prior[0].TaskID != r.TaskID || prior[0].ReviewID != r.ReviewID || prior[0].Summary == nil || prior[0].Summary.VersionChange == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
			return
		}
		change := prior[0].Summary.VersionChange
		if change.After != expected || change.Before.ID != after.ID || change.Before.CatalogVersion != strconv.FormatUint(r.BaseVersion, 10) || change.Before.PublicationID != r.BasePublicationID {
			writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
			return
		}
		expected = change.Before
	}
	if r := src.Generated; r != nil {
		list := all[r.AssistantMessageID]
		if len(list) != 1 || !list[0].Ordinary || list[0].TaskID != r.TaskID || list[0].ReviewID != r.ReviewID || list[0].Summary == nil || list[0].Summary.SellingPointPosition != r.Targets.Positions[0] {
			writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
			return
		}
	}
	view, err := a.taskViewWithProjection(ctx, scope, task, true, nil, true)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if view.ScopeUnavailable || view.ChatOrigin == nil || view.ReviewID != b.ReviewID || view.ReviewState != "applied" || !view.ProductDetailsAvailable {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	var child string
	if lookupOnly {
		child, err = a.agent.reviews.ReadCopyReceipt(ctx, key, src)
	} else {
		choice := view.ChatOrigin.AppliedContent
		child, err = a.agent.reviews.RestoreCopy(ctx, key, src, !conversation.Archived && choice != nil && choice.Subject == after)
	}
	if err != nil {
		if errors.Is(err, review.ErrConflict) || errors.Is(err, review.ErrInvalid) || errors.Is(err, review.ErrTooLarge) {
			err = aiworkbench.ErrProposalStale
		}
		writeAIWorkbenchError(c, err)
		return
	}
	if lookupOnly && child == "" {
		workbenchReply(c, 200, gin.H{"reviewId": nil})
		return
	}
	workbenchReply(c, 200, gin.H{"reviewId": child})
}
