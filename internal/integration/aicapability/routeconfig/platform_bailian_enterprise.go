package routeconfiguration

import (
	"context"
	"errors"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

func (s *PlatformChannels) BailianEnterpriseOrganization() string {
	if s.TextTests == nil || !s.TextTests.cfg.BailianEnterpriseText || s.FixedMiniPurposes == nil || !s.FixedMiniPurposes.Valid() {
		return ""
	}
	return s.FixedMiniPurposes.OrganizationID
}

func (s *PlatformChannels) listBailianEnterprise(ctx context.Context, v *PlatformChannelView) error {
	conn := v.Connection.ConnectionID
	org := s.BailianEnterpriseOrganization()
	if org != "" {
		v.BailianEnterpriseText = v.TextProvider != nil || slices.Contains(s.TextTests.cfg.Accounts, TextTestAccount{conn, "bailian", v.Connection.Revision})
	}
	pub, rev, err := s.read(ctx, conn)
	if errors.Is(err, d.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	v.Publication, v.Revision = &pub, rev
	// A stale publication must remain visible so its grants can be withdrawn.
	v.BailianEnterpriseText = true
	for _, model := range pub.TextModels {
		if proof, ready := s.enterpriseTextPurposes(ctx, org, conn, model); ready {
			v.VerifiedPurposes = append(v.VerifiedPurposes, proof)
			v.VerifiedTextModels = append(v.VerifiedTextModels, model.Model)
		}
	}
	return nil
}

func (s *PlatformChannels) enterpriseTextReady(ctx context.Context, org, conn string, model d.PlatformTextModel) bool {
	_, ready := s.enterpriseTextPurposes(ctx, org, conn, model)
	return ready
}

// Project only the current qualified consumers of this registered model.
// Account-wide probe availability and generic test results are not purpose evidence.
func (s *PlatformChannels) enterpriseTextPurposes(ctx context.Context, org, conn string, model d.PlatformTextModel) (VerifiedPlatformPurpose, bool) {
	var proof VerifiedPlatformPurpose
	if org == "" || s.FixedMiniPurposes == nil || org != s.FixedMiniPurposes.OrganizationID {
		return proof, false
	}
	defs, e := s.resolveTextModel(ctx, org, conn, model)
	if e != nil || defs.enterpriseModelVersion == "" {
		return proof, false
	}
	q, e := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryText, model.Reference(conn), defs)
	if e != nil || !q.Ready || !q.PlainChatReady {
		return proof, false
	}
	proof.Model, proof.PlainChatReady = model.Model, q.PlainChatReady
	for _, op := range []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision} {
		if _, ok := q.TextProfiles[string(op)]; ok {
			proof.Purposes = append(proof.Purposes, op)
		}
	}
	return proof, true
}

// PublishBailianEnterprise changes only the grants of a service-linked model.
func (s *PlatformChannels) PublishBailianEnterprise(ctx context.Context, actor, key string, in PlatformPublishInput, authorize func(context.Context) bool) (d.Revision, error) {
	if authorize == nil || !authorize(ctx) {
		return d.Revision{}, ErrModelQueryForbidden
	}
	if in.ExpectedConnectionRevision <= 0 || in.RegisteredText || in.ModelAction != "" || in.CapabilityProfile != "" || in.TextModel == nil || in.TextModel.PriceID == "" {
		return d.Revision{}, d.ErrInvalid
	}
	return s.publish(ctx, actor, key, in, authorize)
}

func (s *PlatformChannels) publishBailianGrant(ctx context.Context, reader d.CredentialReader, in PlatformPublishInput, revision string) (d.Payload, error) {
	tx, ok := reader.(priceTransaction)
	if !ok {
		return d.Payload{}, d.ErrUnavailable
	}
	conn := in.Channel.ConnectionID
	reg, m, e := tx.LockPlatformSettingsOrigin(ctx, conn)
	if e != nil || m.Revision != in.ExpectedConnectionRevision || !registeredBailianDraftAccount(reg, m, conn) {
		return d.Payload{}, d.ErrConflict
	}
	pub, rev, e := readPlatformChannel(ctx, tx, conn)
	if e != nil || rev != in.ExpectedRevision {
		return d.Payload{}, d.ErrConflict
	}
	for _, model := range pub.TextModels {
		if model.Model != in.TextModel.Model || model.PriceID != in.TextModel.PriceID {
			continue
		}
		for _, org := range in.TextModel.Organizations {
			if !slices.Contains(model.Organizations, org) && !s.enterpriseTextReady(ctx, org, conn, model) {
				return d.Payload{}, d.ErrNeedsConfiguration
			}
		}
		if e := pub.SetTextModel(*in.TextModel, revision); e != nil {
			return d.Payload{}, e
		}
		return d.Payload{PlatformChannel: &pub}, pub.Validate(conn)
	}
	return d.Payload{}, d.ErrNeedsConfiguration
}

func (s *PlatformChannels) bailianDefinitions(ctx context.Context, org, conn string, model d.PlatformTextModel, reg credential.Registration, r modelDefinitions) (modelDefinitions, error) {
	r.label = reg.Name
	if r.optionalScope != (d.Scope{}) || org == "" || org != s.BailianEnterpriseOrganization() || model.PriceID == "" || model.ProductPlanningContract != "" || model.ProjectSellingPointsContract != "" {
		return r, nil
	}
	t, e := s.textTestTarget(ctx, conn, model.Model)
	if e != nil || t.source != providerpreset.PlatformBailianTextSetup || s.TextTests.eligible(t, s.Catalog.now()) != "" {
		return r, nil
	}
	return s.enterpriseTextDefinitions(org, model, t, r)
}

func (s *PlatformChannels) enterpriseTextDefinitions(org string, model d.PlatformTextModel, t textTestTarget, r modelDefinitions) (modelDefinitions, error) {
	return s.buildTextDefinitions(org, model, t, r, nil)
}
func (s *PlatformChannels) buildTextDefinitions(org string, model d.PlatformTextModel, t textTestTarget, r modelDefinitions, proof *ownedTextProof) (modelDefinitions, error) {
	conn := t.meta.ConnectionID
	// Inherit the two deployed consumers' prompt contracts and ceilings, never
	// the anchor's provider, credentials, evidence or rates.
	c := s.Catalog.Catalog
	for _, op := range []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision} {
		scope := d.Scope{OrganizationID: org, Capability: string(op)}
		if s.Catalog.PurposeEnabled == nil || !s.Catalog.PurposeEnabled(org, op) {
			return r, nil
		}
		for _, id := range c.Candidates(scope) {
			anchor := c.definitions[scope][id]
			if anchor.Text == nil || !anchor.Text.ShapeProfile().OfficialMiniTextShape() || anchor.Text.Profile.Currency != "USD" {
				continue
			}
			src := anchor.Text.Profile
			p := ai.ModelProfile{ClientName: model.Reference(conn).ID, ConnectionID: conn, ProviderID: t.meta.Provider, ModelID: t.model, AdapterKind: string(governed.AdapterOpenAICompatible), AdapterPolicyVersion: ai.PlatformBailianTextPolicy,
				BillingMode: ai.ModelPlatformPoints, Currency: "USD", UsageMappingVersion: ai.ReferenceTextTotalsV1, RoutingPolicyVersion: src.RoutingPolicyVersion, PromptVersion: src.PromptVersion, OutputSchemaVersion: src.OutputSchemaVersion,
				MaximumPromptTokens: src.MaximumPromptTokens, MaximumCompletionTokens: src.MaximumCompletionTokens, MaximumInputBytes: src.MaximumInputBytes, MaximumOutputBytes: src.MaximumOutputBytes, DeadlineBound: src.DeadlineBound}
			manufacturer := "qwen"
			if t.preset {
				desc, ok := providerpreset.PlatformTextProfile(t.meta.Channel)
				if !ok || t.meta.Provider != desc.BillingService || t.meta.BaseURL != desc.BaseURL() || t.meta.Region != desc.Region {
					return r, nil
				}
				manufacturer = desc.BillingService
				p.AdapterKind, p.AdapterPolicyVersion = desc.Protocol, providerpreset.PresetTextPolicy
				p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints}
			} else if t.enterpriseOpenAI {
				manufacturer = "openai"
				p.AdapterKind, p.AdapterPolicyVersion, p.UsageMappingVersion = string(governed.AdapterOpenAIResponses), ai.PlatformOpenAITextPolicy, "openai-text-v1"
				p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints}
			}
			credentialOwner := credential.PlatformOwner
			if proof != nil {
				if t.meta.OrganizationID != org || !t.meta.OwnedTextAccount() || proof.MaxInput < 1 {
					return r, d.ErrNeedsConfiguration
				}
				ref := d.OwnedTextReference(org, conn, t.model, t.version, proof.Version)
				p.ClientName, model.Version = ref.ID, ref.Version
				p.BillingMode, p.Currency, p.PlatformTextLimits = ai.ModelUsageOnly, "", ai.TextPurposeSpendLimits{}
				p.MaximumPromptTokens = min(p.MaximumPromptTokens, proof.MaxInput)
				p.OwnedTextEvidence, p.OwnedTextSnapshot = proof.Version, proof.Snapshot
				if t.meta.Channel == credential.EnterpriseBailianCatalog {
					p.OwnedInferenceDigest = governed.EndpointIdentityDigest(ownedInferenceBase(t.meta))
				}
				credentialOwner = ""
			}
			policy := governed.RoutePolicy{Profile: p, AdmittedCredentialVersion: t.meta.Reference, AdmittedEndpointIdentityDigest: t.meta.EndpointDigest, PlatformTextOrganization: org}
			r.values = append(r.values, Definition{Scope: scope, CredentialOwner: credentialOwner, ConnectionID: conn, ConnectionProvider: t.meta.Provider, ConnectionEndpoint: t.meta.BaseURL,
				Manufacturer: manufacturer, Region: t.meta.Region, ServiceType: "standard-sync", Channel: t.meta.Channel, PriceID: model.PriceID, ReferenceVersion: model.Version, BoundEvidenceVersion: t.version, MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints, Text: &policy})
			break
		}
	}
	if len(r.values) == 2 {
		r.reason = ""
		r.enterpriseModelVersion = t.version
	}
	return r, nil
}

// Only the existing USD task budget needs FX. The point ledger prices actual
// prompt and completion totals directly from the frozen native CNY tariff.
func bindBailianCost(p *ai.ModelProfile, rows []d.PublishedFXRate, now time.Time) bool {
	var fx d.PublishedFXRate
	for _, f := range rows {
		if f.Currency != "USD" || now.Before(f.EffectiveFrom) || !now.Before(f.EffectiveUntil) {
			continue
		}
		if fx.Version != "" {
			return false
		}
		fx = f
	}
	n := fx.CNYMicrosPerCurrencyUnit
	if n <= 0 || n > 1e12 || fx.Version == "" {
		return false
	}
	ceil := func(v int64) int64 {
		if v <= 0 || v > 1e12 {
			return 0
		}
		return (v*1000000 + n - 1) / n
	}
	p.InputMicrosPerMillion = ceil(p.OfficialTariff.Rates.InputText)
	p.OutputMicrosPerMillion = ceil(p.OfficialTariff.Rates.OutputText)
	if p.AdapterPolicyVersion == ai.PlatformPresetTextPolicy {
		p.CostPricingVersion = ai.ScopedCommandID("cost-", "preset-usd-budget-v1", p.ConnectionID, p.OfficialTariff.PriceVersion, fx.Version)
		return p.PlatformPresetText()
	}
	p.CostPricingVersion = ai.ScopedCommandID("cost-", "bailian-usd-budget-v1", p.ConnectionID, p.OfficialTariff.PriceVersion, fx.Version)
	if p.AdapterPolicyVersion == ai.SharedChatVisionPolicy {
		return p.InputMicrosPerMillion > 0 && p.OutputMicrosPerMillion > 0
	}
	return p.PlatformBailianText()
}
