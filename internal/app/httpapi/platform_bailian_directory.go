package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"time"
)

type platformBailianDirectoryInspector interface {
	PlatformBailianDirectoryTarget(string, credential.ManagedConnection) bool
	ListPlatformBailianDirectory(context.Context, string, string, int64, int, func(context.Context) bool) (qualified.PlatformBailianDirectoryResult, error)
}

func (m modelRoutePricingModule) bailianDirectoryRoute() httproute.Descriptor {
	return httproute.Descriptor{Method: http.MethodPost, Path: modelRouteBase + "/platform-channels/:id/bailian-model-directory", Module: m.Name(),
		AuthPolicy: httproute.AuthPolicyCurrentIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite,
		Permission: authz.PermissionListingKitPlatformAdm, RequestTimeout: 30 * time.Second, Handler: m.servePlatformBailianDirectory}
}

func (m modelRoutePricingModule) servePlatformBailianDirectory(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	allowed := func(ctx context.Context, id authidentity.AuthenticatedIdentity) bool {
		return m.providerAllowed(ctx, id, true)
	}
	if !ok || !allowed(ctx, id) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	var input struct {
		ExpectedMemberID string `json:"expectedMemberId"`
		ExpectedRevision int64  `json:"expectedRevision,string"`
		Page             int    `json:"page"`
	}
	connection := c.Param("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery || !credential.IsRegisteredConnection(connection) ||
		modelRouteDecode(c, &input) != nil || !credential.ValidID(input.ExpectedMemberID) || input.ExpectedRevision <= 0 || input.ExpectedRevision >= 1<<62 ||
		input.Page < 1 || input.Page > qualified.PlatformBailianDirectoryMaxPage {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	if input.ExpectedMemberID != id.EffectiveMemberID {
		credentialHTTPFailure(c, credential.ErrConflict)
		return
	}
	query, ok := m.services.ModelQuery.(platformBailianDirectoryInspector)
	if !ok {
		credentialHTTPFailure(c, credential.ErrUnavailable)
		return
	}
	finish := m.choices.begin(id, platformBailian, connection, input.ExpectedRevision, input.Page)
	result, err := query.ListPlatformBailianDirectory(ctx, id.EffectiveOrganizationID, connection, input.ExpectedRevision, input.Page, m.liveMember(c, id, allowed))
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
		"connectionId": connection, "expectedRevision": strconv.FormatInt(input.ExpectedRevision, 10), "result": result})
}
