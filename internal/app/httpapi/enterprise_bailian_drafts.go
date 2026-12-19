package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

// Same enterprise credentials authority as provider management. A draft does
// not call or activate the selected model and cannot be used for inference.
func (m modelRoutePricingModule) serveEnterpriseBailianDrafts(c *gin.Context, id authidentity.AuthenticatedIdentity, action, key string, envelope gin.H) {
	org, actor, member := id.EffectiveOrganizationID, id.UserID, id.EffectiveMemberID
	connection := c.Param("id")
	if !credential.IsRegisteredConnection(connection) {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	allowed := func(ctx context.Context, current authidentity.AuthenticatedIdentity) bool {
		// The Beijing template shares the same draft and receipt on both routes.
		// Always recheck test permission for an enrolled organization.
		platform := m.services.PlatformChannels
		if action == "text-drafts" || action == "text-drafts-receipt" ||
			(platform != nil && current.EffectiveOrganizationID == platform.Service.OwnedTextOrganization()) {
			return m.ownedTextAllowed(ctx, current)
		}
		return current.EffectiveOrganizationID != credential.PlatformOwner && (action != "bailian-drafts" || m.modelQueryAllowed(ctx, current)) &&
			authz.AllowedOrganization(ctx, m.authorizer, current.UserID, current.EffectiveOrganizationID, current.Roles, authz.PermissionWorkbenchChannelsManage) &&
			authz.AllowedOrganization(ctx, m.authorizer, current.UserID, current.EffectiveOrganizationID, current.Roles, authz.PermissionWorkbenchCredentialsManage)
	}
	check := func(ctx context.Context) error {
		if !m.liveMember(c, id, allowed)(ctx) {
			return qualified.ErrModelQueryForbidden
		}
		return nil
	}
	ctx := c.Request.Context()
	if check(ctx) != nil {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	db := m.services.Shared.Repository
	var result d.EnterpriseBailianModelDraft
	var err error
	if action == "bailian-drafts" || action == "text-drafts" {
		if action == "bailian-drafts" && !m.services.Credentials.CanRegisterEnterpriseBailian(org) {
			credentialHTTPFailure(c, credential.ErrUnavailable)
			return
		}
		var body struct {
			qualified.EnterpriseBailianDraftInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if modelRouteDecode(c, &body) != nil || body.ExpectedMemberID != member {
			credentialHTTPFailure(c, credential.ErrInvalid)
			return
		}
		if action == "text-drafts" {
			result, err = m.services.PlatformChannels.Service.OwnedTextDraft(ctx, org, actor, member, connection, key, &body.EnterpriseBailianDraftInput, check, func() bool {
				return m.choices.contains(id, enterpriseUnified, connection, body.ExpectedCredentialRevision, body.Model)
			})
		} else {
			result, err = qualified.WriteEnterpriseBailianDraft(ctx, db, org, actor, member, connection, key, body.EnterpriseBailianDraftInput, check, func() bool {
				return m.choices.contains(id, enterpriseBailian, connection, body.ExpectedCredentialRevision, body.Model)
			})
		}
	} else if action == "text-drafts-receipt" {
		result, err = m.services.PlatformChannels.Service.OwnedTextDraft(ctx, org, actor, member, connection, key, nil, check, nil)
	} else {
		result, err = qualified.ReadEnterpriseBailianDraftReceipt(ctx, db, org, actor, member, connection, key)
	}
	if errors.Is(err, qualified.ErrModelQueryForbidden) || check(ctx) != nil {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	envelope["result"] = gin.H{"connectionId": connection, "model": result.Model, "version": result.Version,
		"credentialRevision": strconv.FormatInt(result.CredentialRevision, 10)}
	c.JSON(http.StatusOK, envelope)
}
