package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

func (m modelRoutePricingModule) serveBailianStoreRouteChoiceApproval(c *gin.Context, id authidentity.AuthenticatedIdentity, action, key string, out gin.H) {
	ctx := c.Request.Context()
	platform := m.services.PlatformChannels
	var revision d.Revision
	var err error
	switch action {
	case "store-route-choice-approval":
		out["target"] = nil
		if target := platform.Service.StoreRouteChoiceApprovalTarget; target != nil && target.Enabled && target.Valid() {
			if version := d.StoreRouteChoiceApprovalVersion(*target); version != "" {
				out["target"] = gin.H{"version": version, "approval": target}
			}
		}
		revision, err = platform.Service.CurrentBailianStoreRouteChoiceApproval(ctx)
		if errors.Is(err, d.ErrNotFound) {
			out["revision"], out["result"] = d.NoRevision, d.BailianStoreRouteChoiceApproval{}
			c.JSON(http.StatusOK, out)
			return
		}
	case "store-route-choice-approval-receipt":
		revision, err = platform.Service.BailianStoreRouteChoiceApprovalReceipt(ctx, id.UserID, key)
	case "store-route-choice-approval-publish":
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
		token := requestBearerToken(c.GetHeader("Authorization"))
		revision, err = platform.Service.PublishBailianStoreRouteChoiceApproval(ctx, id.UserID, key, input.ExpectedRevision,
			*input.Enabled, input.ExpectedTargetVersion, func(ctx context.Context) error {
				if !m.platformChannelWriteAllowed(ctx, id, token) {
					return errModelRouteForbidden
				}
				return nil
			})
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	approval := revision.Payload.BailianStoreRouteChoiceApproval
	out["revision"], out["result"] = revision.ID, approval
	if action != "store-route-choice-approval" {
		if approval.Enabled {
			out["targetVersion"] = d.StoreRouteChoiceApprovalVersion(*approval)
		} else if revision.Parent != d.NoRevision {
			out["parentRevision"] = revision.Parent
		}
	}
	c.JSON(http.StatusOK, out)
}

func (m modelRoutePricingModule) platformChannelWriteAllowed(ctx context.Context, id authidentity.AuthenticatedIdentity, token string) bool {
	if m.organizationResolver == nil || token == "" {
		return false
	}
	fresh, err := m.organizationResolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{
		Identity: id, BearerToken: token, RequestedOrganizationID: id.EffectiveOrganizationID,
	})
	return err == nil && ctx.Err() == nil && fresh.UserID == id.UserID && fresh.TenantID == id.TenantID &&
		fresh.EffectiveOrganizationID == id.EffectiveOrganizationID && fresh.EffectiveMemberID == id.EffectiveMemberID &&
		time.Now().Before(fresh.TokenExpiresAt) && m.services.PlatformChannels.allows(fresh) &&
		authz.AllowedOrganization(ctx, m.authorizer, fresh.UserID, fresh.EffectiveOrganizationID, fresh.Roles, authz.PermissionListingKitPlatformAdm) &&
		authz.AllowedOrganization(ctx, m.authorizer, fresh.UserID, fresh.EffectiveOrganizationID, fresh.Roles, authz.PermissionListingKitAdminWrite)
}
