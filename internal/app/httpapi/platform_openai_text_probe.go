package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) serveOpenAITextProbe(c *gin.Context, id authidentity.AuthenticatedIdentity, action string, out gin.H) {
	admission := m.services.PlatformChannels
	token := requestBearerToken(c.GetHeader("Authorization"))
	if !admission.allows(id) || admission.Service == nil || m.organizationResolver == nil || token == "" {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	authorize := func(ctx context.Context) bool { return m.platformChannelWriteAllowed(ctx, id, token) }
	op := qualified.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: admission.ProjectID, Actor: id.UserID, Member: id.EffectiveMemberID}
	conn := c.Param("id")
	if action == "openai-fixed-mini-diagnostic-read" || action == "openai-fixed-mini-diagnostic-start" {
		m.serveFixedMiniDiagnostic(c, id, op, authorize, conn, out)
		return
	}
	var v qualified.PlatformOpenAITextProbeView
	var err error
	if action == "openai-text-probe-read" && c.Request.Method == http.MethodGet {
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(q) != 1 || len(q["model"]) != 1 || !aicapability.ValidRegisteredPlatformTextModel(q.Get("model")) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		v, err = admission.Service.ViewOpenAITextProbe(c.Request.Context(), op, conn, q.Get("model"), authorize)
	} else if action == "openai-text-probe-start" && c.Request.Method == http.MethodPost {
		var req struct {
			qualified.PlatformOpenAITextProbeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if !platformDecode(c, &req, func() string { return req.ExpectedMemberID }, id) {
			return
		}
		if !aicapability.ValidRegisteredPlatformTextModel(req.Model) || !d.ValidFact(req.ModelVersion, 128) ||
			req.CredentialRevision <= 0 || !aicapability.IsScopedCommandID("oaip-offer-", req.OfferID) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		v, err = admission.Service.VerifyOpenAITextProbe(c.Request.Context(), op, conn, req.PlatformOpenAITextProbeInput, authorize)
	} else {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	if err != nil {
		if errors.Is(err, qualified.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		}
		modelRouteFailure(c, err)
		return
	}
	out["actorId"], out["memberId"], out["result"] = id.UserID, id.EffectiveMemberID, v
	c.JSON(http.StatusOK, out)
}

func (m modelRoutePricingModule) serveFixedMiniDiagnostic(c *gin.Context, id authidentity.AuthenticatedIdentity, op qualified.PlatformOpenAITextProbeOperator, authorize func(context.Context) bool, conn string, out gin.H) {
	var input *qualified.FixedMiniInput
	var key string
	if c.Request.Method == http.MethodGet {
		q, err := url.ParseQuery(c.Request.URL.RawQuery)
		values, hasKey := q["requestKey"]
		if err != nil || len(q["model"]) != 1 || q.Get("model") != aicapability.OpenAIFixedMiniDiagnosticModel ||
			(!hasKey && len(q) != 1) || (hasKey && (len(q) != 2 || len(values) != 1 || !aicapability.ValidOpenAIFixedMiniRequestKey(values[0]))) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		key = q.Get("requestKey")
	} else {
		key = c.GetHeader("Idempotency-Key")
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 || !aicapability.ValidOpenAIFixedMiniRequestKey(key) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		var req struct {
			qualified.FixedMiniInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if !platformDecode(c, &req, func() string { return req.ExpectedMemberID }, id) {
			return
		}
		if req.QuoteToken == "" || len(req.QuoteToken) > 128 || req.Model != aicapability.OpenAIFixedMiniDiagnosticModel || !d.ValidFact(req.ModelVersion, 128) || req.CredentialRevision <= 0 ||
			!aicapability.IsScopedCommandID("oaip-offer-", req.OfferID) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		input = &req.FixedMiniInput
	}
	v, err := m.services.PlatformChannels.Service.FixedMiniTextDiagnostic(c.Request.Context(), op, conn, key, input, authorize)
	if err != nil {
		if errors.Is(err, qualified.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		}
		modelRouteFailure(c, err)
		return
	}
	if key != "" {
		out["requestKey"] = key
	}
	out["actorId"], out["memberId"], out["result"] = id.UserID, id.EffectiveMemberID, v
	c.JSON(http.StatusOK, out)
}
