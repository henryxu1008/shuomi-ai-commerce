package httpapi

import (
	"context"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

func (m modelRoutePricingModule) serveRegisteredChat(c *gin.Context, id authidentity.AuthenticatedIdentity, action, actor, org, key string, out gin.H) {
	ctx := c.Request.Context()
	settings := m.services.Shared.RegisteredChat
	if !settings.Enabled(org) {
		modelRouteFailure(c, d.ErrNotFound)
		return
	}
	allowed := m.liveMember(c, id, func(ctx context.Context, fresh authidentity.AuthenticatedIdentity) bool {
		a, o, err := sharedModelIdentity(authidentity.WithAuthenticatedIdentity(ctx, fresh), m.authorizer, false, true)
		return err == nil && a == actor && o == org
	})
	authorize := func(ctx context.Context) error {
		if !allowed(ctx) {
			return errModelRouteForbidden
		}
		return nil
	}
	if err := authorize(ctx); err != nil {
		modelRouteFailure(c, err)
		return
	}
	if action == "registered-chat-list" {
		view, err := settings.View(ctx, org)
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		if err := authorize(ctx); err != nil {
			modelRouteFailure(c, err)
			return
		}
		out["view"] = view
		c.JSON(200, out)
		return
	}
	selecting := action == "registered-chat-select"
	if selecting {
		var in struct {
			d.RegisteredChatInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if !platformDecode(c, &in, func() string { return in.ExpectedMemberID }, id) {
			return
		}
		_, err := settings.Save(ctx, org, actor, key, in.RegisteredChatInput, authorize)
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
	}
	receipt, selected, err := settings.Receipt(ctx, org, actor, key)
	if err != nil {
		if selecting {
			err = d.ErrOutcomeUnknown
		}
		modelRouteFailure(c, err)
		return
	}
	if err := authorize(ctx); err != nil {
		if selecting {
			// Setting may already be saved. Do not expose a receipt after a
			// revocation or send the client down a new selection request.
			err = d.ErrOutcomeUnknown
		}
		modelRouteFailure(c, err)
		return
	}
	out["revision"], out["result"], out["memberId"] = receipt.ID, selected, id.EffectiveMemberID
	c.JSON(200, out)
}
