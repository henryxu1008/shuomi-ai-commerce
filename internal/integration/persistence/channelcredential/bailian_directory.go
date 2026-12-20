package channelcredentialstore

import (
	"context"
	"strings"
	"unicode"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// ResolveAbilityImage opens only a current official image registration after
// the worker has requalified the per-tenant image binding. Never accept an
// arbitrary endpoint or fall back to a different credential owner.
func (s *Store) ResolveAbilityImage(ctx context.Context, at credential.Metadata) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || at != at.WithIdentity() {
		return credential.Secret{}, credential.ErrChanged
	}
	if at.Provider == "openai" && at.Channel == credential.OfficialOpenAIChannel && at.Region == "global" && at.BaseURL == credential.OfficialOpenAIBaseURL && credential.IsRegisteredConnection(at.ConnectionID) && at.Enabled && at.KeyPresent && at.Revision > 0 {
		if at.OrganizationID != credential.PlatformOwner {
			return s.ResolveOwnedText(ctx, at)
		}
		secret, err := s.Resolve(ctx, at.OrganizationID, at.ConnectionID, at.Reference)
		if err != nil || secret.Metadata != at {
			return credential.Secret{}, credential.ErrChanged
		}
		return secret, nil
	}
	if ai.PresetImageProvider(at.Provider) {
		if at.OrganizationID == credential.PlatformOwner {
			secret, err := s.ResolvePlatformPresetText(ctx, at.ConnectionID, at.Reference)
			if err != nil || secret.Metadata != at {
				return credential.Secret{}, credential.ErrChanged
			}
			return secret, nil
		}
		if at.Provider == "grsai" {
			return s.ResolveOwnedGRSaiImage(ctx, at)
		}
		if !at.OwnedTextAccount() {
			return credential.Secret{}, credential.ErrChanged
		}
		return s.resolveRegisteredOwnedImage(ctx, at, at.Channel)
	}
	if validPlatformBailianMetadata(at) {
		return s.resolvePlatformBailian(ctx, at)
	}
	if at.EnterpriseBailianCatalogAccount() && at.OwnedTextAccount() {
		return s.ResolveOwnedText(ctx, at)
	}
	return credential.Secret{}, credential.ErrChanged
}

// ResolvePlatformBailianDirectory is only the credential owner for the native
// catalog. Resolve intentionally continues to reject all setup-only accounts.
// Never give this capability to execution or shared routing.
func (s *Store) ResolvePlatformBailianDirectory(ctx context.Context, at credential.Metadata) (credential.Secret, error) {
	return s.resolvePlatformBailian(ctx, at)
}

// ResolvePlatformBailianTest is scoped to the approved Beijing diagnostic.
// General resolution still rejects setup credentials.
func (s *Store) ResolvePlatformBailianTest(ctx context.Context, at credential.Metadata) (credential.Secret, error) {
	return s.resolvePlatformBailian(ctx, at)
}

func validPlatformBailianMetadata(at credential.Metadata) bool {
	return at.OrganizationID == credential.PlatformOwner && credential.IsRegisteredConnection(at.ConnectionID) &&
		at.Channel == providerpreset.PlatformBailianTextSetup && at.Provider == credential.BailianResponsesProvider &&
		at.Region == credential.BailianResponsesRegion && at.BaseURL != "" && credential.BailianResponsesBaseURL(at.BaseURL) == at.BaseURL &&
		at.Revision > 0 && at.Revision < 1<<62 && at.Enabled && at.KeyPresent && at.Reference != "" && at.Reference == at.WithIdentity().Reference
}

// ResolvePlatformBailianText is restricted to the version from a qualified
// managed platform text route. Resolve remains closed to setup credentials.
func (s *Store) ResolvePlatformBailianText(ctx context.Context, connection, reference string) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || !credential.IsRegisteredConnection(connection) || reference == "" {
		return credential.Secret{}, credential.ErrChanged
	}
	var row ConnectionRow
	r := s.db.WithContext(ctx).Where("organization_id = ? AND connection_id = ? AND provider = ? AND channel = ? AND region = ? AND enabled = TRUE",
		credential.PlatformOwner, connection, credential.BailianResponsesProvider, providerpreset.PlatformBailianTextSetup, credential.BailianResponsesRegion).Limit(1).Find(&row)
	if r.Error != nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	at := metadata(row)
	if r.RowsAffected != 1 || at.ConnectionID != connection || at.Reference != reference || !validPlatformBailianMetadata(at) {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openPlatformCredential(at, row)
}

func (s *Store) resolvePlatformBailian(ctx context.Context, at credential.Metadata) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || !validPlatformBailianMetadata(at) {
		return credential.Secret{}, credential.ErrChanged
	}
	var row ConnectionRow
	r := s.db.WithContext(ctx).Where("organization_id = ? AND connection_id = ? AND provider = ? AND channel = ? AND region = ? AND base_url = ? AND revision = ? AND enabled = TRUE",
		at.OrganizationID, at.ConnectionID, at.Provider, at.Channel, at.Region, at.BaseURL, at.Revision).Limit(1).Find(&row)
	if r.Error != nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	if r.RowsAffected != 1 || metadata(row) != at {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openPlatformCredential(at, row)
}

func (s *Store) openPlatformCredential(at credential.Metadata, row ConnectionRow) (credential.Secret, error) {
	plain, err := s.protection.cipher.Open(row.ProtectionKeyID, row.SecretCiphertext, associatedData(at))
	if err != nil || len(plain) == 0 || len(plain) > 4096 || strings.IndexFunc(string(plain), unicode.IsControl) >= 0 {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return credential.Secret{Metadata: at, APIKey: string(plain)}, nil
}
