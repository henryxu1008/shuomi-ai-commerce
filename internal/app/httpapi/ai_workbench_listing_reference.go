package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
)

func (a *aiWorkbenchApplication) listingReference(c *gin.Context, ctx context.Context, owner aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if !a.listingReferences {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	permission := authz.PermissionWorkbenchListingRead
	if c.Request.Method == http.MethodPatch {
		permission = authz.PermissionWorkbenchListingManage
	}
	identity, err := a.freshWorkbenchIdentity(ctx, permission)
	if err != nil || identity.TenantID != owner.OrganizationID || identity.UserID != owner.ActorID || identity.EffectiveMemberID == "" {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	conversation, err := a.store.Get(ctx, owner, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	_, allowed := a.authorizedConversation(ctx, owner, conversation)
	if !allowed || conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "project" {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if c.Request.Method == http.MethodGet {
		result, err := a.store.ReadListingReference(ctx, owner, id, identity.EffectiveMemberID)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		workbenchReply(c, http.StatusOK, result)
		return
	}
	var body struct {
		Revision  *int64                       `json:"revision"`
		Reference aiworkbench.ListingReference `json:"reference"`
	}
	if err = workbenchJSONLimit(c, &body, 2048); err != nil || body.Revision == nil ||
		conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "store" &&
			body.Reference.StoreID != "" && body.Reference.StoreID != conversation.BusinessScope.StoreID {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	result, err := a.store.SaveListingReference(ctx, owner, id, identity.EffectiveMemberID, *body.Revision, body.Reference)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, http.StatusOK, result)
}
