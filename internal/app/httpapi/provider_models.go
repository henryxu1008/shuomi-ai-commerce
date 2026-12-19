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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

type providerInspector interface {
	DirectoryTarget(string, string, credential.ManagedConnection) bool
	InspectProvider(context.Context, string, string, string, int64, bool, func(context.Context) bool) (qualified.ProviderResult, error)
}

func (m modelRoutePricingModule) providerInspector() (providerInspector, bool) {
	if q, ok := m.services.ModelQuery.(providerInspector); ok {
		return q, true
	}
	if m.services.Shared != nil {
		if catalog, ok := m.services.Shared.Catalog.(*qualified.SharedCatalog); ok && catalog.Managed != nil && catalog.Managed.Metadata != nil {
			return catalog.Managed.LocalProviderCheck(), true
		}
	}
	return nil, false
}

func (m modelRoutePricingModule) providerOperationRoutes() []httproute.Descriptor {
	var routes []httproute.Descriptor
	for _, platform := range []bool{false, true} {
		family, permission := "managed-channels", authz.PermissionWorkbenchConnectionTest
		if platform {
			family, permission = "platform-channels", authz.PermissionListingKitPlatformAdm
		}
		for _, op := range []string{"configuration-check", "model-directory"} {
			routes = append(routes, httproute.Descriptor{Method: http.MethodPost, Path: modelRouteBase + "/" + family + "/:id/" + op, Module: m.Name(),
				AuthPolicy: httproute.AuthPolicyCurrentIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite,
				Permission: permission, RequestTimeout: 30 * time.Second, Handler: func(c *gin.Context) { m.serveProviderOperation(c, platform, op == "model-directory") }})
		}
	}
	return routes
}

func (m modelRoutePricingModule) providerAllowed(ctx context.Context, id authidentity.AuthenticatedIdentity, platform bool) bool {
	if id.EffectiveOrganizationID == credential.PlatformOwner {
		return false
	}
	if !platform {
		return m.modelQueryAllowed(ctx, id)
	}
	_, _, err := sharedModelIdentity(authidentity.WithAuthenticatedIdentity(ctx, id), m.authorizer, true, true)
	return err == nil && m.services.PlatformChannels.allows(id)
}

func (m modelRoutePricingModule) liveMember(c *gin.Context, id authidentity.AuthenticatedIdentity, check func(context.Context, authidentity.AuthenticatedIdentity) bool) func(context.Context) bool {
	token := requestBearerToken(c.GetHeader("Authorization"))
	return func(ctx context.Context) bool {
		if token == "" || m.organizationResolver == nil || ctx.Err() != nil {
			return false
		}
		fresh, err := m.organizationResolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{Identity: id, BearerToken: token, RequestedOrganizationID: id.EffectiveOrganizationID})
		return err == nil && fresh.UserID == id.UserID && fresh.EffectiveOrganizationID == id.EffectiveOrganizationID && fresh.EffectiveMemberID == id.EffectiveMemberID && check(ctx, fresh)
	}
}

func (m modelRoutePricingModule) providerOperations(ctx context.Context, id authidentity.AuthenticatedIdentity, platform bool, rows []credential.ManagedConnection) gin.H {
	query, ok := m.providerInspector()
	if !ok || m.organizationResolver == nil || !m.providerAllowed(ctx, id, platform) {
		return nil
	}
	// Keep the default-off wire shape. A template is not a directory grant.
	out := gin.H{"directoryTemplates": []string{}}
	owner := id.EffectiveOrganizationID
	if platform {
		owner = credential.PlatformOwner
	}
	for _, c := range rows {
		if query.DirectoryTarget(id.EffectiveOrganizationID, owner, c) {
			out["directoryTarget"] = gin.H{"connectionId": c.ConnectionID, "revision": strconv.FormatInt(c.Revision, 10)}
			break
		}
		if maintenance, ok := query.(interface {
			DirectoryNeedsMaintenance(string, string, credential.ManagedConnection) bool
		}); platform && ok && maintenance.DirectoryNeedsMaintenance(id.EffectiveOrganizationID, owner, c) {
			out["directoryNeedsMaintenance"] = gin.H{"connectionId": c.ConnectionID, "revision": strconv.FormatInt(c.Revision, 10)}
			break
		}
	}
	return out
}

func (m modelRoutePricingModule) serveProviderOperation(c *gin.Context, platform, list bool) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	allowed := func(ctx context.Context, current authidentity.AuthenticatedIdentity) bool {
		return m.providerAllowed(ctx, current, platform) && (!list || platform || authz.AllowedOrganization(ctx, m.authorizer, current.UserID, current.EffectiveOrganizationID, current.Roles, authz.PermissionWorkbenchChannelsManage))
	}
	if !ok || !allowed(ctx, id) {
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
	q, ok := m.providerInspector()
	if !ok {
		credentialHTTPFailure(c, credential.ErrUnavailable)
		return
	}
	owner := id.EffectiveOrganizationID
	if platform {
		owner = credential.PlatformOwner
	}
	var finish func(string, []string)
	if list {
		kind := enterpriseOpenAI
		if platform {
			kind = platformOpenAI
		}
		finish = m.choices.begin(id, kind, connection, body.ExpectedRevision, 1)
	}
	result, err := q.InspectProvider(ctx, id.EffectiveOrganizationID, owner, connection, body.ExpectedRevision, list, m.liveMember(c, id, allowed))
	if errors.Is(err, qualified.ErrModelQueryForbidden) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	if err != nil {
		credentialHTTPFailure(c, err)
		return
	}
	if finish != nil {
		finish(result.Status, result.Models)
	}
	c.JSON(200, gin.H{"organizationId": id.EffectiveOrganizationID, "actorId": id.UserID, "memberId": id.EffectiveMemberID, "connectionId": connection, "expectedRevision": strconv.FormatInt(body.ExpectedRevision, 10), "result": result})
}
