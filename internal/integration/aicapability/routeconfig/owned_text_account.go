package routeconfiguration

import (
	"context"
	"errors"
	"net/http"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

func (s *PlatformChannels) OwnedTextOrganization() string {
	if s == nil || s.TextTests == nil || !s.TextTests.cfg.OwnedText || !s.TextTests.cfg.UnifiedText || s.ProjectID == "" || s.ProjectID != s.TextTests.cfg.Operator.Project {
		return ""
	}
	return s.PresetEnterpriseOrganization()
}
func (s *PlatformChannels) OwnedPresetTransport() http.RoundTripper {
	if s.OwnedTextOrganization() == "" {
		return nil
	}
	return s.TextTests.ownedTransport()
}
func (p *TextTests) ownedTransport() http.RoundTripper { return p.ownedPresetTransport }
func ownedInferenceBase(m credential.Metadata) string {
	if m.OwnedGRSaiImageAccount() {
		// The registered image identity has a fixed bare origin, while
		// the shared image adapter binds the canonical /v1 base.
		return credential.GRSaiResponsesBaseURL
	}
	if !m.OwnedTextAccount() {
		return ""
	}
	if m.Channel == credential.EnterpriseBailianCatalog {
		return credential.EnterpriseBailianInferenceBase(m.BaseURL)
	}
	return m.BaseURL
}
func (p *TextTests) resolveOwned(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	reader, ok := p.secrets.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	})
	now := time.Now()
	if !ok || !p.cfg.OwnedText || now.Before(p.cfg.From) || !now.Before(p.cfg.Until) || !m.OwnedTextAccount() {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return reader.ResolveOwnedText(ctx, m)
}

func (p *TextTests) ownedGRSaiWindow(now time.Time) bool {
	return p != nil && p.cfg.OwnedText && p.cfg.UnifiedText && !now.Before(p.cfg.From) && now.Before(p.cfg.Until) &&
		p.cfg.ModelPins["grsaiapi.com"] != "" && governed.ValidPlatformPresetPins(p.cfg.ModelPins)
}

// CanRegisterOwnedGRSaiImage does not activate the original, separately
// approved asynchronous product image workflow or the China endpoint.
func (s *PlatformChannels) CanRegisterOwnedGRSaiImage(org string) bool {
	return s != nil && org != "" && s.OwnedGRSaiImageRegistration && org == s.OwnedTextOrganization() &&
		s.Management.CanRegister() && s.TextTests.ownedGRSaiWindow(time.Now())
}

func (p *TextTests) resolveOwnedGRSaiImage(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	if !p.ownedGRSaiWindow(time.Now()) || !m.OwnedGRSaiImageAccount() {
		return credential.Secret{}, credential.ErrUnavailable
	}
	reader, ok := p.secrets.(interface {
		ResolveOwnedGRSaiImage(context.Context, credential.Metadata) (credential.Secret, error)
	})
	if !ok {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return reader.ResolveOwnedGRSaiImage(ctx, m)
}

func (s *PlatformChannels) ownedAccount(reg credential.Registration, m credential.Metadata, now time.Time) bool {
	if reg.Template == credential.GRSaiImageTemplate {
		return reg.Revision > 0 && m.OwnedGRSaiImageAccount() && reg.Matches(m) && s.CanRegisterOwnedGRSaiImage(m.OrganizationID)
	}
	if !m.OwnedTextAccount() || m.OrganizationID != s.OwnedTextOrganization() || reg.Revision < 1 || !reg.Matches(m) || s.Management == nil {
		return false
	}
	cfg := s.TextTests.cfg
	if now.Before(cfg.From) || !now.Before(cfg.Until) {
		return false
	}
	switch reg.Template {
	case credential.OfficialMiniTemplate:
		return cfg.OpenAIEnterpriseText && s.Management.CanRegister()
	case credential.EnterpriseBailianCatalog:
		return cfg.BailianEnterpriseText && s.Management.CanRegisterEnterpriseBailian(m.OrganizationID)
	default:
		_, ok := providerpreset.PlatformTextProfile(reg.Template)
		return ok && reg.Template == m.Channel && s.Management.CanRegisterPreset(m.OrganizationID, reg.Template)
	}
}

func (s *PlatformChannels) commerceActionAccount(reg credential.Registration, m credential.Metadata) bool {
	if !s.OwnedCommerceActionEnabled(m.OrganizationID) || !m.OwnedTextAccount() {
		return false
	}
	if m.Provider == "openai" {
		return reg.Template == credential.OfficialMiniTemplate && m.BaseURL == credential.OfficialOpenAIBaseURL && reg.Revision > 0 && reg.Matches(m)
	}
	return m.Provider != "" && m.Provider == boundedCommerceProvider(m.Channel) && s.ownedAccount(reg, m, time.Now())
}

func (s *PlatformChannels) configurationAccount(reg credential.Registration, m credential.Metadata, now time.Time) bool {
	return s.ownedAccount(reg, m, now) || s.commerceActionAccount(reg, m)
}

type ownedTextAccount struct {
	meta         credential.Metadata
	registration credential.Registration
	drafts       d.EnterpriseBailianModelDrafts
	revision     string
}

func (s *PlatformChannels) readOwnedAccount(ctx context.Context, org, conn string) (ownedTextAccount, error) {
	return s.readOwnedAccountWith(ctx, org, conn, s.ownedAccount)
}

func (s *PlatformChannels) readCommerceActionAccount(ctx context.Context, org, conn string) (ownedTextAccount, error) {
	return s.readOwnedAccountWith(ctx, org, conn, func(reg credential.Registration, m credential.Metadata, _ time.Time) bool {
		return s.commerceActionAccount(reg, m)
	})
}

func (s *PlatformChannels) readConfigurationAccount(ctx context.Context, org, conn string) (ownedTextAccount, error) {
	return s.readOwnedAccountWith(ctx, org, conn, s.configurationAccount)
}

func (s *PlatformChannels) readOwnedAccountWith(ctx context.Context, org, conn string, admit func(credential.Registration, credential.Metadata, time.Time) bool) (ownedTextAccount, error) {
	var a ownedTextAccount
	if org == "" || org != s.OwnedTextOrganization() && !s.OwnedCommerceActionEnabled(org) || !credential.IsRegisteredConnection(conn) || s.Reader == nil || s.Catalog == nil || s.Catalog.Managed == nil {
		return a, d.ErrNeedsConfiguration
	}
	owner := s.Catalog.Managed
	reg, e := owner.Registrations.Registration(ctx, org, conn)
	if e != nil {
		return a, e
	}
	m, e := owner.Metadata.Metadata(ctx, org, conn)
	if e != nil {
		return a, e
	}
	if m.OrganizationID != org || m.ConnectionID != conn || !admit(reg, m, time.Now()) {
		return a, d.ErrNeedsConfiguration
	}
	a.registration, a.meta, a.revision = reg, m, d.NoRevision
	scope := d.OwnedTextDraftScope(org, conn, reg.Template)
	r, e := s.Reader.Current(ctx, scope)
	if errors.Is(e, d.ErrNotFound) {
		return a, nil
	}
	if e != nil {
		return a, e
	}
	drafts, e := enterpriseBailianDraftsFromRevision(r, scope, conn)
	if e != nil {
		return a, e
	}
	a.drafts, a.revision = *drafts, r.ID
	return a, nil
}
func (a ownedTextAccount) target(m d.EnterpriseBailianModelDraft) textTestTarget {
	reg := a.registration
	_, preset := providerpreset.PlatformTextProfile(reg.Template)
	return textTestTarget{meta: a.meta, registration: reg.Revision, source: reg.Template, model: m.Model, version: m.Version, preset: preset, enterpriseOpenAI: reg.Template == credential.OfficialMiniTemplate}
}
func (s *PlatformChannels) ownedTextTarget(ctx context.Context, org, conn, model string) (textTestTarget, error) {
	a, e := s.readOwnedAccount(ctx, org, conn)
	if e != nil {
		return textTestTarget{}, e
	}
	return a.modelTarget(model)
}

func (a ownedTextAccount) modelTarget(model string) (textTestTarget, error) {
	for _, m := range a.drafts.Models {
		if m.Model == model && ai.ValidRegisteredPlatformTextModel(model) {
			return a.target(m), nil
		}
	}
	return textTestTarget{}, d.ErrNotFound
}

type OwnedTextModel struct {
	d.EnterpriseBailianModelDraft
	Ready                    bool     `json:"ready"`
	TextReplyReused          bool     `json:"textReplyReused,omitempty"`
	Abilities                []string `json:"abilities,omitempty"`
	CommerceActionVerified   bool     `json:"commerceActionVerified,omitempty"`
	CommerceActionCurrent    bool     `json:"commerceActionCurrent,omitempty"`
	CommerceDocumentsPending bool     `json:"commerceDocumentsPending,omitempty"`
	CommerceCapacityVerified bool     `json:"commerceCapacityVerified,omitempty"`
}
type OwnedTextProvider struct {
	PendingAbilityPrices []PendingAbilityPrice `json:"pendingAbilityPrices,omitempty"`
	*PlatformTextProvider
	Revision                  string           `json:"revision"`
	CanRegister               bool             `json:"canRegister"`
	Models                    []OwnedTextModel `json:"models"`
	CommerceActionTestOnly    bool             `json:"commerceActionTestOnly,omitempty"`
	CommerceActionTestEnabled bool             `json:"commerceActionTestEnabled,omitempty"`
}

func (s *PlatformChannels) OwnedTextProviders(ctx context.Context, org string, rows []credential.ManagedConnection) (map[string]OwnedTextProvider, error) {
	providers := map[string]OwnedTextProvider{}
	if org == "" || org != s.OwnedTextOrganization() && !s.OwnedCommerceActionEnabled(org) {
		return providers, nil
	}
	for _, row := range rows {
		if row.OrganizationID != org || row.Registration == nil || !row.Enabled || !row.KeyPresent {
			continue
		}
		a, e := s.readConfigurationAccount(ctx, org, row.ConnectionID)
		if errors.Is(e, d.ErrNeedsConfiguration) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if a.meta.Revision != row.Revision || a.registration != *row.Registration {
			return nil, d.ErrConflict
		}
		legacy, commerce := s.ownedAccount(a.registration, a.meta, time.Now()), s.commerceActionAccount(a.registration, a.meta)
		if !legacy && !commerce {
			continue
		}
		v := OwnedTextProvider{PlatformTextProvider: describeTextAccount(a.meta), Revision: a.revision, CanRegister: len(a.drafts.Models) < d.EnterpriseBailianModelDraftLimit, Models: []OwnedTextModel{}, CommerceActionTestOnly: commerce && !legacy, CommerceActionTestEnabled: commerce}
		models := make([]categoryModel, 0, len(a.drafts.Models))
		for _, m := range a.drafts.Models {
			model := OwnedTextModel{EnterpriseBailianModelDraft: m}
			var known *d.ModelQualification
			if commerce {
				q, current, err := s.commerceActionSelection(ctx, a, m)
				if err != nil {
					return nil, err
				}
				// An eligible strict test is not normal-chat readiness or a
				// certified capacity. No existing media/ordinary test is opened.
				known = &q
				model.CommerceActionVerified = q.BoundEvidenceVersion != ""
				model.CommerceCapacityVerified = q.Ready && q.CommerceConfiguration != nil
				model.CommerceActionCurrent = current
				model.CommerceDocumentsPending = model.CommerceActionVerified
				if model.CommerceCapacityVerified && (!current || q.CommerceConfiguration.SchemaVersion == ai.CommerceDecisionSchemaV2) {
					_, _, available := s.Catalog.CommerceExecutionDocumentsCurrent(*q.CommerceConfiguration)
					model.CommerceDocumentsPending = !available
				}
				if model.CommerceActionVerified && !legacy {
					model.Abilities = []string{"text"}
					if model.CommerceDocumentsPending {
						select {
						case s.TextTests.commerceHints <- commerceHint{org, row.ConnectionID, m.Model, q.BoundEvidenceVersion}:
						default: // The next authorized list or send preparation can retry.
						}
					}
				}
			}
			if legacy {
				target := a.target(m)
				proof, err := s.ownedTextEvidence(ctx, target, known)
				if err != nil && !errors.Is(err, d.ErrNotFound) {
					return nil, err
				}
				models = append(models, categoryModel{target: target, text: err == nil})
				model.Ready = err == nil
				model.TextReplyReused = proof.replyID != ""
			}
			v.Models = append(v.Models, model)
		}
		if legacy {
			if !row.ReadOnly {
				v.PendingAbilityPrices = s.pendingAbilityPrices(ctx, models)
			}
			categories := s.modelCategories(ctx, models)
			for i := range v.Models {
				v.Models[i].Abilities = categories[v.Models[i].Model]
			}
		}
		providers[row.ConnectionID] = v
	}
	return providers, nil
}
func (s *PlatformChannels) OwnedTextDraft(ctx context.Context, org, actor, member, conn, key string, in *EnterpriseBailianDraftInput, allow func(context.Context) error, selected func() bool) (d.EnterpriseBailianModelDraft, error) {
	var zero d.EnterpriseBailianModelDraft
	if allow == nil || allow(ctx) != nil || org == "" || org != s.OwnedTextOrganization() && !s.OwnedCommerceActionEnabled(org) || s.Writer == nil || !credential.IsRegisteredConnection(conn) {
		return zero, ErrModelQueryForbidden
	}
	if in == nil {
		reg, e := s.Catalog.Managed.Registrations.Registration(ctx, org, conn)
		if e != nil || reg.OrganizationID != org || reg.ConnectionID != conn {
			return zero, d.ErrNotFound
		}
		if org != s.OwnedTextOrganization() && reg.Template != credential.OfficialMiniTemplate {
			return zero, d.ErrNotFound
		}
		scope := d.OwnedTextDraftScope(org, conn, reg.Template)
		rev, e := s.Writer.Receipt(ctx, scope, key)
		if e != nil {
			return zero, e
		}
		return enterpriseBailianDraftReceipt(rev, scope, actor, member, conn, key)
	}
	a, e := s.readConfigurationAccount(ctx, org, conn)
	if e != nil {
		return zero, e
	}
	current := func(c context.Context) error {
		if !s.configurationAccount(a.registration, a.meta, time.Now()) {
			return d.ErrConflict
		}
		return allow(c)
	}
	return writeTextDraft(ctx, s.Writer, org, actor, member, conn, key, *in, current, selected, a.registration.Template)
}
