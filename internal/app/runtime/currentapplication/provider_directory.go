package currentapplication

import (
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"gorm.io/gorm"
)

func (c *Config) officialDirectoryGrants() [2]*qualified.OfficialModelDirectoryGrant {
	if c == nil || c.ChannelCredentials == nil {
		return [2]*qualified.OfficialModelDirectoryGrant{}
	}
	return [2]*qualified.OfficialModelDirectoryGrant{
		c.ChannelCredentials.OfficialOpenAIDirectory,
		c.ChannelCredentials.OfficialOpenAIPlatformDirectory,
	}
}

func (c *Config) platformBailianDirectoryGrant() *qualified.PlatformBailianDirectoryGrant {
	if c == nil || c.ChannelCredentials == nil {
		return nil
	}
	return c.ChannelCredentials.PlatformBailianDirectory
}

func (c *Config) hasOfficialDirectoryGrant() bool {
	grants := c.officialDirectoryGrants()
	return grants[0] != nil || grants[1] != nil || c.platformBailianDirectoryGrant() != nil
}

func (c *Config) validateOfficialDirectoryGrants() error {
	grants := c.officialDirectoryGrants()
	legacy, platform := grants[0], grants[1]
	bailian := c.platformBailianDirectoryGrant()
	if legacy == nil && platform == nil && bailian == nil {
		return nil
	}
	if c.ProductAgent == nil || c.ModelRoutePricing == nil ||
		platform != nil && (platform.Scope != "platform" ||
			legacy != nil && (legacy.Scope == platform.Scope || legacy.ConnectionID == platform.ConnectionID)) {
		return credential.ErrInvalid
	}
	for _, grant := range grants {
		if grant != nil && (grant.Validate() != nil || grant.Scope == "platform" &&
			(grant.OrganizationID != c.ModelRoutePricing.PlatformMaintainerOrganization || !credential.ValidID(c.Identity.ProjectID))) {
			return credential.ErrInvalid
		}
	}
	if bailian != nil && (bailian.Validate() != nil || bailian.OrganizationID != c.ModelRoutePricing.PlatformMaintainerOrganization ||
		!credential.ValidID(c.Identity.ProjectID) || (legacy != nil && legacy.ConnectionID == bailian.ConnectionID) ||
		(platform != nil && platform.ConnectionID == bailian.ConnectionID)) {
		return credential.ErrInvalid
	}
	return c.validateChannelSecretReader()
}

func prepareChannelModelQuery(cfg *Config, catalog *qualified.Catalog, managed *qualified.ManagedDefinitions, db *gorm.DB, secrets credential.SecretReader) (*qualified.ModelQuery, error) {
	var query *qualified.ModelQuery
	if cfg.channelModelQueryEnabled() && secrets != nil {
		metadata, err := channelstore.New(db, nil)
		if err != nil {
			return nil, err
		}
		query = qualified.NewModelQuery(catalog, metadata, secrets).WithManagedDefinitions(managed)
	}
	for _, grant := range cfg.officialDirectoryGrants() {
		if grant == nil || secrets == nil {
			continue
		}
		if query == nil {
			// Directory access cannot enable the separate single-model probe.
			query = managed.LocalProviderCheck()
		}
		if err := query.SetOfficialModelDirectory(*grant, secrets); err != nil {
			return nil, err
		}
	}
	if grant := cfg.platformBailianDirectoryGrant(); grant != nil && secrets != nil {
		reader, ok := secrets.(qualified.PlatformBailianDirectorySecrets)
		if !ok {
			return nil, credential.ErrUnavailable
		}
		if query == nil {
			query = managed.LocalProviderCheck()
		}
		if err := query.SetPlatformBailianDirectory(*grant, reader, nil); err != nil {
			return nil, err
		}
	}
	return query, nil
}

// A directory-only opt-in must not expose its reader to any active verification flow.
func (c *Config) platformVerificationSecrets(secrets credential.SecretReader) credential.SecretReader {
	if c.needsChannelSecrets() || c.channelModelQueryEnabled() {
		return secrets
	}
	return nil
}
