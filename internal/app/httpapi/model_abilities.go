package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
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
		if e != nil || len(q["model"]) != 1 || len(c.Request.URL.RawQuery) > 1024 {
			fail(d.ErrInvalid)
			return
		}
		model = q.Get("model")
		if q.Has("recover") {
			revision, err := strconv.ParseInt(q.Get("credentialRevision"), 10, 64)
			if len(q) != 4 || len(q["recover"]) != 1 || len(q["modelVersion"]) != 1 || len(q["credentialRevision"]) != 1 || err != nil || revision < 1 || strconv.FormatInt(revision, 10) != q.Get("credentialRevision") {
				fail(d.ErrInvalid)
				return
			}
			status, err := svc.RecoverAbilityPrice(ctx, op, conn, model, q.Get("recover"), q.Get("modelVersion"), revision, owned, live)
			if err != nil {
				fail(err)
				return
			}
			c.JSON(http.StatusOK, gin.H{
				"organizationId": id.EffectiveOrganizationID, "actorId": id.UserID, "memberId": id.EffectiveMemberID,
				"connectionId": conn, "model": model, "modelVersion": q.Get("modelVersion"),
				"credentialRevision": q.Get("credentialRevision"), "ability": q.Get("recover"), "status": status,
			})
			return
		}
		if len(q) != 1 || len(c.Request.URL.RawQuery) > 512 {
			fail(d.ErrInvalid)
			return
		}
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
