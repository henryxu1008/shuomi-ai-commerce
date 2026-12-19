package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) servePlatformSettingsDraft(c *gin.Context, id authidentity.AuthenticatedIdentity, action, key string, out gin.H) {
	p := m.services.PlatformChannels
	token := requestBearerToken(c.GetHeader("Authorization"))
	authorize := func(ctx context.Context) bool { return m.platformChannelWriteAllowed(ctx, id, token) }
	if token == "" || m.organizationResolver == nil || !p.allows(id) || !authorize(c.Request.Context()) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	if action != "settings-draft-save" && (len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	op := q.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: p.ProjectID, Actor: id.UserID, Member: id.EffectiveMemberID}
	conn := c.Param("id")
	ctx := c.Request.Context()
	var result q.PlatformSettingsView
	var err error
	switch action {
	case "settings-draft-read":
		values, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(values) != 5 || len(values["model"]) != 1 || len(values["source"]) != 1 || len(values["generation"]) != 1 || len(values["registrationRevision"]) != 1 || len(values["credentialRevision"]) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		result, err = p.Service.SettingsDraft(ctx, op, conn, d.SettingsTarget{Source: values.Get("source"), Model: values.Get("model")}, q.SettingsEpoch{Generation: values.Get("generation"), RegistrationRevision: values.Get("registrationRevision"), CredentialRevision: values.Get("credentialRevision")}, authorize)
	case "settings-draft-save":
		var input struct {
			d.SettingsTarget
			Settings         *d.PlatformModelSettings `json:"settings"`
			OriginVersion    string                   `json:"originVersion"`
			ExpectedRevision string                   `json:"expectedRevision"`
			ExpectedMemberID string                   `json:"expectedMemberId"`
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
			return
		}
		if input.Settings == nil {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		result, err = p.Service.SaveSettingsDraft(ctx, op, conn, key, q.PlatformSettingsInput{PlatformSettingsEntry: d.PlatformSettingsEntry{SettingsTarget: input.SettingsTarget, OriginVersion: input.OriginVersion, Settings: *input.Settings}, ExpectedRevision: input.ExpectedRevision}, authorize)
	case "settings-draft-receipt":
		result, err = p.Service.SettingsDraftReceipt(ctx, op, conn, key, authorize)
	default:
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	if errors.Is(err, q.ErrModelQueryForbidden) {
		err = errModelRouteForbidden
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	out["actorId"], out["memberId"], out["result"] = id.UserID, id.EffectiveMemberID, result
	c.JSON(http.StatusOK, out)
}
