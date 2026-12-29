package routeconfiguration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// Test rates are independent of prices published for enterprise use. The
// deployment owner approves the exact payer scope and public source policy.
// A model name is data, never an endpoint or an instruction to send.
type TextTestConfig struct {
	ModelPins             map[string]string               `json:"modelPins,omitempty"`
	MiniMaxDocumentSet    []string                        `json:"miniMaxDocumentSet,omitempty"`
	DocumentPins          map[string]string               `json:"documentPins,omitempty"`
	UnifiedText           bool                            `json:"unifiedText,omitempty"`
	OwnedText             bool                            `json:"ownedText,omitempty"`
	OpenAIEnterpriseText  bool                            `json:"openAIEnterpriseText,omitempty"`
	BailianEnterpriseText bool                            `json:"bailianEnterpriseText,omitempty"`
	EnterpriseRates       bool                            `json:"enterpriseRates,omitempty"`
	AdoptPriceVersion     string                          `json:"adoptPriceVersion,omitempty"`
	Version               string                          `json:"version"`
	From                  time.Time                       `json:"from"`
	Until                 time.Time                       `json:"until"`
	Operator              PlatformOpenAITextProbeOperator `json:"operator"`
	Accounts              []TextTestAccount               `json:"accounts"`
	Source                string                          `json:"source"`
	OpenAIDocsIP          string                          `json:"openaiDocsIP,omitempty"`
}
type TextTestAccount struct {
	ConnectionID       string `json:"connectionId"`
	Provider           string `json:"provider"`
	CredentialRevision int64  `json:"credentialRevision"`
}
type TextTests struct {
	ownedCommerceProject string // current application IAM project; not a tenant/model allowlist
	commerceHints        chan commerceHint
	directories          sync.Map
	presetTransport      http.RoundTripper
	ownedPresetTransport http.RoundTripper
	cfg                  TextTestConfig
	ledger               *store.GormInvocationRecorder
	secrets              credential.SecretReader
	transport            http.RoundTripper
	signer               *FixedMiniQuoteSigner
	rates                *testrates.Catalog
}

func (c TextTestConfig) Valid() bool {
	if c.OwnedText && !c.UnifiedText {
		return false
	}
	if len(c.ModelPins) > 0 && (!c.UnifiedText || !governed.ValidPlatformPresetPins(c.ModelPins)) {
		return false
	}
	if len(c.MiniMaxDocumentSet) > 0 && (!c.UnifiedText || !testrates.ValidMiniMaxDocumentSet(c.MiniMaxDocumentSet)) {
		return false
	}
	if len(c.DocumentPins) > 0 && (!c.UnifiedText || !testrates.ValidDocumentPins(c.DocumentPins)) {
		return false
	}
	if c.UnifiedText && (!c.OpenAIEnterpriseText || !c.BailianEnterpriseText) || (c.BailianEnterpriseText || c.OpenAIEnterpriseText) && !c.EnterpriseRates || c.AdoptPriceVersion != "" && (!c.EnterpriseRates || !d.ValidFact(c.AdoptPriceVersion, 128)) {
		return false
	}
	op := c.Operator
	if !d.ValidFact(c.Version, 128) || !d.ValidFact(op.Organization, 128) || !d.ValidFact(op.Project, 128) || !d.ValidFact(op.Actor, 128) || !d.ValidFact(op.Member, 128) ||
		c.From.IsZero() || !c.From.Before(c.Until) || len(c.Accounts) == 0 || len(c.Accounts) > 128 || c.Source != testrates.SourceVersion || !testrates.ValidDocumentIP(c.OpenAIDocsIP) {
		return false
	}
	seen := map[string]bool{}
	for _, a := range c.Accounts {
		if !credential.IsRegisteredConnection(a.ConnectionID) || a.CredentialRevision < 1 || ai.TextTestAccount(a.Provider) == "" || seen[a.ConnectionID] {
			return false
		}
		seen[a.ConnectionID] = true
	}
	return true
}

func NewTextTests(cfg TextTestConfig, ledger *store.GormInvocationRecorder, secrets credential.SecretReader, transport, publicDocs http.RoundTripper) (*TextTests, error) {
	if !cfg.Valid() || ledger == nil || secrets == nil || transport == nil || publicDocs == nil {
		return nil, d.ErrInvalid
	}
	return newTextTests(cfg, ledger, secrets, transport, publicDocs)
}

// NewOwnedCommerceActionTests activates only the strict enterprise protocol
// test on the existing receipt/claim owner. It does not open any historical
// fixed-account pilot or qualify normal text, other providers or business runs.
func NewOwnedCommerceActionTests(project string, ledger *store.GormInvocationRecorder, secrets credential.SecretReader, transport, publicDocs http.RoundTripper) (*TextTests, error) {
	if ledger == nil || secrets == nil || transport == nil || publicDocs == nil {
		return nil, d.ErrInvalid
	}
	p, err := newTextTests(TextTestConfig{}, ledger, secrets, transport, publicDocs)
	if err != nil {
		return nil, err
	}
	if err = p.EnableOwnedCommerceActionTests(project); err != nil {
		return nil, err
	}
	return p, nil
}

// EnableOwnedCommerceActionTests is used only when composing the existing
// model-test owner, before serving requests. It is not an organization/model
// enrollment record and does not alter ordinary-test or execution policy.
func (p *TextTests) EnableOwnedCommerceActionTests(project string) error {
	if p == nil || !d.ValidFact(project, 128) || p.ownedCommerceProject != "" {
		return d.ErrInvalid
	}
	if _, ok := p.secrets.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	}); !ok {
		return d.ErrInvalid
	}
	p.commerceHints = make(chan commerceHint, d.EnterpriseBailianModelDraftLimit)
	p.ownedCommerceProject = project
	return nil
}

func newTextTests(cfg TextTestConfig, ledger *store.GormInvocationRecorder, secrets credential.SecretReader, transport, publicDocs http.RoundTripper) (*TextTests, error) {
	signer, err := NewFixedMiniQuoteSigner(time.Minute)
	if err != nil {
		return nil, err
	}
	cfg.Accounts = slices.Clone(cfg.Accounts)
	preset := transport
	if len(cfg.ModelPins) > 0 {
		preset = governed.NewPlatformPresetTransport(cfg.ModelPins)
	}
	p := &TextTests{cfg: cfg, ledger: ledger, secrets: secrets, transport: transport, presetTransport: preset, signer: signer, rates: testrates.New(publicDocs)}
	if cfg.OwnedText {
		p.ownedPresetTransport = governed.NewOwnedPresetTransport(cfg.ModelPins)
	}
	return p, nil
}

// PresetVisionTransport uses exactly the same registered public-only or
// pinned transport as the platform image-understanding probe. Ordinary
// preset text and enterprise-owned routes have independent transport grants.
func (s *PlatformChannels) PresetVisionTransport() http.RoundTripper {
	if s == nil || s.TextTests == nil || !s.TextTests.cfg.UnifiedText {
		return nil
	}
	return s.TextTests.presetTransport
}

func (s *PlatformChannels) PresetTextTransport() http.RoundTripper {
	if s == nil || s.TextTests == nil || !s.TextTests.cfg.UnifiedText || len(s.TextTests.cfg.ModelPins) == 0 {
		return nil
	}
	return s.TextTests.presetTransport
}

type TextTestOffer struct {
	ID           string    `json:"id"`
	ModelVersion string    `json:"modelVersion"`
	QuoteToken   string    `json:"quoteToken"`
	QuoteExpires time.Time `json:"quoteExpires"`
}
type TextTestView struct {
	NextModelVersion   string                        `json:"nextModelVersion,omitempty"`
	NewTestAfter       *time.Time                    `json:"newTestAfter,omitempty"`
	Ability            string                        `json:"ability,omitempty"`
	Images             int64                         `json:"images,omitempty"`
	EnterprisePrice    string                        `json:"enterprisePrice,omitempty"`
	ConnectionID       string                        `json:"connectionId"`
	Model              string                        `json:"model"`
	ModelVersion       string                        `json:"modelVersion"`
	CredentialRevision int64                         `json:"credentialRevision,string"`
	Status             string                        `json:"status"`
	Reason             string                        `json:"reason,omitempty"`
	Offer              *TextTestOffer                `json:"offer,omitempty"`
	Usage              *PlatformOpenAITextProbeUsage `json:"usage,omitempty"`
	Response           string                        `json:"response,omitempty"`
	Currency           string                        `json:"currency,omitempty"`
	CostMicros         int64                         `json:"costMicros,omitempty"`
	LatencyMs          int64                         `json:"latencyMs,omitempty"`
}

type textTestTarget struct {
	registeredScope        bool
	ability                string
	preset                 bool
	enterpriseOpenAI       bool
	meta                   credential.Metadata
	registration           int64
	model, version, source string
}

// Resolve the exact stored model independently of the user's active Chat,
// any enterprise publication, or the last directory query.
func (s *PlatformChannels) textTestTarget(ctx context.Context, conn, model string) (textTestTarget, error) {
	var t textTestTarget
	if s.Catalog == nil || s.Catalog.Managed == nil || s.Reader == nil || !credential.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(model) {
		return t, d.ErrInvalid
	}
	owner := s.Catalog.Managed
	reg, err := owner.Registrations.Registration(ctx, credential.PlatformOwner, conn)
	if err != nil || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != conn || reg.Revision < 1 {
		return t, d.ErrNotFound
	}
	meta, err := owner.Metadata.Metadata(ctx, credential.PlatformOwner, conn)
	if err != nil || !reg.Matches(meta) || meta != meta.WithIdentity() || meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != conn || meta.Revision <= 0 || !meta.Enabled || !meta.KeyPresent {
		return t, d.ErrConflict
	}
	t = textTestTarget{meta: meta, registration: reg.Revision, model: model, version: d.NoRevision, source: reg.Template}
	switch reg.Template {
	case credential.OfficialMiniTemplate, credential.OpenAIResponsesTemplate:
		if reg.Template == credential.OfficialMiniTemplate && model == miniModel {
			pub, rev, err := s.read(ctx, conn)
			if errors.Is(err, d.ErrNotFound) {
				return t, nil
			}
			if err != nil || len(pub.TextModels) != 0 {
				return t, d.ErrUnavailable
			}
			t.version = rev
			return t, nil
		}
		target, e := s.openAITextTarget(ctx, conn, model)
		if e == nil {
			if target.meta != meta || target.registrationRevision != reg.Revision {
				return t, d.ErrConflict
			}
			t.version = target.model.Version
			t.registeredScope = reg.Template == credential.OfficialMiniTemplate
			t.source = "registered-text"
			t.enterpriseOpenAI = reg.Template == credential.OfficialMiniTemplate && s.openAIEnterpriseAccount(conn, meta.Revision)
			return t, nil
		}
		if !errors.Is(e, d.ErrNotFound) || !officialOpenAIDraftChannel(reg, meta, conn) || s.OfficialOpenAIModelDraftConnection != conn {
			return t, e
		}
		draft, e := s.currentModelDraft(ctx, conn)
		if e != nil || draft == nil || draft.Model != model {
			return t, d.ErrNotFound
		}
		t.version = draft.Version
		t.source = "model-draft"
		return t, nil
	case providerpreset.PlatformBailianTextSetup:
		if !registeredBailianDraftAccount(reg, meta, conn) {
			return t, d.ErrConflict
		}
		rev, err := s.Reader.Current(ctx, d.PlatformBailianChatDraftScope(conn))
		if err != nil {
			return t, err
		}
		drafts, err := bailianDraftsFromRevision(rev, conn)
		if err != nil {
			return t, err
		}
		for _, draft := range drafts.Models {
			if draft.Model == model {
				// The stored model version survives a key rotation. Only the
				// unified test may pair it with a newer approved credential.
				// Offers, claims and enterprise pricing still bind that revision.
				if draft.CredentialRevision != meta.Revision && (draft.CredentialRevision > meta.Revision ||
					s.TextTests == nil || !s.TextTests.cfg.unifiedAccount(meta, s.Catalog.now())) {
					return t, d.ErrConflict
				}
				t.version = draft.Version
				return t, nil
			}
		}
		return t, d.ErrNotFound
	case credential.BailianResponsesTemplate:
		pub, _, err := s.read(ctx, conn)
		if err != nil {
			return t, err
		}
		for _, row := range pub.TextModels {
			if row.Model == model {
				t.version = row.Version
				return t, nil
			}
		}
		return t, d.ErrNotFound
	default:
		if s.presetEnabled(reg.Template) && reg.Template == meta.Channel {
			pub, _, err := readPlatformChannelInScope(ctx, s.Reader, conn, true)
			if err != nil {
				return t, err
			}
			for _, row := range pub.TextModels {
				if row.Model == model {
					t.version = row.Version
					t.source = "registered-text"
					t.preset = true
					t.registeredScope = true
					return t, nil
				}
			}
			return t, d.ErrNotFound
		}
		return t, nil // No admitted adapter. The caller returns a reason, never a quote.
	}
}

type textTestQuote struct {
	price                testrates.Price
	currency             string
	input, output, worst int64
	wire                 governed.PlatformTestWire
	id                   string
}

func (p *TextTests) eligible(t textTestTarget, now time.Time) string {
	cfg, m := p.cfg, t.meta
	if cfg.unifiedAccount(m, now) && (t.preset || t.enterpriseOpenAI || t.source == providerpreset.PlatformBailianTextSetup || t.source == credential.OfficialMiniTemplate) {
		return ""
	}
	if m.Provider != "openai" && m.Provider != "bailian" || m.Provider == "openai" && (m.Channel != credential.OfficialOpenAIChannel || m.Region != "global" || m.BaseURL != credential.OfficialOpenAIBaseURL) ||
		m.Provider == "bailian" && (m.Region != credential.BailianResponsesRegion || m.Channel != providerpreset.PlatformBailianTextSetup && m.Channel != credential.BailianResponsesChannel) {
		return "unsupported-protocol"
	}
	if !slices.Contains(cfg.Accounts, TextTestAccount{m.ConnectionID, m.Provider, m.Revision}) {
		return "not-configured"
	}
	if now.Before(cfg.From) || !now.Before(cfg.Until) {
		return "not-configured"
	}
	return ""
}

func (p *TextTests) quote(t textTestTarget, key string, rate testrates.Observation) (textTestQuote, string) {
	return p.quoteFor(t, key, rate, p.cfg.Operator, false)
}

func (p *TextTests) quoteFor(t textTestTarget, key string, rate testrates.Observation, op PlatformOpenAITextProbeOperator, owned bool) (textTestQuote, string) {
	if ai.IsCommerceActionAbility(t.ability) {
		return p.commerceActionQuote(t, key, rate, op, owned)
	}
	cfg, m := p.cfg, t.meta
	version := ai.TextTestVersion
	base := m.BaseURL
	if owned {
		version = ai.OwnedTextTestVersion
		base = ownedInferenceBase(m)
		if base == "" || !cfg.OwnedText || m.OrganizationID != op.Organization || op.Organization == credential.PlatformOwner || op.Project != cfg.Operator.Project || (m.Provider == "siliconflow" || m.Provider == "grsai") && !t.presetImage() {
			return textTestQuote{}, "unsupported-protocol"
		}
	}
	q := textTestQuote{price: rate.Price}
	if rate.Provider != m.Provider || rate.Model != t.model || rate.Snapshot != "" && (m.Provider != "openai" || ai.TextTestLimit(m.Provider, rate.Snapshot) != ai.TextTestLimit(m.Provider, t.model)) {
		return q, "price-missing"
	}
	if t.ability != "" {
		return p.abilityQuote(t, key, rate, op, owned, version, base)
	}
	cap, requestOutput := ai.TextTestLimit(m.Provider, t.model), int64(192)
	restricted := cap < ai.TextTestLimit(m.Provider, "")
	q.currency, q.input = "USD", 128
	if t.preset {
		profile, ok := providerpreset.PlatformTextProfile(m.Channel)
		if !ok || profile.BillingService != m.Provider || rate.EnterpriseMaxInput < 1024 {
			return q, "price-missing"
		}
		q.currency, q.input = profile.Currency, 1024
	} else if m.Provider == "bailian" {
		q.currency, q.input, requestOutput = "CNY", 4096, 32
	} else if restricted {
		requestOutput = 32
	}
	for ; requestOutput >= 16; requestOutput-- {
		q.output = requestOutput
		if m.Provider == "bailian" {
			q.output += ai.BailianPlainChatVerificationOutputTolerance
		}
		cost, ok := ai.TextTestCost(q.input, q.output, 0, q.price.Input, q.price.Output, q.price.Cached)
		if ok && cost > 0 && cost <= cap {
			q.worst = cost
			break
		}
		if m.Provider == "bailian" || restricted {
			break
		}
	}
	if q.worst == 0 {
		return q, "over-limit"
	}
	wire, ok := p.textTestWire(t, base, q.price.Snapshot, int(requestOutput), owned)
	if !ok {
		return q, "unsupported-protocol"
	}
	q.wire = wire
	if owned && rate.EnterpriseMaxInput < q.input {
		return textTestQuote{}, "price-missing"
	}
	raw, _ := json.Marshal([]any{op, cfg.Version, cfg.From, cfg.Until, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, cfg.Source, rate, q.currency, q.input, q.output, q.worst, wire.Digest()})
	q.id = ai.ScopedCommandID("oaip-offer-", version, op.Organization, op.Actor, string(raw))
	return q, ""
}

func (p *TextTests) textTestWire(t textTestTarget, base, snapshot string, output int, owned bool) (governed.PlatformTestWire, bool) {
	switch {
	case t.preset:
		return governed.NewPresetTextTestWire(t.meta.Channel, base, t.model, output)
	case t.enterpriseOpenAI:
		return governed.NewPlatformOpenAITextTestWire(base, t.model, snapshot, output)
	case owned && t.source == credential.EnterpriseBailianCatalog || !owned && p.cfg.BailianEnterpriseText && t.source == providerpreset.PlatformBailianTextSetup:
		return governed.NewPlatformBailianTextTestWire(base, t.model, output)
	case !owned:
		return governed.NewPlatformTestWire(t.meta.Provider, base, t.model, snapshot, output)
	default:
		return governed.PlatformTestWire{}, false
	}
}

func (p *TextTests) receipt(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model, key, ability string, in *FixedMiniInput, owned bool) (TextTestView, bool, error) {
	var v TextTestView
	var f ai.InvocationRecord
	var found bool
	var err error
	if owned {
		f, found, err = p.ledger.FindOwnedTextTest(ctx, op.Organization, op.Member, ai.OwnedTextTestInvocationID(op.Organization, key))
	} else {
		f, found, err = p.ledger.FindPlatformVerificationInvocation(ctx, op.Organization, op.Member, ai.TextTestInvocationID(key), "")
	}
	if err != nil || !found {
		return v, false, err
	}
	ev := f.PlatformVerification
	if ev == nil || ev.TextTest == nil || ev.TextTest.Ability != ability || ev.TextTest.RequestKey != key || ev.TextTest.Project != op.Project || ev.ConnectionID != conn ||
		f.MemberID != op.Member || f.UserID != op.Actor || f.TenantID != op.Organization || f.ModelID != model {
		return v, false, d.ErrConflict
	}
	e := ev.TextTest
	if in != nil && (in.ModelVersion != f.ConfigurationVersion || in.CredentialRevision != e.CredentialRevision || in.OfferID != e.OfferID) {
		return v, false, d.ErrConflict
	}
	v = TextTestView{Ability: ability, ConnectionID: conn, Model: model, ModelVersion: f.ConfigurationVersion, CredentialRevision: e.CredentialRevision, Status: "unknown", Reason: f.ErrorCode, NewTestAfter: store.NewTextTestAfter(f)}
	switch f.Outcome {
	case ai.InvocationDispatched:
		// A complete rejection establishes failure, not a zero bill.
		if v.NewTestAfter != nil && e.RejectedResponse() {
			v.Status = "failed"
		}
	case ai.InvocationFailed:
		v.Status = "failed"
	case ai.InvocationSucceeded, ai.InvocationUsageObservedFailed:
		cost, ok := ai.TestReceiptCost(f)
		if !ok {
			return TextTestView{}, false, d.ErrUnavailable
		}
		v.Status, v.Currency, v.CostMicros = "failed", f.Currency, cost
		v.LatencyMs = f.FinishedAt.Sub(f.StartedAt).Milliseconds()
		if e.ImageTest() {
			v.Images = f.BillableUsage.OutputImageItems
			if e.PresetImage.Provider != "" && !ev.Passed {
				v.Images = 0
			}
			if (f.ProviderID == "openai" || e.PresetImage.Valid()) && ev.Passed {
				v.Images = 1
			}
		} else {
			v.Usage = &PlatformOpenAITextProbeUsage{Input: f.PromptTokens, Output: f.CompletionTokens, Total: f.TotalTokens}
		}
		if ev.Passed {
			v.Status = "verified"
			if ability == "" && e.ReplyOK {
				v.Response = "OK"
			}
		}
	}
	return v, true, nil
}

// Only a fresh offer can consult public prices. Only submission can acquire
// a generation claim. Original UUID receipts always use the frozen rates.
func (s *PlatformChannels) PlatformTextTest(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model, key string, receipt bool, in *FixedMiniInput, authorize func(context.Context) bool) (TextTestView, error) {
	return s.TestAccountAbility(ctx, op, conn, model, key, "", receipt, in, authorize, false)
}

func (s *PlatformChannels) TestAccountAbility(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model, key, ability string, receipt bool, in *FixedMiniInput, authorize func(context.Context) bool, owned bool) (TextTestView, error) {
	var v TextTestView
	protocol, strictAction := ai.CommerceProtocolForAbility(ability)
	allowed := func(c context.Context) bool {
		if strictAction && owned {
			return s.ownedCommerceTestActor(c, op, authorize)
		}
		if strictAction && ability != ai.CommerceActionTestAbilityV2 {
			return false
		}
		if owned {
			return s.ownedTestActor(c, op, authorize)
		}
		return s.openAIProbeActor(op, authorize, c)
	}
	if !allowed(ctx) {
		return v, ErrModelQueryForbidden
	}
	p := s.TextTests
	if p == nil {
		return v, d.ErrNotFound
	}
	if !owned && op != p.cfg.Operator {
		return v, ErrModelQueryForbidden
	}
	if ability != "" && !ValidMediaAbility(ability) && !strictAction || !ai.ValidOpenAIResponsesRequestKey(key) || !credential.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(model) || in != nil && (receipt || in.Model != model) {
		return v, d.ErrInvalid
	}
	read := func(c context.Context) (TextTestView, bool, error) {
		if !allowed(c) || s.TextTests != p {
			return TextTestView{}, false, ErrModelQueryForbidden
		}
		return p.receipt(c, op, conn, model, key, ability, in, owned)
	}
	if old, found, err := read(ctx); err != nil || found {
		return old, err
	}
	target := func(c context.Context) (textTestTarget, error) {
		if strictAction && !owned {
			return s.platformCommerceTarget(c, conn, model)
		}
		if strictAction {
			t, err := s.ownedCommerceActionTarget(c, op.Organization, conn, model)
			t.ability = ability
			return t, err
		}
		return s.abilityTarget(c, op.Organization, conn, model, ability, owned)
	}
	eligible := func(t textTestTarget) string {
		now := time.Now().UTC()
		if !owned {
			return p.eligible(t, now)
		}
		if t.meta.OrganizationID != op.Organization || t.meta.ConnectionID != conn || t.model != model || !t.meta.Enabled || !t.meta.KeyPresent || t.meta != t.meta.WithIdentity() || (!strictAction || !t.enterpriseOpenAI) && (now.Before(p.cfg.From) || !now.Before(p.cfg.Until)) {
			return "not-configured"
		}
		return ""
	}
	t, err := target(ctx)
	if err != nil {
		return v, err
	}
	v = TextTestView{Ability: ability, ConnectionID: conn, Model: model, ModelVersion: t.version, CredentialRevision: t.meta.Revision, Status: "unavailable"}
	if receipt {
		v.Status, v.Reason = "unknown", "not-recorded"
		return v, nil
	}
	if reason := eligible(t); reason != "" {
		v.Reason = reason
		return v, nil
	}
	stopped := func(c context.Context) bool {
		return t.controlledImage() && s.openAIImageStopped(c, t.meta)
	}
	if stopped(ctx) {
		v.Reason = "image-spend-stopped"
		return v, nil
	}
	liveTarget := func(c context.Context) bool {
		if !allowed(c) || s.TextTests != p {
			return false
		}
		live, err := target(c)
		return err == nil && live == t && eligible(live) == ""
	}
	var rate testrates.Observation
	rateAbility := ability
	if strictAction {
		// Reuse the official text tariff. This fact proves price applicability,
		// not context capacity or a strict protocol capability.
		rateAbility = ""
	}
	if in == nil {
		observation, why := p.rates.ResolveAbility(ctx, t.meta.Provider, model, rateAbility, liveTarget)
		if why != "" {
			v.Reason = why
			return v, nil
		}
		rate = observation
		if !liveTarget(ctx) {
			v.Reason = "account-changed"
			return v, nil
		}
		if stopped(ctx) {
			v.Reason = "image-spend-stopped"
			return v, nil
		}
	} else {
		// POST, including a replay after restart, must never fetch a new price.
		cached, ok := p.rates.CurrentAbility(t.meta.Provider, model, rateAbility, time.Now().UTC())
		if !ok {
			v.Reason = "price-expired"
			return v, nil
		}
		rate = cached
	}
	q, reason := p.quoteFor(t, key, rate, op, owned)
	if reason != "" {
		v.Reason = reason
		return v, nil
	}
	now := time.Now().UTC()
	if in == nil {
		verified, err := s.testVerified(ctx, t, &rate)
		if err != nil {
			return v, err
		}
		if !liveTarget(ctx) {
			v.Reason = "account-changed"
			return v, nil
		}
		if verified {
			v.Reason = "already-verified"
			return v, nil
		}
		upper := p.cfg.Until
		if strictAction && owned && t.enterpriseOpenAI {
			upper = rate.Until
		}
		if !rate.ValidBefore.IsZero() && rate.ValidBefore.Before(upper) {
			upper = rate.ValidBefore
		}
		if rate.Until.Before(upper) {
			upper = rate.Until
		}
		token, expiry, ok := p.signer.issue(q.id, now, upper)
		if !ok {
			v.Reason = "price-expired"
			return v, nil
		}
		v.Status = "ready"
		v.Offer = &TextTestOffer{q.id, t.version, token, expiry}
		return v, nil
	}
	if in.CredentialRevision != t.meta.Revision || in.ModelVersion != t.version {
		v.Reason = "account-changed"
		return v, nil
	}
	if in.OfferID != q.id {
		v.Reason = "price-expired"
		return v, nil
	}
	expiry, ok := p.signer.validate(q.id, in.QuoteToken, now)
	if !ok {
		v.Reason = "account-changed"
		return v, nil
	}
	current := func(c context.Context) bool {
		if !liveTarget(c) {
			return false
		}
		at := time.Now().UTC()
		currentRate, ok := p.rates.CurrentAbility(t.meta.Provider, model, rateAbility, at)
		return ok && currentRate == rate && at.Before(expiry)
	}
	e := &ai.TextTestEvidence{VisionSnapshot: t.visionSnapshot(rate), Ability: ability, ImageMicros: rate.ImageMicros, Project: op.Project, RequestKey: key, OfferID: q.id, CredentialRevision: t.meta.Revision, RegistrationRevision: t.registration, Expires: expiry, InputMicros: q.price.Input, OutputMicros: q.price.Output, CachedMicros: q.price.Cached, WorstMicros: q.worst}
	if !owned && ability == "" && t.enterpriseOpenAI {
		e.TextSnapshot = textSnapshot(rate)
	}
	if t.presetImage() {
		e.PresetImage = rate.Preset
	}
	if t.openAIImageTest() {
		e.ImageSnapshot, e.ImageRates = rate.Snapshot, openAIImageRates(rate)
	}
	fact := ai.InvocationRecord{
		PlatformVerification: &ai.PlatformVerificationEvidence{Reference: q.id, ClaimRevision: q.id, PriceID: q.id, Account: ai.TextTestAccount(t.meta.Provider), ConnectionID: conn, EndpointSHA: t.meta.EndpointDigest, TextTest: e},
		InvocationID:         ai.TextTestInvocationID(key), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member, InputHash: q.wire.Digest(), StartedAt: now,
		Operation: ai.OperationPlatformModelVerification, Capability: ai.CapabilityPlatformModelVerification, BillingMode: ai.ModelPlatformVerification,
		ProviderID: t.meta.Provider, ModelID: model, CredentialReference: t.meta.Reference, PromptVersion: ai.TextTestVersion, ConfigurationVersion: t.version, PolicyVersion: p.cfg.Version,
		Currency: q.currency, Outcome: ai.InvocationDispatched, Attempt: 1, MaximumPromptTokens: q.input, MaximumCompletionTokens: q.output,
	}
	if owned {
		fact.Operation, fact.Capability, fact.BillingMode = ai.OperationOwnedTextVerification, ai.CapabilityOwnedTextVerification, ai.ModelUsageOnly
		fact.PromptVersion = ai.OwnedTextTestVersion
		fact.InvocationID = ai.OwnedTextTestInvocationID(op.Organization, key)
		fact.PlatformVerification.Account = ai.OwnedTextTestAccount(op.Organization, t.meta.Provider)
		e.Owned = ownedTestEvidence(t, rate)
		if strictAction {
			fact.PolicyVersion = protocol.TestPolicy
		}
	} else if strictAction {
		fact.PolicyVersion = ai.PlatformCommerceActionTestPolicy
		e.PlatformCommerce = ownedTestEvidence(t, rate)
	}
	// A second tab may already hold its own valid signed offer. Recheck
	// current proof under the existing payer and channel locks, after the
	// original request lookup and before any new reservation or dispatch.
	var verified bool
	var proofErr error
	claimed, err := p.ledger.ClaimTextTest(ctx, fact, func(c context.Context) bool {
		if !current(c) {
			return false
		}
		verified, proofErr = s.testVerified(c, t, &rate)
		return proofErr == nil && !verified
	})
	if !claimed || err != nil {
		if old, found, e := read(ctx); e != nil || found {
			return old, e
		}
		switch {
		case proofErr != nil:
			return v, proofErr
		case verified:
			v.Reason = "already-verified"
		case errors.Is(err, ai.ErrPlatformVerificationPayerBusy):
			v.Reason = "prior-test-awaits-verification"
		case errors.Is(err, store.ErrOpenAITextProbeBudget):
			v.Reason = "test-budget-exhausted"
		case errors.Is(err, ai.ErrSharedPlatformSendStopped):
			v.Reason = "account-changed"
			if stopped(ctx) {
				v.Reason = "image-spend-stopped"
			}
		default:
			v.Status = "unknown"
		}
		return v, nil
	}
	canRecord := p.send(ctx, t, q, &fact, func(c context.Context) bool { return current(c) && !stopped(c) })
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	// Only the durable receipt may report completion to the caller.
	var saveErr error
	if canRecord {
		saveErr = p.ledger.RecordInvocation(finish, fact)
	}
	if old, found, e := read(finish); e != nil || found {
		if ability == "" && !owned && e == nil && found && canRecord && saveErr == nil && old.Status == "verified" && p.cfg.EnterpriseRates {
			old.EnterprisePrice = "pending"
			if current(finish) {
				status, err := s.applyEnterprisePrice(finish, t, rate, key, op.Actor, initialPrice, current)
				if err == nil {
					old.EnterprisePrice = status
					if status == "automatic" && allowed(finish) && s.TextTests == p {
						old.NextModelVersion = s.nextTestVersion(finish, t, key)
					}
				}
			}
		}
		return old, e
	}
	if saveErr != nil {
		return v, d.ErrUnavailable
	}
	v.Status = "unknown"
	return v, nil
}

type platformBailianTestSecrets interface {
	ResolvePlatformBailianTest(context.Context, credential.Metadata) (credential.Secret, error)
}

func (p *TextTests) resolve(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	if _, preset := providerpreset.PlatformTextProfile(m.Channel); preset {
		reader, ok := p.secrets.(presetSecretReader)
		if !ok || !p.cfg.unifiedAccount(m, time.Now()) {
			return credential.Secret{}, credential.ErrUnavailable
		}
		return reader.ResolvePlatformPresetText(ctx, m.ConnectionID, m.Reference)
	}
	if m.Channel == providerpreset.PlatformBailianTextSetup {
		reader, ok := p.secrets.(platformBailianTestSecrets)
		if !ok {
			return credential.Secret{}, credential.ErrUnavailable
		}
		return reader.ResolvePlatformBailianTest(ctx, m)
	}
	return p.secrets.Resolve(ctx, credential.PlatformOwner, m.ConnectionID, m.Reference)
}

func (p *TextTests) send(ctx context.Context, t textTestTarget, q textTestQuote, f *ai.InvocationRecord, pass func(context.Context) bool) bool {
	e := f.PlatformVerification.TextTest
	var observed governed.OpenAITextProbeObservation
	reason := "rejected_before_dispatch"
	if pass(ctx) {
		var secret credential.Secret
		var err error
		if e.Owned != nil && t.presetImage() && t.meta.Provider == "grsai" {
			secret, err = p.resolveOwnedGRSaiImage(ctx, t.meta)
		} else if e.Owned != nil && ai.IsCommerceActionAbility(t.ability) {
			secret, err = p.resolveOwnedCommerceAction(ctx, t.meta)
		} else if e.Owned != nil {
			secret, err = p.resolveOwned(ctx, t.meta)
		} else {
			secret, err = p.resolve(ctx, t.meta)
		}
		if err == nil && secret.Metadata == t.meta && secret.APIKey != "" {
			if t.meta.Provider == "openai" && !t.openAIImageTest() {
				count, why := governed.CountPlatformTestInput(ctx, q.wire, secret.APIKey, pass, p.transport)
				if why != "" {
					reason = why
				} else if count > q.input {
					reason = "input-count-exceeded"
				} else if count > 0 && pass(ctx) {
					err := p.ledger.CommitTextTestCount(ctx, *f, count, pass)
					switch {
					case err == nil:
						e.InputCount = count
					case errors.Is(err, store.ErrTextTestCountRejected):
						// No commit attempted. Finalize only the matching unsent
						// claim below, leaving generation gated on a durable count.
					default:
						// A lost intermediate commit is not permission to generate
						// or overwrite a possibly newer fact.
						return false
					}
				}
			}
			if t.preset || t.meta.Provider == "bailian" || t.controlledImage() || e.InputCount > 0 {
				tr := p.transport
				if e.Owned != nil && t.presetImage() && t.meta.Provider == "grsai" {
					tr = governed.NewOwnedImageTransport(p.cfg.ModelPins)
				} else if t.preset && e.Owned != nil {
					tr = p.ownedTransport()
				} else if t.preset {
					tr = p.presetTransport
				}
				observed = governed.SendPlatformTest(ctx, q.wire, f.InvocationID, secret.APIKey, e.Expires, pass, tr)
			}
		}
	}
	return recordTextTestObservation(t, q, f, observed, reason)
}

func recordTextTestObservation(t textTestTarget, q textTestQuote, f *ai.InvocationRecord, observed governed.OpenAITextProbeObservation, reason string) bool {
	e := f.PlatformVerification.TextTest
	f.PlatformVerification.Sent = observed.Sent
	f.ProviderRequestID = observed.RequestHash
	if !observed.Sent {
		f.Outcome, f.ErrorCode, f.FinishedAt = ai.InvocationFailed, reason, time.Now().UTC()
		return true
	}
	f.ErrorCode = observed.Status
	u := observed.Usage
	over := u.Known && (int64(u.PromptTokens) > q.input || int64(u.CompletionTokens) > q.output)
	unpriced := t.enterpriseOpenAI && observed.CachedTokens > 0 && q.price.Cached == 0
	if !u.Known || unpriced {
		if unpriced {
			// Missing prices prevent settlement, not detection of an overrun.
			if over && !e.ImageTest() {
				f.ErrorCode = "probe_usage_bound_exceeded"
				return true
			}
			f.ErrorCode = "probe_usage_unverified"
		}
		if observed.ResponseStatus != 0 {
			e.ResponseStatus = observed.ResponseStatus
			e.ReturnedAt = time.Now().UTC()
		} else if f.ErrorCode == "probe_usage_unverified" && f.ProviderRequestID != "" {
			// Never fall through to the historical OpenAI receipt rule on
			// incomplete or asynchronous responses with just a request id.
			f.ErrorCode = "probe_unknown"
		}
		return true
	}
	f.Outcome, f.UsageKnown, f.FinishedAt = ai.InvocationUsageObservedFailed, true, time.Now().UTC()
	f.PromptTokens, f.CompletionTokens, f.TotalTokens, f.BillableUsage = u.PromptTokens, u.CompletionTokens, u.TotalTokens, u.BillableUsage
	e.CachedTokens = observed.CachedTokens
	if t.controlledImage() {
		cost, ok := ai.TestReceiptCost(*f)
		if !ok {
			return false
		}
		if cost > e.WorstMicros {
			f.ErrorCode = ai.OpenAIImageTestOverrun
		} else if observed.Passed && (t.openAIImageTest() && observed.ResponseModel == e.ImageSnapshot || t.presetImage() && observed.ResponseModel == t.model) {
			f.Outcome, f.PlatformVerification.Passed = ai.InvocationSucceeded, true
		} else {
			f.ErrorCode = "probe_reply_unverified"
		}
	} else if over {
		f.ErrorCode = "probe_usage_bound_exceeded"
	} else if e.Owned != nil && t.enterpriseOpenAI && observed.Passed && observed.ResponseModel != e.Owned.Snapshot {
		// An alias echoed by the provider is not proof of the quoted snapshot.
		// Retain its observed usage, without admitting the model.
		f.ErrorCode = "probe_reply_unverified"
	} else if observed.Passed {
		f.Outcome, f.PlatformVerification.Passed, e.ReplyOK = ai.InvocationSucceeded, true, observed.ReplyOK
	}
	return true
}
