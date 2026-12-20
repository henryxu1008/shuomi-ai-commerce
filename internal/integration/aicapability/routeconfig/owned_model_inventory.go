package routeconfiguration

import (
	"context"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// OwnedModelInventory keeps registered names visible after disablement,
// loss of the stored key or expiry of the test window. It never constructs
// an actionable account, reads test receipts or returns operation metadata.
func (s *PlatformChannels) OwnedModelInventory(ctx context.Context, org string, rows []cred.ManagedConnection, active map[string]OwnedTextProvider) map[string][]ModelAbilities {
	if org == "" || org == cred.PlatformOwner || org != s.OwnedTextOrganization() || !s.Management.CanRegister() || s.Reader == nil || s.Catalog == nil || s.Catalog.Managed == nil {
		return nil
	}
	owner := s.Catalog.Managed
	now, cfg := time.Now(), s.TextTests.cfg
	if owner.Registrations == nil || owner.Metadata == nil || !cfg.From.Before(cfg.Until) || now.Before(cfg.From) {
		return nil
	}
	out := map[string][]ModelAbilities{}
	for _, row := range rows {
		conn := row.ConnectionID
		if _, ok := active[conn]; ok || row.OrganizationID != org || row.Registration == nil || row.Enabled && row.KeyPresent && now.Before(cfg.Until) {
			continue
		}
		m := platformAccountMetadata(row)
		if !s.inventoryRegistration(*row.Registration, m) {
			continue
		}
		reg, err := owner.Registrations.Registration(ctx, org, conn)
		if err != nil || reg != *row.Registration {
			continue
		}
		current, err := owner.Metadata.Metadata(ctx, org, conn)
		if err != nil || current != m {
			continue
		}
		scope := d.OwnedTextDraftScope(org, conn, reg.Template)
		head, err := s.Reader.Current(ctx, scope)
		if err != nil {
			continue
		}
		drafts, err := enterpriseBailianDraftsFromRevision(head, scope, conn)
		if err != nil {
			continue
		}
		ids := make([]string, 0, len(drafts.Models))
		for _, draft := range drafts.Models {
			// Disabling or rotating a key advances the credential revision.
			// Old names remain registered, but hints use only the current revision.
			if draft.CredentialRevision <= m.Revision {
				ids = append(ids, draft.Model)
			}
		}
		hints := s.localCategoryHints(ctx, m, ids)
		for _, id := range ids {
			h := hints[id]
			if reg.Template == cred.GRSaiImageTemplate {
				h.Text, h.Vision = false, false
			}
			abilities := directoryAbilities(h.Text, h.Vision, h.Generation, h.Editing)
			if abilities == nil {
				abilities = []string{}
			}
			out[conn] = append(out[conn], ModelAbilities{Model: id, Abilities: abilities})
		}
	}
	return out
}

func (s *PlatformChannels) inventoryRegistration(reg cred.Registration, m cred.Metadata) bool {
	if reg.Revision < 1 || m.Revision < 1 || m.Revision >= 1<<62 || !reg.Matches(m) {
		return false
	}
	cfg := s.TextTests.cfg
	switch reg.Template {
	case cred.OfficialMiniTemplate:
		return cfg.OpenAIEnterpriseText
	case cred.EnterpriseBailianCatalog:
		return cfg.BailianEnterpriseText && m.Account == "default" && s.Management.CanRegisterEnterpriseBailian(m.OrganizationID)
	case cred.GRSaiImageTemplate:
		return s.OwnedGRSaiImageRegistration && m.Region == "global" && m.BaseURL == ai.GRSaiProductImageBaseURL && cfg.ModelPins["grsaiapi.com"] != "" && governed.ValidPlatformPresetPins(cfg.ModelPins)
	default:
		_, ok := providerpreset.PlatformTextProfile(reg.Template)
		return ok && !providerpreset.IsPlatformTextSetup(reg.Template) && s.Management.CanRegisterPreset(m.OrganizationID, reg.Template)
	}
}
