package routeconfiguration

import (
	"context"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"time"
)

func (c *SharedCatalog) GenerationImages(ctx context.Context, org string, refresh bool) ([]d.AbilityImageOption, error) {
	if c == nil || c.Platform == nil {
		return nil, d.ErrUnavailable
	}
	return c.defaultImages(ctx, org, "generation", refresh)
}

func (c *SharedCatalog) EditingImages(ctx context.Context, org string, refresh bool) ([]d.AbilityImageOption, error) {
	if !c.ManualProductImagesEnabled(org) || c.Platform == nil {
		return nil, nil
	}
	return c.defaultImages(ctx, org, "editing", refresh)
}

func (c *SharedCatalog) defaultImages(ctx context.Context, org, ability string, refresh bool) ([]d.AbilityImageOption, error) {
	rows, err := c.Platform.admittedMedia(ctx, org, ability, refresh)
	if err != nil {
		return nil, err
	}
	options := make([]d.AbilityImageOption, 0, len(rows))
	for _, r := range rows {
		if o, ok := c.Platform.qualifiedImageOption(ctx, r); ok {
			options = append(options, o)
		}
	}
	return options, nil
}

// Publication borrows the existing transaction and revalidates only the
// chosen owner under the same lock used by credential and grant mutations.
// Neither a provider test nor a remote rate lookup may run in this path.
func (c *SharedCatalog) LockGenerationImage(ctx context.Context, tx d.CredentialReader, org string, ref d.ModelBindingReference) (d.AbilityImageOption, error) {
	return c.lockDefaultImage(ctx, tx, org, ref, "generation")
}

func (c *SharedCatalog) LockEditingImage(ctx context.Context, tx d.CredentialReader, org string, ref d.ModelBindingReference) (d.AbilityImageOption, error) {
	if !c.ManualProductImagesEnabled(org) {
		return d.AbilityImageOption{}, d.ErrNotFound
	}
	return c.lockDefaultImage(ctx, tx, org, ref, "editing")
}

func (c *SharedCatalog) lockDefaultImage(ctx context.Context, tx d.CredentialReader, org string, ref d.ModelBindingReference, ability string) (d.AbilityImageOption, error) {
	var none d.AbilityImageOption
	if d.ImageBindingAbility(ref.ID) != ability {
		return none, d.ErrConflict
	}
	reader, ok := tx.(d.CurrentReader)
	if !ok || c == nil || c.Platform == nil {
		return none, d.ErrUnavailable
	}
	s := c.Platform
	rows, err := s.admittedMedia(ctx, org, ability, false)
	if err != nil {
		return none, err
	}
	for _, r := range rows {
		option, ok := s.qualifiedImageOption(ctx, r)
		if !ok || option.BindingID != ref.ID || option.RevisionID != ref.Version {
			continue
		}
		conn := option.Profile.ConnectionID
		var reg cred.Registration
		var meta cred.Metadata
		owned := r.Owner == org
		if owned {
			lock, ok := tx.(interface {
				LockRegisteredChatCredential(context.Context, string, string) (cred.Registration, cred.Metadata, error)
			})
			if !ok {
				return none, d.ErrUnavailable
			}
			reg, meta, err = lock.LockRegisteredChatCredential(ctx, org, conn)
		} else {
			lock, ok := tx.(interface {
				LockPlatformSettingsOrigin(context.Context, string) (cred.Registration, cred.Metadata, error)
			})
			if !ok {
				return none, d.ErrUnavailable
			}
			reg, meta, err = lock.LockPlatformSettingsOrigin(ctx, conn)
		}
		if err != nil {
			return none, err
		}
		if reg != r.Registration || meta != r.Target.meta {
			return none, d.ErrConflict
		}
		locked := *s
		locked.Reader = reader
		t, err := locked.abilityTarget(ctx, org, conn, r.Target.model, ability, owned)
		if err != nil || t != r.Target {
			return none, d.ErrConflict
		}
		p := s.TextTests
		if !owned {
			list, _, e := currentAbilities(ctx, reader, conn)
			if e != nil {
				return none, e
			}
			granted := false
			for _, grant := range list.Grants {
				if grant == r.Grant {
					granted = true
					break
				}
			}
			if !granted || !p.cfg.unifiedAccount(meta, time.Now()) {
				return none, d.ErrConflict
			}
		}
		proof, err := locked.abilityProof(ctx, t, &r.Rate)
		if err != nil {
			return none, err
		}
		now := time.Now()
		rate, valid := p.rates.CurrentAbility(meta.Provider, t.model, t.ability, now)
		if !valid || rate != r.Rate || proof != r.Proof || !now.Before(p.cfg.Until) || !rate.ValidBefore.IsZero() && !now.Before(rate.ValidBefore) {
			return none, d.ErrConflict
		}
		if t.controlledImage() {
			current, ok := s.qualifiedImageOption(ctx, r)
			if !ok || current.RevisionID != option.RevisionID || s.openAIImageStopped(ctx, meta) {
				return none, d.ErrConflict
			}
		}
		return option, nil
	}
	return none, d.ErrConflict
}
