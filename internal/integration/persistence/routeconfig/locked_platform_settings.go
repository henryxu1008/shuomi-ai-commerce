package routeconfigstore

import (
	"context"
	"errors"

	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	cs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
)

// Lock and read only public facts on the already borrowed transaction.
func (s *Store) LockPlatformSettingsOrigin(ctx context.Context, id string) (c.Registration, c.Metadata, error) {
	var r c.Registration
	var m c.Metadata
	if err := s.LockPlatformSelection(ctx, id); err != nil {
		return r, m, err
	}
	public, err := cs.New(s.db, nil)
	if err != nil {
		return r, m, d.ErrUnavailable
	}
	r, err = public.Registration(ctx, c.PlatformOwner, id)
	if err == nil {
		m, err = public.Metadata(ctx, c.PlatformOwner, id)
	}
	if errors.Is(err, c.ErrNotFound) {
		return r, m, d.ErrConflict
	}
	if err != nil {
		return r, m, d.ErrUnavailable
	}
	return r, m, nil
}
