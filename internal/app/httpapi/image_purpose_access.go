package httpapi

import (
	"context"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	zitadelruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

// This fact must come from the exact image consumer that reads purpose
// selections. The public defaults alone do not prove that the consumer is wired.
type imagePurposeConsumerAccess interface {
	AuthorizeCurrentImagePurposePair(context.Context, string, d.ModelBindingReference, d.ModelBindingReference) error
}

func (m *modelRoutePricingModule) attachImagePurposeAccess(app *fullImageApplication, policies d.SharedCategoryReader) {
	if m == nil || m.services.Shared == nil || m.organizationResolver == nil ||
		app == nil || app.executionDisabled || !app.platformDefaultEnabled || !app.deliveryTaskStartEnabled ||
		app.delivery == nil || !app.delivery.BatchEnabled {
		return
	}
	runtime := app.autonomous
	if !runtime.available() || runtime.authorizeDirectPlanning == nil ||
		runtime.authorizePlanningWorker == nil || runtime.planningWorkerQueue == nil {
		return
	}
	consumer, ok := policies.(imagePurposeConsumerAccess)
	catalog, catalogOK := m.services.Shared.Catalog.(*qualified.SharedCatalog)
	if !ok || !catalogOK || catalog == nil || catalog.Platform == nil {
		return
	}

	// Keep the existing runtime catalog unmodified. This instance serves the
	// authorized enterprise settings routes only.
	configuredCatalog := *catalog
	configuredCatalog.ImagePurposeAccess = consumer.AuthorizeCurrentImagePurposePair
	service := *m.services.Shared
	service.Catalog = &configuredCatalog
	m.services.Shared = &service
}

func (m modelRoutePricingModule) reauthorizeImagePurposeChange(ctx context.Context, org, actor, member string) error {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	token := zitadelruntime.BearerTokenFromContext(ctx)
	if !ok || token == "" || id.UserID != actor || id.EffectiveOrganizationID != org ||
		id.TenantID != org || id.EffectiveMemberID != member {
		return errModelRouteForbidden
	}
	if m.organizationResolver == nil {
		return d.ErrUnavailable
	}
	current, err := m.organizationResolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{
		Identity: id, BearerToken: token, RequestedOrganizationID: org,
	})
	if workbenchIdentityRejected(err) {
		return errModelRouteForbidden
	}
	if err != nil {
		return d.ErrUnavailable
	}
	if current.UserID != actor || current.EffectiveOrganizationID != org ||
		current.TenantID != org || current.EffectiveMemberID != member {
		return errModelRouteForbidden
	}
	allowed, err := authz.AuthorizeOrganization(ctx, m.authorizer, actor, org, current.Roles, authz.PermissionWorkbenchAgentConfigure)
	if err != nil {
		return d.ErrUnavailable
	}
	if !allowed {
		return errModelRouteForbidden
	}
	return nil
}
