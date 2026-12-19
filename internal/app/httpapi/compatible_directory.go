package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type compatibleDirectoryInspector interface {
	ListCompatibleDirectory(context.Context, string, string, int64, func(context.Context) bool) (qualified.ProviderResult, error)
}

func (m modelRoutePricingModule) compatibleDirectoryRoute() httproute.Descriptor {
	return httproute.Descriptor{
		Method: http.MethodPost, Path: modelRouteBase + "/managed-channels/:id/compatible-model-directory", Module: m.Name(),
		AuthPolicy: httproute.AuthPolicyCurrentIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite,
		Permission: authz.PermissionWorkbenchConnectionTest, RequestTimeout: 30 * time.Second, Handler: m.serveCompatibleDirectory,
	}
}

func (m modelRoutePricingModule) registeredDirectoryAllowed(ctx context.Context, id authidentity.AuthenticatedIdentity) bool {
	if m.services.Shared == nil || !m.services.Shared.RegisteredChat.Enabled(id.EffectiveOrganizationID) || !m.services.Shared.RegisteredChat.AllowManualChatCompletions {
		return false
	}
	return m.providerAllowed(ctx, id, false) && authz.AllowedOrganization(ctx, m.authorizer, id.UserID, id.EffectiveOrganizationID, id.Roles, authz.PermissionWorkbenchChannelsManage)
}

func (m modelRoutePricingModule) serveCompatibleDirectory(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !m.registeredDirectoryAllowed(ctx, id) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	var body struct {
		ExpectedMemberID string `json:"expectedMemberId"`
		ExpectedRevision int64  `json:"expectedRevision,string"`
	}
	connection := c.Param("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery || !credential.IsRegisteredConnection(connection) || modelRouteDecode(c, &body) != nil ||
		!credential.ValidID(body.ExpectedMemberID) || body.ExpectedRevision <= 0 || body.ExpectedRevision >= 1<<62 {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	if body.ExpectedMemberID != id.EffectiveMemberID {
		credentialHTTPFailure(c, credential.ErrConflict)
		return
	}
	finish := m.choices.beginCompatible(id, connection, body.ExpectedRevision)
	query, ok := m.services.ModelQuery.(compatibleDirectoryInspector)
	if !ok {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	result, err := query.ListCompatibleDirectory(ctx, id.EffectiveOrganizationID, connection, body.ExpectedRevision, m.liveMember(c, id, m.registeredDirectoryAllowed))
	if errors.Is(err, qualified.ErrModelQueryForbidden) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	if err != nil {
		credentialHTTPFailure(c, err)
		return
	}
	finish(result.Status, result.Models)
	c.JSON(http.StatusOK, gin.H{"organizationId": id.EffectiveOrganizationID, "actorId": id.UserID, "memberId": id.EffectiveMemberID,
		"connectionId": connection, "expectedRevision": strconv.FormatInt(body.ExpectedRevision, 10), "result": result})
}
