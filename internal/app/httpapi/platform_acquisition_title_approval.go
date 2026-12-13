package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (m modelRoutePricingModule) serveBailianAcquisitionTitleApproval(c *gin.Context, id authidentity.AuthenticatedIdentity, action, key string, out gin.H) {
	ctx := c.Request.Context()
	token := requestBearerToken(c.GetHeader("Authorization"))
	authorize := func(ctx context.Context) error {
		if !m.platformChannelWriteAllowed(ctx, id, token) {
			return errModelRouteForbidden
		}
		return nil
	}
	// Store.Publish can return an existing receipt before calling AuthorizeWrite.
	// Apply the same live maintainer check to every request, including reads.
	if err := authorize(ctx); err != nil {
		modelRouteFailure(c, err)
		return
	}

	service := m.services.PlatformChannels.Service
	var revision d.Revision
	var err error
	switch action {
	case "acquisition-title-approval":
		out["target"] = nil
		if target, version := service.AcquisitionTitleApprovalTarget(); version != "" {
			out["target"] = gin.H{"version": version, "approval": target}
		}
		revision, err = service.CurrentBailianAcquisitionTitleApproval(ctx)
		if errors.Is(err, d.ErrNotFound) {
			out["revision"], out["result"] = d.NoRevision, d.BailianAcquisitionTitleApproval{}
			c.JSON(http.StatusOK, out)
			return
		}
	case "acquisition-title-approval-receipt":
		revision, err = service.BailianAcquisitionTitleApprovalReceipt(ctx, id.UserID, key)
	case "acquisition-title-approval-publish":
		var input struct {
			ExpectedRevision      string `json:"expectedRevision"`
			ExpectedMemberID      string `json:"expectedMemberId"`
			ExpectedTargetVersion string `json:"expectedTargetVersion,omitempty"`
			Enabled               *bool  `json:"enabled"`
		}
		if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
			return
		}
		if input.Enabled == nil || len(c.Request.Header.Values("Idempotency-Key")) != 1 {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		revision, err = service.PublishBailianAcquisitionTitleApproval(ctx, id.UserID, id.EffectiveMemberID,
			key, input.ExpectedRevision, *input.Enabled, input.ExpectedTargetVersion, authorize)
	}
	if errors.Is(err, d.ErrPublicationExpired) {
		err = d.ErrNeedsConfiguration
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	approval := revision.Payload.BailianAcquisitionTitleApproval
	out["revision"], out["result"] = revision.ID, approval
	if action != "acquisition-title-approval" {
		if approval.Enabled {
			version := qualified.BailianAcquisitionTitleApprovalVersion(*approval)
			if version == "" {
				modelRouteFailure(c, d.ErrOutcomeUnknown)
				return
			}
			out["targetVersion"] = version
		}
		if revision.Parent != d.NoRevision {
			out["parentRevision"] = revision.Parent
		}
	}
	c.JSON(http.StatusOK, out)
}
