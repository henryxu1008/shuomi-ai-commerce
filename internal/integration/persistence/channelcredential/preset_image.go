package channelcredentialstore

import (
	"context"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// ResolveOwnedGRSaiImage is deliberately separate from the text resolver.
// A registration under a different origin cannot authorize this credential.
func (s *Store) ResolveOwnedGRSaiImage(ctx context.Context, at credential.Metadata) (credential.Secret, error) {
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil || !at.OwnedGRSaiImageAccount() {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.resolveRegisteredOwnedImage(ctx, at, credential.GRSaiImageTemplate)
}

func (s *Store) resolveRegisteredOwnedImage(ctx context.Context, at credential.Metadata, template string) (credential.Secret, error) {
	reg, err := s.Registration(ctx, at.OrganizationID, at.ConnectionID)
	if err != nil || reg.Template != template || reg.Revision < 1 || !reg.Matches(at) {
		return credential.Secret{}, credential.ErrChanged
	}
	return s.openCurrentOwnedCredential(ctx, at)
}
