package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) serveOpenAIResponsesPrecheck(c *gin.Context, id authidentity.AuthenticatedIdentity, out gin.H) {
	token := requestBearerToken(c.GetHeader("Authorization"))
	if token == "" || len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query) != 4 || len(query["model"]) != 1 || len(query["modelVersion"]) != 1 ||
		len(query["credentialRevision"]) != 1 || len(query["registrationRevision"]) != 1 {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	credentialRevision, ok := precheckRevision(query.Get("credentialRevision"))
	registrationRevision, valid := precheckRevision(query.Get("registrationRevision"))
	model, modelVersion := query.Get("model"), query.Get("modelVersion")
	if !ok || !valid || !aicapability.ValidRegisteredPlatformTextModel(model) || !d.ValidFact(modelVersion, 128) {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	admission := m.services.PlatformChannels
	op := q.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: admission.ProjectID, Actor: id.UserID, Member: id.EffectiveMemberID}
	v, err := admission.Service.InspectOpenAIResponsesPrecheck(c.Request.Context(), op, c.Param("id"), q.PlatformOpenAIResponsesPrecheckTarget{
		Model: model, ModelVersion: modelVersion, CredentialRevision: credentialRevision, RegistrationRevision: registrationRevision,
	}, func(ctx context.Context) bool { return m.platformChannelWriteAllowed(ctx, id, token) })
	if err != nil {
		if errors.Is(err, q.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		}
		modelRouteFailure(c, err)
		return
	}
	out["actorId"], out["memberId"], out["result"] = id.UserID, id.EffectiveMemberID, v
	c.JSON(http.StatusOK, out)
}

func precheckRevision(value string) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}
