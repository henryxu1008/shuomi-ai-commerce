package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

func (m modelRoutePricingModule) servePlatformAccountName(c *gin.Context, id authidentity.AuthenticatedIdentity, manager *credential.Management, action, key string, out gin.H) {
	ctx := c.Request.Context()
	binding := credential.PlatformAccountNameBinding{
		OwnerID: credential.PlatformOwner, MaintainerOrganizationID: id.EffectiveOrganizationID,
		ActorID: id.UserID, MemberID: id.EffectiveMemberID, ConnectionID: c.Param("id"), RequestKey: key,
	}
	if !binding.Valid() {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	token := requestBearerToken(c.GetHeader("Authorization"))
	authorize := func(ctx context.Context) bool { return m.platformChannelWriteAllowed(ctx, id, token) }
	if !authorize(ctx) {
		credentialHTTPFailure(c, credential.ErrPlatformAccountWriteForbidden)
		return
	}

	var name credential.Registration
	var err error
	if action == "account-name" {
		var body struct {
			ExpectedMemberID string                             `json:"expectedMemberId"`
			Input            credential.RenameRegistrationInput `json:"input"`
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			credentialHTTPFailure(c, credential.ErrInvalid)
			return
		}
		if !platformDecode(c, &body, func() string { return body.ExpectedMemberID }, id) {
			return
		}
		name, err = manager.RenamePlatformAccount(ctx, binding, body.Input, authorize)
	} else {
		if len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != binding.MemberID {
			credentialHTTPFailure(c, credential.ErrPlatformAccountWriteForbidden)
			return
		}
		name, err = manager.PlatformAccountNameReceipt(ctx, binding, authorize)
	}
	if err != nil {
		credentialHTTPFailure(c, err)
		return
	}
	if name.OrganizationID != binding.OwnerID || name.ConnectionID != binding.ConnectionID {
		credentialHTTPFailure(c, credential.ErrNotFound)
		return
	}
	out["memberId"], out["result"] = binding.MemberID, name
	c.JSON(http.StatusOK, out)
}
