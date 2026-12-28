package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// Only this server-composed owner opens the additional ability. The HTTP
// layer must still supply a fresh tenant/member/channels.manage authorization.
func (s *PlatformChannels) OwnedCommerceActionEnabled(org string) bool {
	return s != nil && s.TextTests != nil && s.TextTests.ownedCommerceProject != "" && s.ProjectID == s.TextTests.ownedCommerceProject && credential.ValidID(org) && org != credential.PlatformOwner &&
		s.Management.CanRegister() && s.Reader != nil && s.Catalog != nil && s.Catalog.Managed != nil && s.Catalog.Managed.Metadata != nil && s.Catalog.Managed.Registrations != nil
}

func (s *PlatformChannels) ownedCommerceTestActor(ctx context.Context, op PlatformOpenAITextProbeOperator, authorize func(context.Context) bool) bool {
	return ctx != nil && ctx.Err() == nil && s.OwnedCommerceActionEnabled(op.Organization) && op.Project == s.ProjectID && credential.ValidID(op.Actor) && credential.ValidID(op.Member) && authorize != nil && authorize(ctx)
}

func (s *PlatformChannels) ownedCommerceActionTarget(ctx context.Context, org, conn, model string) (textTestTarget, error) {
	if !s.OwnedCommerceActionEnabled(org) {
		return textTestTarget{}, d.ErrNeedsConfiguration
	}
	a, err := s.readCommerceActionAccount(ctx, org, conn)
	if errors.Is(err, credential.ErrNotFound) {
		return textTestTarget{}, d.ErrNotFound
	}
	if err != nil {
		return textTestTarget{}, err
	}
	t, err := a.modelTarget(model)
	if err != nil {
		return t, err
	}
	t.ability = ai.CommerceActionTestAbility
	if !t.enterpriseOpenAI {
		t.ability = ai.CommerceActionTestAbilityV2
	}
	return t, nil
}

// Only a known text inference route is eligible. An image-only registration
// or a broker without a verifiable text tariff cannot dispatch this probe.
func boundedCommerceProvider(channel string) string {
	if channel == providerpreset.PlatformBailianTextSetup || channel == credential.EnterpriseBailianCatalog {
		return "bailian"
	}
	if p, ok := providerpreset.PlatformTextProfile(channel); ok && p.SupportsBoundedCommerce() {
		return p.BillingService
	}
	return ""
}

// The separate fixed Mini and legacy Responses registrations keep their
// original scope. No directory or draft alone enables a platform action.
func (p *TextTests) platformCommerceEnabled(t textTestTarget, at time.Time) bool {
	m := t.meta
	if p == nil || p.ownedCommerceProject == "" || p.ownedCommerceProject != p.cfg.Operator.Project ||
		!p.cfg.EnterpriseRates || m.OrganizationID != credential.PlatformOwner || !m.Enabled || !m.KeyPresent || m != m.WithIdentity() ||
		t.version == "" || t.version == d.NoRevision || t.registration < 1 || p.eligible(t, at) != "" {
		return false
	}
	registered := t.source == "registered-text" && t.registeredScope
	if m.Provider == "openai" {
		return registered && t.enterpriseOpenAI && p.cfg.OpenAIEnterpriseText && m.Channel == credential.OfficialOpenAIChannel &&
			m.BaseURL == credential.OfficialOpenAIBaseURL && m.Region == "global"
	}
	return p.cfg.unifiedAccount(m, at) && m.Provider == boundedCommerceProvider(m.Channel) &&
		(registered && t.preset || m.Channel == providerpreset.PlatformBailianTextSetup && t.source == m.Channel)
}

func (s *PlatformChannels) platformCommerceTarget(ctx context.Context, conn, model string) (textTestTarget, error) {
	t, err := s.textTestTarget(ctx, conn, model)
	if err != nil {
		return t, err
	}
	if !s.TextTests.platformCommerceEnabled(t, s.Catalog.now()) || s.TextTests.ownedCommerceProject != s.ProjectID {
		return textTestTarget{}, d.ErrNeedsConfiguration
	}
	t.ability = ai.CommerceActionTestAbilityV2
	return t, nil
}

// This is only the tested model fact. Qualification must independently
// match an active enterprise grant, tariff and the original Chat limits.
func (s *PlatformChannels) platformCommerceConfiguration(ctx context.Context, conn, model string) (d.ModelQualification, error) {
	t, err := s.platformCommerceTarget(ctx, conn, model)
	if err != nil {
		return d.ModelQualification{}, err
	}
	return s.commerceTestQualification(ctx, t, "")
}

func (p *TextTests) resolveOwnedCommerceAction(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	if p.ownedCommerceProject != "" && m.Provider != "" && m.Provider == boundedCommerceProvider(m.Channel) {
		return p.resolveOwned(ctx, m)
	}
	reader, ok := p.secrets.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	})
	if !ok || p.ownedCommerceProject == "" || !m.OwnedTextAccount() || m.Provider != "openai" || m.BaseURL != credential.OfficialOpenAIBaseURL {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return reader.ResolveOwnedText(ctx, m)
}

func (t textTestTarget) commerceWire(snapshot string) (governed.PlatformTestWire, bool) {
	m := t.meta
	if m.Provider == "openai" {
		return governed.NewOwnedCommerceProtocolTestWire(m.BaseURL, t.model, snapshot, t.ability)
	}
	if t.ability != ai.CommerceActionTestAbilityV2 || snapshot != t.model || m.Provider == "" || m.Provider != boundedCommerceProvider(m.Channel) {
		return governed.PlatformTestWire{}, false
	}
	base := m.BaseURL
	if m.OrganizationID != credential.PlatformOwner {
		base = ownedInferenceBase(m)
	}
	return governed.NewBoundedCommerceTestWire(m.Provider, base, t.model, m.Channel)
}

func (p *TextTests) commerceActionQuote(t textTestTarget, key string, r testrates.Observation, op PlatformOpenAITextProbeOperator, owned bool) (textTestQuote, string) {
	protocol, ok := ai.CommerceProtocolForAbility(t.ability)
	if !ok {
		return textTestQuote{}, "unsupported-protocol"
	}
	m := t.meta
	q := textTestQuote{price: r.Price, currency: describeTextAccount(m).Currency, input: ai.CommerceActionTestInput, output: ai.CommerceActionTestOutput}
	if p.ownedCommerceProject != op.Project || p.ownedCommerceProject == "" || r.Provider != m.Provider || r.Model != t.model || r.EnterpriseMaxInput < q.input || r.ImageCandidate {
		return q, "unsupported-protocol"
	}
	version, policy := ai.OwnedTextTestVersion, protocol.TestPolicy
	if owned {
		if m.OrganizationID != op.Organization || !m.OwnedTextAccount() ||
			m.Provider == "openai" && (!t.enterpriseOpenAI || t.source != credential.OfficialMiniTemplate) ||
			m.Provider != "openai" && (!p.cfg.OwnedText || !p.cfg.UnifiedText || t.source != m.Channel || p.cfg.Operator.Project != op.Project ||
				time.Now().Before(p.cfg.From) || !time.Now().Before(p.cfg.Until)) {
			return q, "unsupported-protocol"
		}
	} else if t.ability != ai.CommerceActionTestAbilityV2 || op != p.cfg.Operator || !p.platformCommerceEnabled(t, time.Now()) {
		return q, "unsupported-protocol"
	} else {
		version, policy = ai.TextTestVersion, ai.PlatformCommerceActionTestPolicy
	}
	if r.Input <= 0 || r.Output <= 0 || r.Cached < 0 || r.Cached > r.Input {
		return q, "price-missing"
	}
	snapshot := r.Snapshot
	if snapshot == "" {
		snapshot = t.model
	}
	if m.Provider == "openai" && (r.ConfirmedSnapshot == "" || r.ConfirmedSnapshot != snapshot || ai.TextTestLimit(m.Provider, snapshot) != ai.TextTestLimit(m.Provider, t.model)) ||
		m.Provider != "openai" && (r.Snapshot != "" || r.ConfirmedSnapshot != "" || !ownedTestEvidence(t, r).CommerceCapacity.CurrentAt(time.Now())) {
		return q, "unsupported-protocol"
	}
	cost, ok := ai.TextTestCost(q.input, q.output, 0, r.Input, r.Output, r.Cached)
	if !ok || cost <= 0 || cost > ai.TestAbilityLimit(m.Provider, t.model, t.ability) {
		return q, "over-limit"
	}
	q.wire, ok = t.commerceWire(snapshot)
	if !ok {
		return q, "unsupported-protocol"
	}
	q.worst = cost
	terms := []any{op, policy, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, r, q.currency, q.input, q.output, q.worst, q.wire.Digest()}
	if !owned {
		terms = append(terms, p.cfg.Version, p.cfg.From, p.cfg.Until, p.cfg.Source)
	}
	raw, _ := json.Marshal(terms)
	q.id = ai.ScopedCommandID("oaip-offer-", version, op.Organization, op.Actor, string(raw))
	return q, ""
}

// OwnedCommerceActionProof is an internal nonsecret fact from a current
// successful receipt. It never turns a short action probe into a certified
// context/output capacity or a qualified route. Failed/unknown later tests
// invalidate an earlier proof through the original AbilityProof owner.
func (s *PlatformChannels) OwnedCommerceActionProof(ctx context.Context, org, connection, model string) (string, error) {
	t, err := s.ownedCommerceActionTarget(ctx, org, connection, model)
	if err != nil {
		return "", err
	}
	_, proof, err := s.currentCommerceReceipt(ctx, t)
	return proof, err
}

func (s *PlatformChannels) currentCommerceReceipt(ctx context.Context, t textTestTarget) (ai.InvocationRecord, string, error) {
	var zero ai.InvocationRecord
	protocol, protocolOK := ai.CommerceProtocolForAbility(t.ability)
	if !protocolOK {
		return zero, "", d.ErrInvalid
	}
	policy := protocol.TestPolicy
	platform := t.meta.OrganizationID == credential.PlatformOwner
	if platform {
		if t.ability != ai.CommerceActionTestAbilityV2 || !s.TextTests.platformCommerceEnabled(t, s.Catalog.now()) {
			return zero, "", nil
		}
		policy = ai.PlatformCommerceActionTestPolicy
	}
	f, ok, err := s.TextTests.ledger.AbilityProof(ctx, t.meta, t.model, t.version, policy, s.ProjectID, t.ability, t.registration)
	if err != nil || !ok {
		return zero, "", err
	}
	q := f.PlatformVerification.TextTest
	model := q.Owned
	if platform {
		op := s.TextTests.cfg.Operator
		if f.TenantID != op.Organization || f.UserID != op.Actor || f.MemberID != op.Member {
			return zero, "", nil
		}
		model = q.PlatformCommerce
	}
	now := s.Catalog.now()
	inference := t.meta.EndpointDigest
	if !platform {
		inference = ownedInferenceSHA(t.meta)
	}
	if model == nil || model.Template != t.source || model.InferenceSHA != inference || !q.ReplyOK || model.Snapshot == "" || now.Before(f.FinishedAt) {
		return zero, "", nil
	}
	usage := "openai-text-v1"
	if t.enterpriseOpenAI {
		if s.TextTests.rates.CommerceSnapshotChanged(t.model, model.CommerceCapacity.PublicModel, model.Snapshot) {
			return zero, "", nil
		}
	} else {
		cap := model.CommerceCapacity
		if !cap.Bounded() || !cap.Valid() || cap.Provider != t.meta.Provider || cap.Channel != t.meta.Channel ||
			cap.EndpointDigest != t.meta.EndpointDigest || cap.InferenceDigest != inference || cap.Snapshot != t.model ||
			cap.Currency != describeTextAccount(t.meta).Currency || cap.SourceSHA != model.SourceSHA {
			return zero, "", nil
		}
		usage = ai.ReferenceTextTotalsV1
	}
	wire, ok := t.commerceWire(model.Snapshot)
	if !ok || f.InputHash != wire.Digest() {
		return zero, "", nil
	}
	raw, _ := json.Marshal([]any{t.meta.Reference, t.meta.EndpointDigest, t.registration, t.model, t.version, model.Snapshot, model.SourceSHA, protocol.Schema, fmt.Sprintf("%x", sha256.Sum256([]byte(protocol.Format))), usage, f.InputHash, f.FinishedAt.Unix(), f.InvocationID})
	return f, ai.ScopedCommandID("ability-", policy, t.meta.OrganizationID, t.meta.ConnectionID, string(raw)), nil
}

func (s *PlatformChannels) commerceActionConfiguration(ctx context.Context, a ownedTextAccount, model d.EnterpriseBailianModelDraft) (d.ModelQualification, error) {
	q, _, err := s.commerceActionSelection(ctx, a, model)
	return q, err
}

func (s *PlatformChannels) commerceActionSelection(ctx context.Context, a ownedTextAccount, model d.EnterpriseBailianModelDraft) (d.ModelQualification, bool, error) {
	// A v2 failure or absence must not invalidate the independent v1 receipt.
	// Prefer the latest contract only after the *whole* qualification is ready.
	latest, err := s.commerceActionConfigurationForAbility(ctx, a, model, ai.CommerceActionTestAbilityV2)
	if err != nil || latest.Ready || a.meta.Provider != "openai" {
		return latest, latest.BoundEvidenceVersion != "", err
	}
	previous, err := s.commerceActionConfigurationForAbility(ctx, a, model, ai.CommerceActionTestAbility)
	if err != nil || previous.Ready || previous.BoundEvidenceVersion != "" {
		return previous, latest.BoundEvidenceVersion != "", err
	}
	if latest.BoundEvidenceVersion != "" {
		return latest, true, nil
	}
	return previous, false, nil
}

func (s *PlatformChannels) commerceActionConfigurationForAbility(ctx context.Context, a ownedTextAccount, model d.EnterpriseBailianModelDraft, ability string) (d.ModelQualification, error) {
	t := a.target(model)
	t.ability = ability
	return s.commerceTestQualification(ctx, t, a.registration.Name)
}

func (s *PlatformChannels) commerceTestQualification(ctx context.Context, t textTestTarget, name string) (d.ModelQualification, error) {
	q := d.ModelQualification{OrganizationID: t.meta.OrganizationID, Category: d.ModelCategoryText, Source: "enterprise", Channel: t.meta.Channel, ChannelName: name, Model: t.model, Reason: "MODEL_EVIDENCE_MISSING"}
	f, proof, err := s.currentCommerceReceipt(ctx, t)
	if err != nil {
		return q, err
	}
	platform := t.meta.OrganizationID == credential.PlatformOwner
	var metadata *ai.OwnedTextTestEvidence
	snapshot := t.model
	if proof != "" {
		metadata = f.PlatformVerification.TextTest.Owned
		if platform {
			metadata = f.PlatformVerification.TextTest.PlatformCommerce
		}
		snapshot = metadata.Snapshot
	}
	if platform {
		q.Source, q.CredentialOwner = "platform", credential.PlatformOwner
		q.Reference = d.ModelBindingReference{ID: ai.PlatformTextBindingID(t.meta.ConnectionID, t.model), Version: t.version}
	} else {
		q.Reference = d.CommerceActionReference(q.OrganizationID, t.meta.ConnectionID, t.model, t.version, t.meta.Reference, snapshot)
	}
	if q.Reference.ID == "" {
		return q, d.ErrUnavailable
	}
	if proof == "" {
		return q, nil
	}
	q.BoundEvidenceVersion = proof
	q.Reason = "MODEL_CAPACITY_MISSING"
	receipt := f.PlatformVerification.TextTest
	cap := metadata.CommerceCapacity
	// The immutable receipt identifies the tested route. A protocol-only
	// receipt can later gain the missing official facts, without another call.
	missing := cap == (ai.CommerceModelCapacity{})
	now := s.Catalog.now()
	if missing {
		observed, ok := s.TextTests.rates.CommerceObservation(t.model, now)
		if !ok || !sameCommerceSnapshot(observed, t.model, snapshot) {
			return q, nil
		}
		cap = commerceCapacity(observed, snapshot)
		if !cap.CurrentAt(now) {
			return q, nil
		}
	} else if cap.SourceSHA != metadata.SourceSHA {
		return q, nil
	}
	if !cap.Valid() || cap.ObservedAt > now.Unix() || cap.Snapshot != snapshot || cap.InputTokens < receipt.InputCount || cap.OutputTokens < int64(f.CompletionTokens) || cap.ContextTokens < receipt.InputCount+int64(f.CompletionTokens) {
		return q, nil
	}
	e := d.CommerceActionConfiguration{OriginWithoutCapacity: missing, Capacity: cap, ReceiptProof: proof, CredentialReference: t.meta.Reference, ConnectionID: t.meta.ConnectionID, CredentialRevision: t.meta.Revision, RegistrationRevision: t.registration, Model: t.model, ModelVersion: t.version, PriceMaxInput: metadata.MaxInput, InputMicros: receipt.InputMicros, OutputMicros: receipt.OutputMicros, CachedMicros: receipt.CachedMicros}
	if t.ability == ai.CommerceActionTestAbilityV2 {
		e.SchemaVersion = ai.CommerceDecisionSchemaV2
	}
	if cap.Bounded() {
		// Business settlement uses ReferenceTextTotalsV1, even when the
		// provider publishes a separate test-only cache discount.
		e.CachedMicros = 0
	}
	if !e.Valid(s.Catalog.now()) {
		return q, nil
	}
	q.CommerceConfiguration = &e
	q.Ready, q.Reason, q.ProfileVersion, q.BoundEvidenceVersion = true, "", t.version, proof
	return q, nil
}

// These options are configuration-only: the original selected purpose gets a
// durable, documented capacity and protocol fact, not a runnable profile.
func (c *SharedCatalog) CommerceActionChoices(ctx context.Context, org string) ([]d.ModelQualification, error) {
	if c == nil || c.Platform == nil || !c.Platform.OwnedCommerceActionEnabled(org) {
		return nil, nil
	}
	s := c.Platform
	regs, err := s.Catalog.Managed.Registrations.Registrations(ctx, org)
	if err != nil {
		return nil, err
	}
	var options []d.ModelQualification
	for _, reg := range regs {
		if reg.OrganizationID != org {
			return nil, d.ErrUnavailable
		}
		if reg.Template != credential.OfficialMiniTemplate && boundedCommerceProvider(reg.Template) == "" {
			continue
		}
		a, err := s.readCommerceActionAccount(ctx, org, reg.ConnectionID)
		if errors.Is(err, d.ErrNeedsConfiguration) || errors.Is(err, credential.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		models := make([]categoryModel, 0, len(a.drafts.Models))
		for _, model := range a.drafts.Models {
			models = append(models, categoryModel{target: a.target(model)})
		}
		categories := s.modelCategories(ctx, models)
		for _, model := range a.drafts.Models {
			q, err := s.commerceActionConfiguration(ctx, a, model)
			if err != nil {
				return nil, err
			}
			// An image-only draft cannot take the text action test. Never hide
			// existing action evidence or mistake missing hints for a denial.
			if kinds := categories[model.Model]; q.BoundEvidenceVersion == "" && len(kinds) > 0 && !slices.Contains(kinds, "text") {
				continue
			}
			options = append(options, q)
		}
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Reference.ID < options[j].Reference.ID })
	return options, nil
}

func (c *SharedCatalog) QualifyOwnedCommerceAction(ctx context.Context, org string, ref d.ModelBindingReference) (d.ModelQualification, error) {
	missing := d.ModelQualification{OrganizationID: org, Reference: ref, Category: d.ModelCategoryText, Source: "enterprise", Channel: "UNKNOWN", Model: "UNKNOWN", Reason: "MODEL_EVIDENCE_MISSING"}
	conn, version := d.CommerceActionRegistration(ref)
	if c == nil || c.Platform == nil || conn == "" || !c.Platform.OwnedCommerceActionEnabled(org) {
		return missing, nil
	}
	s := c.Platform
	a, err := s.readCommerceActionAccount(ctx, org, conn)
	if errors.Is(err, d.ErrNeedsConfiguration) || errors.Is(err, credential.ErrNotFound) || errors.Is(err, d.ErrNotFound) {
		return missing, nil
	}
	if err != nil {
		return missing, err
	}
	// Versions are unique within the validated registration. Only the selected
	// model may contribute evidence, and its full binding must still match.
	for _, model := range a.drafts.Models {
		if model.Version != version {
			continue
		}
		q, e := s.commerceActionConfiguration(ctx, a, model)
		if e != nil {
			return missing, e
		}
		if q.Reference == ref {
			return q, nil
		}
	}
	return missing, nil
}

func sameCommerceSnapshot(r testrates.Observation, model, snapshot string) bool {
	return r.Provider == "openai" && !r.ImageCandidate && r.Model == model && r.ConfirmedSnapshot == snapshot &&
		(r.Snapshot == snapshot || r.Snapshot == "" && model == snapshot) && (r.PublicModel == model || model == snapshot)
}

// Refresh only the public fields, never the selected identity or ledger.
func projectCommerceFacts(e d.CommerceActionConfiguration, r testrates.Observation, at time.Time) (d.CommerceActionConfiguration, bool) {
	if !e.Valid(at) || r.Input > 1e12 || r.Output > 1e12 {
		return d.CommerceActionConfiguration{}, false
	}
	original := e
	if cap := e.Capacity; cap.Bounded() {
		e.Capacity = boundedCommerceTerms(cap.Provider, cap.Channel, e.Model, cap.EndpointDigest, cap.InferenceDigest, cap.Currency, r)
	} else {
		if !sameCommerceSnapshot(r, e.Model, cap.Snapshot) || r.PublicModel != cap.PublicModel {
			return d.CommerceActionConfiguration{}, false
		}
		e.Capacity = commerceCapacity(r, cap.Snapshot)
	}
	e.PriceMaxInput, e.InputMicros, e.OutputMicros, e.CachedMicros = r.EnterpriseMaxInput, r.Input, r.Output, r.Cached
	if e.Capacity.Bounded() {
		e.CachedMicros = 0
	}
	// A cold restart with identical public terms must not invalidate a
	// prepared send. Never lengthen an observation to recover an old quote.
	if original.Capacity.CurrentAt(at) && e.Capacity.CurrentAt(at) && original.Capacity.ValidUntil <= e.Capacity.ValidUntil {
		match := e
		match.Capacity.ObservedAt, match.Capacity.ValidUntil = original.Capacity.ObservedAt, original.Capacity.ValidUntil
		if match == original {
			return original, true
		}
	}
	return e, e.Valid(at) && e.Capacity.CurrentAt(at)
}

// A durable protocol test is never permission to send using stale terms.
func (c *SharedCatalog) CommerceExecutionDocumentsCurrent(e d.CommerceActionConfiguration) (d.CommerceActionConfiguration, string, bool) {
	if c == nil || c.Platform == nil || c.Platform.TextTests == nil || c.Platform.TextTests.rates == nil {
		return d.CommerceActionConfiguration{}, "", false
	}
	rates, now := c.Platform.TextTests.rates, c.now()
	provider := "openai"
	if e.Capacity.Bounded() {
		provider = e.Capacity.Provider
	}
	r, ok := rates.ProviderCommerceObservation(provider, e.Model, now)
	if !ok {
		return d.CommerceActionConfiguration{}, "", false
	}
	current, ok := projectCommerceFacts(e, r, now)
	if !ok {
		return d.CommerceActionConfiguration{}, "", false
	}
	if current.Capacity.Bounded() {
		return current, "", true
	}
	guide, ok := rates.CommerceExecutionDocumentsCurrent(current.Model, current.Capacity, current.PriceMaxInput, current.InputMicros, current.OutputMicros, current.CachedMicros, now)
	return current, guide, ok
}

func (c *SharedCatalog) RefreshCommerceDocuments(ctx context.Context, channel, model string, allow func(context.Context) bool) {
	provider := boundedCommerceProvider(channel)
	if channel == credential.OfficialOpenAIChannel {
		provider = "openai"
	}
	if provider != "" && c != nil && c.Platform != nil && c.Platform.TextTests != nil && c.Platform.TextTests.rates != nil {
		c.Platform.TextTests.rates.RefreshProviderCommerceDocuments(ctx, provider, model, allow)
	}
}
