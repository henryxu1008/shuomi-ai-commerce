package routeconfiguration

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// QualifyProductImagePlanning admits a single configured consumer under the
// existing OpenAI platform publication. Its prices, Key metadata, scope and
// withdrawal all remain with the original platform owners.
func (c *SharedCatalog) QualifyProductImagePlanning(ctx context.Context, org string) (d.ModelQualification, error) {
	if c == nil || c.Catalog == nil || c.Platform == nil || c.Managed == nil || c.Managed.Registrations == nil ||
		ctx == nil || ctx.Err() != nil || !d.ValidFact(org, 128) || org == credential.PlatformOwner {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	scope := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationProductImagePlanning)}
	definitions := c.Catalog.definitions[scope]
	if len(definitions) != 1 {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	for _, anchor := range definitions {
		if !credential.IsRegisteredConnection(anchor.ConnectionID) {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		registration, err := c.Managed.Registrations.Registration(ctx, credential.PlatformOwner, anchor.ConnectionID)
		if err != nil || registration.OrganizationID != credential.PlatformOwner ||
			registration.ConnectionID != anchor.ConnectionID || registration.Template != credential.OfficialMiniTemplate {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		publication, revision, err := c.Platform.read(ctx, anchor.ConnectionID)
		if err != nil {
			return d.ModelQualification{}, err
		}
		ref := publication.Reference()
		if !publication.Allows(org, ref) || publication.PriceID != anchor.PriceID {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		anchor.CredentialOwner = credential.PlatformOwner
		anchor.ReferenceVersion = ref.Version
		policy := *anchor.Text
		policy.Profile.ClientName = ref.ID
		anchor.Text = &policy
		return c.qualifyDefinitions(ctx, org, d.ModelCategoryMultimodal, ref, modelDefinitions{
			owner: credential.PlatformOwner, publication: revision, label: registration.Name,
			billingMode: aicapability.ModelPlatformPoints, values: []Definition{anchor}, optionalScope: scope,
		})
	}
	return d.ModelQualification{}, d.ErrNeedsConfiguration
}
