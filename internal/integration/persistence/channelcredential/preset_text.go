package channelcredentialstore

import (
	"context"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// ResolvePlatformPresetText opens only the current registered platform
// credential for one server-defined origin. General Resolve remains closed.
func (s *Store) ResolvePlatformPresetText(ctx context.Context, connection, reference string) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || !credential.IsRegisteredConnection(connection) || reference == "" {
		return credential.Secret{}, credential.ErrChanged
	}
	var row ConnectionRow
	r := s.db.WithContext(ctx).Where("organization_id = ? AND connection_id = ? AND enabled = TRUE", credential.PlatformOwner, connection).Limit(1).Find(&row)
	if r.Error != nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	at := metadata(row)
	profile, ok := providerpreset.PlatformTextProfile(at.Channel)
	if r.RowsAffected != 1 || !ok || at.ConnectionID != connection || at.OrganizationID != credential.PlatformOwner || at.Reference != reference ||
		at.Provider != profile.BillingService || at.BaseURL != profile.BaseURL() || at.Region != profile.Region || !at.KeyPresent || at.Revision < 1 || at != at.WithIdentity() {
		return credential.Secret{}, credential.ErrChanged
	}
	reg, err := s.Registration(ctx, credential.PlatformOwner, connection)
	if err != nil || reg.Template != at.Channel || !reg.Matches(at) {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openPlatformCredential(at, row)
}

// ResolveOwnedText is only used after the route owner has checked the
// exact registration and live authorization. Match the *entire* metadata
// projection from the same row as the ciphertext before opening it.
func (s *Store) ResolveOwnedText(ctx context.Context, expected credential.Metadata) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || !expected.OwnedTextAccount() {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openCurrentOwnedCredential(ctx, expected)
}

func (s *Store) openCurrentOwnedCredential(ctx context.Context, expected credential.Metadata) (credential.Secret, error) {
	var row ConnectionRow
	r := s.db.WithContext(ctx).Where("organization_id=? AND connection_id=? AND enabled=TRUE", expected.OrganizationID, expected.ConnectionID).Limit(1).Find(&row)
	if r.Error != nil {
		return credential.Secret{}, credential.ErrUnavailable
	}
	if r.RowsAffected != 1 || metadata(row) != expected {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openPlatformCredential(expected, row)
}
