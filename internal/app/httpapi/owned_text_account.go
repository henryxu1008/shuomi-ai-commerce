package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) ownedTextAllowed(ctx context.Context, id authidentity.AuthenticatedIdentity) bool {
	a := m.services.PlatformChannels
	return a != nil && a.Service != nil && id.EffectiveOrganizationID != "" && (id.EffectiveOrganizationID == a.Service.OwnedTextOrganization() || a.Service.OwnedCommerceActionEnabled(id.EffectiveOrganizationID)) && id.TenantID == id.EffectiveOrganizationID && a.ProjectID == a.Service.ProjectID && m.providerAllowed(ctx, id, false) && authz.AllowedOrganization(ctx, m.authorizer, id.UserID, id.EffectiveOrganizationID, id.Roles, authz.PermissionWorkbenchChannelsManage)
}
func (m modelRoutePricingModule) serveOwnedAccount(c *gin.Context, id authidentity.AuthenticatedIdentity, action string) {
	if !m.ownedTextAllowed(c.Request.Context(), id) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), channelRequestTimeout(action))
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	conn := c.Param("id")
	if !credential.IsRegisteredConnection(conn) {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	live := m.liveMember(c, id, m.ownedTextAllowed)
	if !live(ctx) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	out := gin.H{"organizationId": id.EffectiveOrganizationID, "actorId": id.UserID, "memberId": id.EffectiveMemberID}
	switch action {
	case "text-directory":
		m.serveAccountDirectory(c, id, live, true)
	case "abilities", "text-test-read", "text-test-start":
		if c.Request.Method == http.MethodPost {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		}
		op := qualified.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: m.services.PlatformChannels.ProjectID, Actor: id.UserID, Member: id.EffectiveMemberID}
		if action == "abilities" {
			m.serveAccountAbilities(c, id, op, live, true)
			return
		}
		m.serveAccountTextTest(c, id, op, live, conn, out, true)
	case "text-drafts", "text-drafts-receipt":
		key := c.Param("key")
		if c.Request.Method == http.MethodPost && len(c.Request.Header.Values("Idempotency-Key")) == 1 {
			key = c.GetHeader("Idempotency-Key")
		}
		if !credential.ValidID(key) {
			credentialHTTPFailure(c, credential.ErrInvalid)
			return
		}
		out["requestKey"] = key
		m.serveEnterpriseBailianDrafts(c, id, action, key, out)
	}
}
