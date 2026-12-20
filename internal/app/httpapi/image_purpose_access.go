package httpapi

import (
	"context"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	zitadelruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

// This fact must come from the exact image consumer that reads purpose
// selections. The public defaults alone do not prove that the consumer is wired.
type imagePurposeConsumerAccess interface {
	AuthorizeCurrentImagePurposePair(context.Context, string, d.ModelBindingReference, d.ModelBindingReference) error
}

func (m *modelRoutePricingModule) attachImagePurposeAccess(app *fullImageApplication, policies d.SharedCategoryReader) error {
	// Only expose these choices for an explicitly mounted local artwork
	// consumer. It does not require a production catalog, account or SDS worker.
	if m != nil && m.services.Shared != nil && app != nil && app.restrictedArtworkReady([]string{app.artworkOrganization}) {
		if cat, ok := m.services.Shared.Catalog.(*qualified.SharedCatalog); ok && cat != nil && cat.Platform != nil && cat.Platform.PresetEnterpriseOrganization() == app.artworkOrganization {
			s := *m.services.Shared
			s.ArtworkOrganization = app.artworkOrganization
			m.services.Shared = &s
			app.artworkModels = &s
		}
	}
	consumer, ok := policies.(imagePurposeConsumerAccess)
	if !ok {
		if m != nil && app != nil && app.autonomous != nil {
			app.autonomous.imagePurposes = m.services.Shared
		}
		return nil
	}
	if m == nil || m.services.Shared == nil || m.organizationResolver == nil ||
		app == nil || app.executionDisabled || !app.platformDefaultEnabled || !app.deliveryTaskStartEnabled ||
		app.delivery == nil || !app.delivery.BatchEnabled {
		return aiworkbench.ErrUnavailable
	}
	runtime := app.autonomous
	if !runtime.available() || runtime.authorizeDirectPlanning == nil ||
		runtime.authorizePlanningWorker == nil || runtime.planningWorkerQueue == nil ||
		runtime.sharedImagePlanningPolicy == nil {
		return aiworkbench.ErrUnavailable
	}
	catalog, catalogOK := m.services.Shared.Catalog.(*qualified.SharedCatalog)
	if !catalogOK || catalog == nil || catalog.Platform == nil {
		return aiworkbench.ErrUnavailable
	}

	// Settings and execution share the service. The authority underneath it
	// verifies the two publications without calling the resolver.
	configuredCatalog := *catalog
	configuredCatalog.ImagePurposeAccess = consumer.AuthorizeCurrentImagePurposePair
	service := *m.services.Shared
	service.Catalog = &configuredCatalog
	m.services.Shared = &service
	runtime.imagePurposes = &service
	runtime.imagePurposeConsumer = true
	return nil
}

func (r *autonomousImageRuntime) checkNewImagePurposeRoutes(ctx context.Context, org, profileDigest string, fill imageagent.ImageRouteSelection, direct bool) (bool, error) {
	if r.imagePurposes == nil {
		return false, nil
	}
	if !r.imagePurposeConsumer {
		selected, err := r.imagePurposes.HasImagePurposeSelections(ctx, org)
		if err != nil || selected {
			return false, aiworkbench.ErrUnavailable
		}
		return false, nil
	}
	if !direct {
		return false, aiworkbench.ErrUnavailable
	}
	return true, r.checkImagePurposeRoutes(ctx, org, profileDigest, fill)
}

func (r *autonomousImageRuntime) checkImagePurposeRoutes(ctx context.Context, org, profileDigest string, fill imageagent.ImageRouteSelection) error {
	if !r.imagePurposeConsumer || r.imagePurposes == nil || r.sharedImagePlanningPolicy == nil {
		return aiworkbench.ErrUnavailable
	}
	pair, err := r.imagePurposes.ResolveImagePurposePair(ctx, org)
	if err != nil || pair.Planning.Text == nil || pair.Planning.Reference.ID != d.PlatformProductImagePlanningDefaultBinding ||
		!d.IsPlatformGRSaiImageBinding(pair.SingleFill.Reference.ID) ||
		fill != (imageagent.ImageRouteSelection{BindingID: pair.SingleFill.Reference.ID, RevisionID: pair.SingleFill.ProfileVersion}) {
		return aiworkbench.ErrUnavailable
	}
	profile := *pair.Planning.Text
	// Use the same qualification version as SharedTextReader.
	profile.RoutingPolicyVersion = pair.Planning.ProfileVersion
	digest, err := profile.Digest()
	if err != nil || !profile.BailianProductVisionProfile() || digest != profileDigest {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func (m modelRoutePricingModule) reauthorizePurposeChange(ctx context.Context, org, actor, member string) error {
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
