package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) serveTextDirectory(c *gin.Context, id authidentity.AuthenticatedIdentity) {
	admission := m.services.PlatformChannels
	token := requestBearerToken(c.GetHeader("Authorization"))
	if !admission.allows(id) || m.organizationResolver == nil || token == "" {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	authorize := func(ctx context.Context) bool { return m.platformChannelWriteAllowed(ctx, id, token) }
	m.serveAccountDirectory(c, id, authorize, false)
}
func (m modelRoutePricingModule) serveAccountDirectory(c *gin.Context, id authidentity.AuthenticatedIdentity, authorize func(context.Context) bool, owned bool) {
	var in struct {
		ExpectedMemberID string `json:"expectedMemberId"`
		ExpectedRevision int64  `json:"expectedRevision,string"`
		Page             int    `json:"page,omitempty"`
		Ability          string `json:"ability,omitempty"`
	}
	conn := c.Param("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if len(c.Request.Header.Values("Idempotency-Key")) != 0 || !credential.IsRegisteredConnection(conn) || modelRouteDecode(c, &in) != nil || in.ExpectedRevision < 1 || in.ExpectedRevision >= 1<<62 || in.Page < 0 || in.Page > qualified.PlatformBailianDirectoryMaxPage || in.Ability != "" && (!owned || in.Ability != ai.CommerceActionTestAbility || in.Page != 0) {
		credentialHTTPFailure(c, credential.ErrInvalid)
		return
	}
	admission := m.services.PlatformChannels
	if in.ExpectedMemberID != id.EffectiveMemberID || !authorize(c.Request.Context()) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	kind, query := platformUnified, admission.Service.TextDirectory
	if owned {
		kind, query = enterpriseUnified, admission.Service.OwnedTextDirectory
		if in.Ability == ai.CommerceActionTestAbility {
			query = admission.Service.OwnedCommerceActionDirectory
		}
	}
	op := qualified.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: admission.ProjectID, Actor: id.UserID, Member: id.EffectiveMemberID}
	finish := m.choices.beginEntries(id, kind, conn, in.ExpectedRevision, in.Page)
	result, e := query(c.Request.Context(), op, conn, in.ExpectedRevision, in.Page, authorize)
	if errors.Is(e, qualified.ErrModelQueryForbidden) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	if e != nil {
		credentialHTTPFailure(c, e)
		return
	}
	finish(result.Status, result.Models)
	c.JSON(200, gin.H{"organizationId": op.Organization, "actorId": op.Actor, "memberId": op.Member, "connectionId": conn, "expectedRevision": strconv.FormatInt(in.ExpectedRevision, 10), "result": result})
}
