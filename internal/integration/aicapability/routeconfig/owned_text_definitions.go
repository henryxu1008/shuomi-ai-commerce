package routeconfiguration

import (
	"context"
	"errors"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (s *PlatformChannels) addOwnedReferences(ctx context.Context, org string, refs map[d.ModelBindingReference]bool) error {
	if org == "" || s.OwnedTextOrganization() != org {
		return nil
	}
	owner := s.Catalog.Managed
	if owner == nil || owner.Registrations == nil {
		return d.ErrUnavailable
	}
	registrations, err := owner.Registrations.Registrations(ctx, org)
	if err != nil {
		return err
	}
	for _, reg := range registrations {
		if reg.OrganizationID != org {
			return d.ErrUnavailable
		}
		a, e := s.readOwnedAccount(ctx, org, reg.ConnectionID)
		if errors.Is(e, d.ErrNeedsConfiguration) || errors.Is(e, credential.ErrNotFound) {
			continue
		}
		if e != nil {
			return e
		}
		for _, m := range a.drafts.Models {
			proof, e := s.ownedTextEvidence(ctx, a.target(m), nil)
			if errors.Is(e, d.ErrNotFound) {
				continue
			}
			if e != nil {
				return e
			}
			ref := d.OwnedTextReference(org, reg.ConnectionID, m.Model, m.Version, proof.Version)
			if ref.ID == "" {
				return d.ErrUnavailable
			}
			refs[ref] = true
		}
	}
	return nil
}

// A model tested against enterprise credentials is purpose-limited. Resolve
// the complete current proof again for selection and every subsequent use.
func (s *PlatformChannels) ownedDefinitions(ctx context.Context, org, conn, version string, ref d.ModelBindingReference, explicit bool) (modelDefinitions, error) {
	r := modelDefinitions{billingMode: ai.ModelUsageOnly, reason: "MODEL_EVIDENCE_MISSING"}
	if !explicit {
		r.reason = "OPEN_CONSUMER_MISSING"
		return r, nil
	}
	if org == "" || s.OwnedTextOrganization() != org {
		return r, nil
	}
	a, e := s.readOwnedAccount(ctx, org, conn)
	if errors.Is(e, d.ErrNeedsConfiguration) || errors.Is(e, credential.ErrNotFound) || errors.Is(e, d.ErrNotFound) {
		return r, nil
	}
	if e != nil {
		return r, e
	}
	for _, m := range a.drafts.Models {
		if m.Version != version {
			continue
		}
		t := a.target(m)
		proof, e := s.ownedTextEvidence(ctx, t, nil)
		if errors.Is(e, d.ErrNotFound) {
			return r, nil
		}
		if e != nil {
			return r, e
		}
		if ref != d.OwnedTextReference(org, conn, m.Model, m.Version, proof.Version) {
			return r, nil
		}
		r.label, r.model, r.publication = a.registration.Name, m.Model, proof.Version
		return s.buildTextDefinitions(org, d.PlatformTextModel{Version: ref.Version}, t, r, &proof)
	}
	return r, nil
}

// CommerceTextReference locates the matching ordinary evidence without
// enumerating other channels or using the action receipt as a text proof.
func (c *SharedCatalog) CommerceTextReference(ctx context.Context, org string, e d.CommerceActionConfiguration) (d.ModelBindingReference, error) {
	var empty d.ModelBindingReference
	if c == nil || c.Platform == nil || c.Platform.OwnedTextOrganization() != org {
		return empty, d.ErrNeedsConfiguration
	}
	a, err := c.Platform.readOwnedAccount(ctx, org, e.ConnectionID)
	if err != nil {
		return empty, err
	}
	for _, m := range a.drafts.Models {
		if m.Version != e.ModelVersion || m.Model != e.Model {
			continue
		}
		proof, err := c.Platform.ownedTextEvidence(ctx, a.target(m), nil)
		if err != nil {
			return empty, err
		}
		ref := d.OwnedTextReference(org, e.ConnectionID, m.Model, m.Version, proof.Version)
		if ref.ID != "" {
			return ref, nil
		}
	}
	return empty, d.ErrNeedsConfiguration
}
