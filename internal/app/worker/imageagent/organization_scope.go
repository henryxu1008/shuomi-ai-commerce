package imageagentworker

import (
	"context"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	zitadel "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

// OrganizationExecutionAuthorizer is explicitly assembled; no default worker
// installs it or obtains service credentials on behalf of the process.
type OrganizationExecutionAuthorizer struct {
	RestrictedOrganization string
	Client                 *zitadel.AuthorizationClient
	ServiceToken           func(context.Context) (string, error)
	ProjectID              string
	Authorizer             *authz.ListingKitAuthorizer
	OrganizationStatus     workbenchcontext.OrganizationBusinessStatusChecker
}

func (a OrganizationExecutionAuthorizer) SetRolePolicyReader(reader authz.RolePolicyReader) {
	if a.Authorizer != nil {
		a.Authorizer.SetRolePolicyReader(reader)
	}
}

func (a OrganizationExecutionAuthorizer) AuthorizeExecution(ctx context.Context, identity imageagent.ExecutionIdentity) error {
	if a.RestrictedOrganization != "" && identity.TenantID != a.RestrictedOrganization || a.Client == nil || a.ServiceToken == nil || a.Authorizer == nil || a.ProjectID == "" {
		return imageagent.ErrIdentityRequired
	}
	if err := imageagent.ValidateOrganizationExecution(identity, identity.RunID); err != nil {
		return err
	}
	token, err := a.ServiceToken(ctx)
	if err != nil {
		return imageagent.ErrIdentityRequired
	}
	grant, err := a.Client.ReadExactServiceProjectAuthorization(ctx, token, identity.UserID, a.ProjectID, identity.TenantID)
	if err != nil {
		return imageagent.ErrIdentityRequired
	}
	if a.OrganizationStatus != nil {
		suspended, err := a.OrganizationStatus.IsOrganizationSuspended(ctx, identity.TenantID)
		if err != nil || suspended {
			return imageagent.ErrIdentityRequired
		}
	}
	if grant.Found && grant.State == "STATE_ACTIVE" && grant.AuthorizationID == identity.MemberID && authz.AllowedOrganization(ctx, a.Authorizer, identity.UserID, identity.TenantID, grant.Roles, authz.PermissionImageAgentWrite) {
		return nil
	}
	return imageagent.ErrIdentityRequired
}

// BuildOrganizationImageCapabilities reuses the current production ports and
// adapters with a mandatory organization credential resolver.

var _ imageagent.ExecutionAuthorizer = OrganizationExecutionAuthorizer{}

// App owns the authenticated-to-provider identity boundary. The Integration
// resolver consumes only its existing shared identity contract and never
// imports application authentication policy.
type organizationCredentialAdmission struct {
	resolver credential.SecretReader
}

func (r organizationCredentialAdmission) Resolve(ctx context.Context, organizationID, connectionID, reference string) (credential.Secret, error) {
	identity := aiidentity.FromContext(ctx)
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || verified.EffectiveOrganizationID == "" || verified.EffectiveOrganizationID != identity.TenantID || verified.TenantID != identity.TenantID || verified.UserID != identity.UserID || organizationID != identity.TenantID || r.resolver == nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return r.resolver.Resolve(ctx, organizationID, connectionID, reference)
}

func (r organizationCredentialAdmission) resolvePlatformProductImage(ctx context.Context, connectionID, reference string) (credential.Secret, error) {
	identity := aiidentity.FromContext(ctx)
	verified, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || verified.EffectiveOrganizationID == "" || verified.EffectiveOrganizationID == credential.PlatformOwner ||
		verified.EffectiveOrganizationID != identity.TenantID || verified.TenantID != identity.TenantID ||
		verified.UserID != identity.UserID || r.resolver == nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return r.resolver.Resolve(ctx, credential.PlatformOwner, connectionID, reference)
}
