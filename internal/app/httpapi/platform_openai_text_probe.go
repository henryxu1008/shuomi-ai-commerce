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
	if action == "abilities" || action == "abilities-publish" {
		m.serveAccountAbilities(c, id, op, authorize, false)
		return
	}
	if action == "recover-text-price" {
		if len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID {
			modelRouteFailure(c, errModelRouteForbidden)
			return
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 || !aicapability.ValidOpenAIResponsesRequestKey(c.GetHeader("Idempotency-Key")) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		var req struct {
			ExpectedMemberID string `json:"expectedMemberId"`
			qualified.PendingTextPrice
			CredentialRevision int64 `json:"credentialRevision,string"`
		}
		if !platformDecode(c, &req, func() string { return req.ExpectedMemberID }, id) {
			return
		}
		v, err := admission.Service.RecoverTextPrice(c.Request.Context(), op, conn, req.PendingTextPrice, req.CredentialRevision, authorize)
		if err != nil {
			if errors.Is(err, qualified.ErrModelQueryForbidden) {
				err = errModelRouteForbidden
			}
			modelRouteFailure(c, err)
			return
		}
		out["result"] = v
		c.JSON(http.StatusOK, out)
		return
	}
	if action == "text-test-read" || action == "text-test-start" {
		m.servePlatformTextTest(c, id, op, authorize, conn, out)
		return
	}
	if action == "openai-fixed-mini-diagnostic-read" || action == "openai-fixed-mini-diagnostic-start" {
		// Once the common test is enabled, older tabs may only read receipts.
		if admission.Service.TextTests != nil && c.Request.Method == http.MethodPost {
			modelRouteFailure(c, d.ErrConflict)
			return
		}
		m.serveFixedMiniDiagnostic(c, id, op, authorize, conn, out)
		return
	}
	var v qualified.PlatformOpenAITextProbeView
	var err error
	if action == "openai-responses-original-receipt" {
		if len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID {
			modelRouteFailure(c, errModelRouteForbidden)
			return
		}
		v, err = admission.Service.OpenAIResponsesOriginalReceipt(c.Request.Context(), op, conn, c.Param("key"), authorize)
		if err != nil {
			if errors.Is(err, qualified.ErrModelQueryForbidden) {
				err = errModelRouteForbidden
			}
			modelRouteFailure(c, err)
			return
		}
		out["actorId"], out["memberId"], out["result"] = id.UserID, id.EffectiveMemberID, v
		c.JSON(http.StatusOK, out)
		return
	}
	plain := action == "openai-plain-chat-verification-read" || action == "openai-plain-chat-verification-start"
	bailianRead, bailianWrite := action == "bailian-plain-chat-verification-read", action == "bailian-plain-chat-verification-start"
	modelAllowed := aicapability.ValidRegisteredPlatformTextModel
	if plain || bailianRead || bailianWrite {
		modelAllowed = aicapability.ValidRegisteredPlainChatModel
	}
	if (action == "openai-text-probe-read" || action == "openai-plain-chat-verification-read" || bailianRead) && c.Request.Method == http.MethodGet {
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(q) != 1 || len(q["model"]) != 1 || !modelAllowed(q.Get("model")) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if bailianRead {
			v, err = admission.Service.BailianPlainChatVerificationCommand(c.Request.Context(), op, conn, q.Get("model"), nil, authorize)
		} else if plain {
			v, err = admission.Service.ViewOpenAIPlainChatVerification(c.Request.Context(), op, conn, q.Get("model"), authorize)
		} else {
			v, err = admission.Service.ViewOpenAITextProbe(c.Request.Context(), op, conn, q.Get("model"), authorize)
		}
	} else if (action == "openai-text-probe-start" || action == "openai-plain-chat-verification-start" || bailianWrite) && c.Request.Method == http.MethodPost {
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
		if !modelAllowed(req.Model) || !d.ValidFact(req.ModelVersion, 128) ||
			req.CredentialRevision <= 0 || !aicapability.IsScopedCommandID("oaip-offer-", req.OfferID) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if bailianWrite {
			v, err = admission.Service.BailianPlainChatVerificationCommand(c.Request.Context(), op, conn, req.Model, &req.PlatformOpenAITextProbeInput, authorize)
		} else if plain {
			v, err = admission.Service.VerifyOpenAIPlainChatVerification(c.Request.Context(), op, conn, req.PlatformOpenAITextProbeInput, authorize)
		} else {
			req.OriginalRequestKey = c.GetHeader("Idempotency-Key")
			v, err = admission.Service.VerifyOpenAITextProbe(c.Request.Context(), op, conn, req.PlatformOpenAITextProbeInput, authorize)
		}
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

func (m modelRoutePricingModule) servePlatformTextTest(c *gin.Context, id authidentity.AuthenticatedIdentity, op qualified.PlatformOpenAITextProbeOperator, authorize func(context.Context) bool, conn string, out gin.H) {
	m.serveAccountTextTest(c, id, op, authorize, conn, out, false)
}
func (m modelRoutePricingModule) serveAccountTextTest(c *gin.Context, id authidentity.AuthenticatedIdentity, op qualified.PlatformOpenAITextProbeOperator, authorize func(context.Context) bool, conn string, out gin.H, owned bool) {
	var in *qualified.FixedMiniInput
	var key, model, ability string
	receipt := false
	if c.Request.Method == http.MethodGet {
		if len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID {
			modelRouteFailure(c, errModelRouteForbidden)
			return
		}
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if q.Has("ability") {
			ability = q.Get("ability")
			if len(q["ability"]) != 1 || !qualified.ValidMediaAbility(ability) && ability != aicapability.CommerceActionTestAbilityV2 && !(owned && ability == aicapability.CommerceActionTestAbility) {
				modelRouteFailure(c, d.ErrInvalid)
				return
			}
			q.Del("ability")
		}
		if e != nil || len(q) != 2 || len(q["model"]) != 1 || len(q["offerKey"])+len(q["requestKey"]) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		model, key = q.Get("model"), q.Get("offerKey")
		if q.Has("requestKey") {
			receipt = true
			key = q.Get("requestKey")
		}
	} else {
		key = c.GetHeader("Idempotency-Key")
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		var req struct {
			qualified.FixedMiniInput
			Ability          string `json:"ability,omitempty"`
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if !platformDecode(c, &req, func() string { return req.ExpectedMemberID }, id) {
			return
		}
		if req.QuoteToken == "" || len(req.QuoteToken) > 128 || !d.ValidFact(req.ModelVersion, 128) || req.CredentialRevision <= 0 || !aicapability.IsScopedCommandID("oaip-offer-", req.OfferID) {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		model, in, ability = req.Model, &req.FixedMiniInput, req.Ability
	}
	v, err := m.services.PlatformChannels.Service.TestAccountAbility(c.Request.Context(), op, conn, model, key, ability, receipt, in, authorize, owned)
	if err != nil {
		if errors.Is(err, qualified.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		}
		modelRouteFailure(c, err)
		return
	}
	if receipt || in != nil {
		out["requestKey"] = key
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
		if m.services.PlatformChannels.Service.TextTests != nil && (len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID) {
			modelRouteFailure(c, errModelRouteForbidden)
			return
		}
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
