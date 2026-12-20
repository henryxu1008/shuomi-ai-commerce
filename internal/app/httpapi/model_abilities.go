package httpapi

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"net/http"
	"net/url"
	"time"
)

func channelRequestTimeout(action string) time.Duration {
	if action == "text-test-start" {
		return 100 * time.Second
	}
	return 30 * time.Second
}

func (m modelRoutePricingModule) channelDirectoryHints(svc *qualified.PlatformChannels, id authidentity.AuthenticatedIdentity, kind directoryKind) *qualified.PlatformChannels {
	scoped := *svc
	scoped.DirectoryHint = func(connection string, revision int64, name string) qualified.DirectoryHint {
		return m.choices.hint(id, kind, connection, revision, name)
	}
	return &scoped
}

func (m modelRoutePricingModule) serveAccountAbilities(c *gin.Context, id authidentity.AuthenticatedIdentity, op qualified.PlatformOpenAITextProbeOperator, live func(context.Context) bool, owned bool) {
	ctx, conn := c.Request.Context(), c.Param("id")
	if len(c.Request.Header.Values("X-Expected-Member-ID")) != 1 || c.GetHeader("X-Expected-Member-ID") != id.EffectiveMemberID || !live(ctx) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	svc := m.services.PlatformChannels.Service
	var model string
	fail := func(err error) {
		if errors.Is(err, qualified.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		}
		modelRouteFailure(c, err)
	}
	switch c.Request.Method {
	case http.MethodGet:
		q, e := url.ParseQuery(c.Request.URL.RawQuery)
		if e != nil || len(q) != 1 || len(q["model"]) != 1 || len(c.Request.URL.RawQuery) > 512 {
			fail(d.ErrInvalid)
			return
		}
		model = q.Get("model")
	case http.MethodPost:
		if owned || len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			fail(d.ErrInvalid)
			return
		}
		var input struct {
			qualified.AbilityChange
			Member string `json:"expectedMemberId"`
		}
		if !platformDecode(c, &input, func() string { return input.Member }, id) {
			return
		}
		model = input.Model
		if e := svc.PublishAbility(ctx, op, conn, c.GetHeader("Idempotency-Key"), input.AbilityChange, live); e != nil {
			fail(e)
			return
		}
	default:
		fail(d.ErrInvalid)
		return
	}
	kind := platformUnified
	if owned {
		kind = enterpriseUnified
	}
	scoped := m.channelDirectoryHints(svc, id, kind)
	v, e := scoped.AccountAbilities(ctx, op, conn, model, owned, live)
	if e != nil {
		if c.Request.Method == http.MethodPost {
			e = d.ErrOutcomeUnknown
		}
		fail(e)
		return
	}
	c.JSON(200, struct {
		qualified.AccountAbilities
		Organization string `json:"organizationId"`
		Actor        string `json:"actorId"`
		Member       string `json:"memberId"`
	}{v, id.EffectiveOrganizationID, id.UserID, id.EffectiveMemberID})
}
