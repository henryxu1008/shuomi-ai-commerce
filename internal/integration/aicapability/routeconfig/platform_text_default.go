package routeconfiguration

import (
	"context"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// IsolatedPlatformTextTitle pins the protected connection and the existing
// Workbench business authorization. Startup leaves this assembly unset.
type IsolatedPlatformTextTitle struct {
	ConnectionID           string
	Authorize              func(context.Context, aicapability.TextInputIdentity) error
	AuthorizeDescription   func(context.Context, aicapability.TextInputIdentity) error
	AuthorizeSellingPoints func(context.Context, aicapability.TextInputIdentity) error
}

type platformTextPurpose uint8

const (
	platformTextTitle platformTextPurpose = iota
	platformTextDescription
	platformTextSellingPoints
)

type platformTextQualification struct {
	scope         d.Scope
	grant         func(d.Payload) *d.PlatformTextPurposeGrant
	authorize     func(context.Context, aicapability.TextInputIdentity) error
	promptVersion string
	outputSchema  string
}

func (a *IsolatedPlatformTextTitle) qualification(org string, purpose platformTextPurpose) platformTextQualification {
	switch purpose {
	case platformTextTitle:
		return platformTextQualification{
			scope:         d.PlatformTextTitleScope(org),
			grant:         func(p d.Payload) *d.PlatformTextPurposeGrant { return p.PlatformTextTitleGrant },
			authorize:     a.Authorize,
			promptVersion: agentconfig.BailianScopedContentPromptVersion,
			outputSchema:  agentconfig.ContentActionVersion,
		}
	case platformTextDescription:
		return platformTextQualification{
			scope:         d.PlatformTextDescriptionScope(org),
			grant:         func(p d.Payload) *d.PlatformTextPurposeGrant { return p.PlatformTextDescriptionGrant },
			authorize:     a.AuthorizeDescription,
			promptVersion: agentconfig.NativeDescriptionPromptVersion,
			outputSchema:  agentconfig.NativeDescriptionOutputSchemaVersion,
		}
	case platformTextSellingPoints:
		return platformTextQualification{
			scope:         d.PlatformTextSellingPointsScope(org),
			grant:         func(p d.Payload) *d.PlatformTextPurposeGrant { return p.PlatformTextSellingPointsGrant },
			authorize:     a.AuthorizeSellingPoints,
			promptVersion: agentconfig.NativeSellingPointsPromptVersion,
			outputSchema:  agentconfig.NativeSellingPointsOutputSchemaVersion,
		}
	default:
		return platformTextQualification{}
	}
}

func (s *PlatformChannels) readPlatformTextDefault(ctx context.Context) (d.Revision, error) {
	if s == nil || s.IsolatedPlatformTextTitle == nil || s.Reader == nil || ctx == nil || ctx.Err() != nil ||
		!credential.IsRegisteredConnection(s.IsolatedPlatformTextTitle.ConnectionID) {
		return d.Revision{}, d.ErrUnavailable
	}
	scope := d.PlatformTextDefaultScope()
	rev, err := s.Reader.Current(ctx, scope)
	if err != nil {
		return d.Revision{}, err
	}
	p := rev.Payload.PlatformTextDefault
	if rev.Scope != scope || rev.SchemaVersion != 1 || !d.ValidFact(rev.ID, 128) || rev.ID == d.NoRevision ||
		p == nil || p.Profile.ConnectionID != s.IsolatedPlatformTextTitle.ConnectionID {
		return d.Revision{}, d.ErrUnavailable
	}
	return rev, nil
}

// CheckLegacyTextConnection denies access to the protected connection even
// when a different legacy binding or an older credential revision names it.
func (s *PlatformChannels) CheckLegacyTextConnection(owner, connection string) error {
	if s == nil || s.IsolatedPlatformTextTitle == nil || owner != credential.PlatformOwner {
		return nil
	}
	protected := s.IsolatedPlatformTextTitle.ConnectionID
	if !credential.IsRegisteredConnection(protected) || connection == protected {
		return d.ErrNeedsConfiguration
	}
	return nil
}

// ReadPlatformTextTitle is the metadata-only projection for the authorized
// ordinary Chat acquisition-title consumer. Callers supply the trusted tenant.
func (s *PlatformChannels) ReadPlatformTextTitle(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile, policy, _, err := s.platformText(ctx, org, platformTextTitle)
	return profile, policy, err
}

// ReadPlatformTextDescription projects the original own-product description
// profile from the shared publication and this enterprise's description grant.
func (s *PlatformChannels) ReadPlatformTextDescription(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile, policy, _, err := s.platformText(ctx, org, platformTextDescription)
	return profile, policy, err
}

// ReadPlatformTextSellingPoints projects the original own-product selling
// points profile using metadata and the enterprise's selling points grant.
func (s *PlatformChannels) ReadPlatformTextSellingPoints(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile, policy, _, err := s.platformText(ctx, org, platformTextSellingPoints)
	return profile, policy, err
}

func (s *PlatformChannels) platformText(ctx context.Context, org string, purpose platformTextPurpose) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, credential.Metadata, error) {
	stopped := func(err error) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, credential.Metadata, error) {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, credential.Metadata{}, err
	}
	if s == nil || s.IsolatedPlatformTextTitle == nil || s.Catalog == nil || s.Catalog.Prices == nil || s.Catalog.Managed == nil ||
		s.Catalog.Managed.Registrations == nil || s.Catalog.Managed.Metadata == nil {
		return stopped(d.ErrUnavailable)
	}
	use := s.IsolatedPlatformTextTitle.qualification(org, purpose)
	if use.grant == nil || purpose != platformTextTitle && use.authorize == nil {
		return stopped(d.ErrUnavailable)
	}
	scope := use.scope
	key := map[platformTextPurpose]string{platformTextTitle: aicapability.ContentTitle, platformTextDescription: aicapability.ContentDescription, platformTextSellingPoints: aicapability.ContentSellingPoints}[purpose]
	if key == "" {
		return stopped(d.ErrInvalid)
	}
	chosen, err := d.ReadEnterprisePurposeChoice(ctx, s.Reader, s.Catalog, org, key)
	if err != nil {
		return stopped(err)
	}
	rev, err := s.readPlatformTextDefault(ctx)
	if err != nil {
		return stopped(err)
	}
	ref := d.PlatformTextDefaultReference(rev.ID)
	pub := rev.Payload.PlatformTextDefault
	if chosen != (d.ModelBindingReference{}) && chosen != ref {
		if err := s.qualifyExplicitPlatformTextModel(ctx, org, chosen, pub); err != nil {
			return stopped(err)
		}
		ref = chosen
	}
	grantRev, err := s.Reader.Current(ctx, scope)
	if err != nil {
		return stopped(err)
	}
	now := s.Catalog.now()
	grant := use.grant(grantRev.Payload)
	if grantRev.Scope != scope || grantRev.SchemaVersion != 1 ||
		!d.ValidFact(grantRev.ID, 128) || grantRev.ID == d.NoRevision ||
		grant == nil || !grant.Enabled || grant.Model != ref || grant.PublicationRevision != rev.ID || !now.Before(grant.ValidUntil) {
		return stopped(d.ErrNeedsConfiguration)
	}
	wire := pub.Profile
	if !pub.Enabled || !now.Before(pub.ValidUntil) || !pub.Policy.Valid() || pub.Policy.MaxInFlight != 1 ||
		!d.ValidFact(pub.PriceID, 64) || wire.AdapterPolicyVersion != governed.BailianResponsesPolicy ||
		wire.PromptVersion != "" || wire.OutputSchemaVersion != "" {
		return stopped(d.ErrNeedsConfiguration)
	}
	routeIdentity := rev.ID + "\x00" + grantRev.ID
	wire.PromptVersion, wire.OutputSchemaVersion = use.promptVersion, use.outputSchema
	if purpose != platformTextTitle {
		routeIdentity += "\x00" + scope.Capability
	}
	wire.RoutingPolicyVersion = governed.EndpointIdentityDigest(routeIdentity)
	if !governed.ValidRouteProfile(wire, aicapability.OperationProductContentDecision) {
		return stopped(d.ErrNeedsConfiguration)
	}
	profile := wire
	if purpose == platformTextTitle {
		profile.AdapterPolicyVersion = agentconfig.BailianNativeTitlePolicy
		if !agentconfig.BailianNativeTitleProfile(profile) {
			return stopped(d.ErrNeedsConfiguration)
		}
	} else if !agentconfig.NativeTextWorkbenchProfile(profile) {
		return stopped(d.ErrNeedsConfiguration)
	}
	managed := s.Catalog.Managed
	reg, err := managed.Registrations.Registration(ctx, credential.PlatformOwner, profile.ConnectionID)
	if err != nil || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != profile.ConnectionID ||
		reg.Template != credential.BailianResponsesTemplate {
		return stopped(d.ErrNeedsConfiguration)
	}
	meta, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, profile.ConnectionID)
	if err != nil || !matchesPlatformTextMetadata(meta, profile, pub.Policy) {
		return stopped(d.ErrNeedsConfiguration)
	}
	tariff, err := s.bailianAcquisitionTitleTariff(ctx, pub.PriceID, profile)
	if err != nil || tariff != profile.OfficialTariff {
		return stopped(d.ErrNeedsConfiguration)
	}
	return profile, pub.Policy, meta, nil
}

// An explicit enterprise choice must name the currently qualified publication
// for this protected model. Other models and payer identities are outside this
// isolated publication, even if they can run in other business contexts.
func (s *PlatformChannels) qualifyExplicitPlatformTextModel(ctx context.Context, org string, ref d.ModelBindingReference, pub *d.PlatformTextDefault) error {
	connection := d.PlatformConnection(ref.ID)
	if connection != pub.Profile.ConnectionID {
		return d.ErrNeedsConfiguration
	}
	channel, _, err := s.read(ctx, connection)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(channel.TextModels, func(model d.PlatformTextModel) bool {
		return model.Reference(connection) == ref && model.Model == pub.Profile.ModelID &&
			model.PriceID == pub.PriceID && slices.Contains(model.Organizations, org)
	}) {
		return d.ErrNeedsConfiguration
	}
	return nil
}

func matchesPlatformTextMetadata(meta credential.Metadata, profile aicapability.ModelProfile, policy aicapability.SharedPlatformSendPolicy) bool {
	return meta.OrganizationID == credential.PlatformOwner && meta.ConnectionID == profile.ConnectionID &&
		meta.Reference == profile.CredentialVersion && meta.Enabled && meta.KeyPresent &&
		meta.Provider == credential.BailianResponsesProvider && meta.Channel == credential.BailianResponsesChannel &&
		meta.Region == credential.BailianResponsesRegion && meta.Account == policy.Account &&
		governed.ValidAdapterEndpoint(governed.AdapterBailianResponses, meta.BaseURL) &&
		governed.EndpointIdentityDigest(meta.BaseURL) == profile.EndpointIdentityDigest
}

// ResolvePlatformTextTitle rechecks the original business authorization and
// frozen route before handing the credential to the original Executor.
func (s *PlatformChannels) ResolvePlatformTextTitle(ctx context.Context, input aicapability.TextInputIdentity, credentials credential.SecretReader) (governed.QualifiedRoute, error) {
	return s.resolvePlatformText(ctx, input, credentials, platformTextTitle)
}

// ResolvePlatformTextDescription requires the trusted description callback and
// exact frozen description route before releasing the shared credential.
func (s *PlatformChannels) ResolvePlatformTextDescription(ctx context.Context, input aicapability.TextInputIdentity, credentials credential.SecretReader) (governed.QualifiedRoute, error) {
	return s.resolvePlatformText(ctx, input, credentials, platformTextDescription)
}

// ResolvePlatformTextSellingPoints requires a trusted selling points Task/Run
// and its exact frozen route before releasing the shared credential.
func (s *PlatformChannels) ResolvePlatformTextSellingPoints(ctx context.Context, input aicapability.TextInputIdentity, credentials credential.SecretReader) (governed.QualifiedRoute, error) {
	return s.resolvePlatformText(ctx, input, credentials, platformTextSellingPoints)
}

func (s *PlatformChannels) resolvePlatformText(ctx context.Context, input aicapability.TextInputIdentity, credentials credential.SecretReader, purpose platformTextPurpose) (governed.QualifiedRoute, error) {
	if s == nil || s.IsolatedPlatformTextTitle == nil || ctx == nil || ctx.Err() != nil ||
		credentials == nil || input.Operation != aicapability.OperationProductContentDecision ||
		!d.ValidFact(input.ActorID, 128) || !d.ValidFact(input.MemberID, 128) ||
		!d.ValidFact(input.BusinessTaskID, 128) || !d.ValidFact(input.AgentRunID, 128) || !d.ValidFact(input.InvocationID, 128) {
		return governed.QualifiedRoute{}, governed.ErrNotDispatched
	}
	authorize := s.IsolatedPlatformTextTitle.qualification(input.OrganizationID, purpose).authorize
	if authorize == nil || authorize(ctx, input) != nil {
		return governed.QualifiedRoute{}, governed.ErrNotDispatched
	}
	profile, policy, meta, err := s.platformText(ctx, input.OrganizationID, purpose)
	if err != nil || profile != input.Profile {
		return governed.QualifiedRoute{}, governed.ErrNotDispatched
	}
	secret, err := credentials.Resolve(ctx, credential.PlatformOwner, profile.ConnectionID, profile.CredentialVersion)
	if err != nil || !matchesPlatformTextMetadata(secret.Metadata, profile, policy) ||
		secret.Metadata != meta || strings.TrimSpace(secret.APIKey) == "" {
		return governed.QualifiedRoute{}, governed.ErrNotDispatched
	}
	return governed.QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: profile, Endpoint: meta.BaseURL, APIKey: secret.APIKey}, nil
}
