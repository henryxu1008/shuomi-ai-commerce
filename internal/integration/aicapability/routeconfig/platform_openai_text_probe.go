package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type PlatformOpenAITextProbeGrant struct {
	Bounds         aicapability.OpenAITextProbeBounds `json:"-"`
	Purpose        string                             `json:"purpose,omitempty"`
	Version        string                             `json:"version"`
	ValidFrom      time.Time                          `json:"validFrom"`
	ValidUntil     time.Time                          `json:"validUntil"`
	LimitUSDMicros int64                              `json:"limitUsdMicros"`
	Targets        []PlatformOpenAITextProbeTarget    `json:"targets"`
}

type PlatformOpenAITextProbeTarget struct {
	ConnectionID        string                            `json:"connectionId"`
	CredentialRevision  int64                             `json:"credentialRevision"`
	Model               string                            `json:"model"`
	BoundsProofVersion  string                            `json:"boundsProofVersion"`
	WireSHA             string                            `json:"wireSha"`
	MaximumInputTokens  int                               `json:"maximumInputTokens"`
	MaximumOutputTokens int                               `json:"maximumOutputTokens"`
	Price               aicapability.OpenAITextProbePrice `json:"price"`
}

func openAIProbeQuoteExpiry(grant, configuredPrice, reviewedPrice time.Time) time.Time {
	cutoff := grant
	for _, expires := range []time.Time{configuredPrice, reviewedPrice} {
		if expires.Before(cutoff) {
			cutoff = expires
		}
	}
	return cutoff
}

func (g PlatformOpenAITextProbeGrant) Policy() aicapability.OpenAITextProbeBudgetPolicy {
	raw, err := json.Marshal(g)
	if err != nil {
		return aicapability.OpenAITextProbeBudgetPolicy{}
	}
	sum := sha256.Sum256(raw)
	return aicapability.OpenAITextProbeBudgetPolicy{Bounds: g.Bounds, GrantVersion: g.Version, GrantFingerprint: hex.EncodeToString(sum[:]),
		ValidFrom: g.ValidFrom, ValidUntil: g.ValidUntil, LimitUSD: g.LimitUSDMicros}
}

// Validate is mandatory for any new offer or dispatch. A grant can select
// a reviewed wire and tariff, but cannot set its own rates or token allowance.
func (g PlatformOpenAITextProbeGrant) Validate() bool {
	return g.approvalFailure() == ""
}

func (g PlatformOpenAITextProbeGrant) approvalFailure() string {
	if !g.ValidForReceiptRead() {
		return "no-priced-approval"
	}
	for _, x := range g.Targets {
		wire, ok := g.wire(x.Model, x.MaximumOutputTokens)
		if !ok || wire.Digest() != x.WireSHA {
			return "unproven-input-bound"
		}
		// Ordinary Chat uses its separate installed control-plane price head.
		// It must never stand in for reviewed Responses evidence.
		if g.Purpose == aicapability.OpenAIPlainChatVerificationPurpose {
			continue
		}
		rate, proven := g.Bounds.ReviewedRate(x.Model, x.Price.ServiceTier, wire.Digest(), x.BoundsProofVersion, int64(x.MaximumInputTokens), int64(x.MaximumOutputTokens))
		if !proven {
			return "unproven-input-bound"
		}
		if !x.Price.MatchesReviewed(rate) {
			return "no-priced-approval"
		}
	}
	return ""
}

// Historical receipts remain readable even after the serializer changes or
// a previously configured bound loses approval. This never authorizes a send.
func (g PlatformOpenAITextProbeGrant) ValidForReceiptRead() bool {
	if (g.Purpose != "" && g.Purpose != aicapability.OpenAIPlainChatVerificationPurpose) || !g.Policy().Active(g.ValidFrom) || len(g.Targets) < 1 || len(g.Targets) > 32 {
		return false
	}
	seen := map[[2]string]bool{}
	for _, x := range g.Targets {
		key := [2]string{x.ConnectionID, x.Model}
		price, ok := x.Price.Cost(int64(x.MaximumInputTokens), int64(x.MaximumOutputTokens))
		if seen[key] || !credential.IsRegisteredConnection(x.ConnectionID) || !g.validProbeModel(x.Model) ||
			x.CredentialRevision <= 0 || !d.ValidFact(x.BoundsProofVersion, 128) ||
			x.Price.Model != x.Model || !aicapability.ValidOpenAITextProbeGrantFingerprint(x.WireSHA) ||
			x.MaximumInputTokens <= 0 || x.MaximumOutputTokens < 16 || !ok || price <= 0 || price > g.LimitUSDMicros ||
			g.ValidFrom.Before(x.Price.ValidFrom) || g.ValidUntil.After(x.Price.ValidUntil) {
			return false
		}
		seen[key] = true
	}
	return true
}

func (g PlatformOpenAITextProbeGrant) validProbeModel(model string) bool {
	if g.Purpose == aicapability.OpenAIPlainChatVerificationPurpose {
		return aicapability.ValidRegisteredPlainChatModel(model)
	}
	return aicapability.ValidRegisteredPlatformTextModel(model)
}

func (g PlatformOpenAITextProbeGrant) wire(model string, max int) (governed.OpenAITextProbeWire, bool) {
	switch g.Purpose {
	case "":
		return governed.NewOpenAITextProbeWire(model, max)
	case aicapability.OpenAIPlainChatVerificationPurpose:
		return governed.NewOpenAIPlainChatVerificationWire(model, max)
	default:
		return governed.OpenAITextProbeWire{}, false
	}
}

type openAITextProbeLedger interface {
	RecordInvocation(context.Context, aicapability.InvocationRecord) error
	FindOpenAITextProbe(context.Context, string, string) (aicapability.InvocationRecord, bool, error)
	ClaimOpenAITextProbe(context.Context, aicapability.InvocationRecord, aicapability.OpenAITextProbeBudgetPolicy, func(context.Context) bool) (bool, error)
}

type PlatformOpenAITextProbe struct {
	OriginalResponsesReceipts bool // opt-in; normal startup does not set this
	Grant                     PlatformOpenAITextProbeGrant
	Ledger                    openAITextProbeLedger
	Secrets                   credential.SecretReader
	Transport                 http.RoundTripper
	Prices                    *d.PlatformPricesService // ordinary-chat verification only
}

type PlatformOpenAITextProbeOperator struct{ Organization, Project, Actor, Member string }

type PlatformOpenAITextProbeOffer struct {
	QuoteToken         string     `json:"quoteToken,omitempty"`
	QuoteExpires       *time.Time `json:"quoteExpires,omitempty"`
	ID                 string     `json:"id"`
	ModelVersion       string     `json:"modelVersion"`
	CredentialRevision int64      `json:"credentialRevision,string"`
	WorstCaseUSDMicros int64      `json:"worstCaseUsdMicros,omitempty"`
	WorstCaseCNYMicros int64      `json:"worstCaseCnyMicros,omitempty"`
}

type PlatformOpenAITextProbeInput struct {
	OriginalRequestKey string `json:"-"`
	Model              string `json:"model"`
	ModelVersion       string `json:"modelVersion"`
	CredentialRevision int64  `json:"credentialRevision,string"`
	OfferID            string `json:"offerId"`
}

type PlatformOpenAITextProbeView struct {
	OriginalReceipt    bool                          `json:"originalReceipt,omitempty"`
	MiniProtocol       string                        `json:"miniProtocol,omitempty"`
	Purpose            string                        `json:"purpose,omitempty"`
	Provider           string                        `json:"provider,omitempty"`
	ConnectionID       string                        `json:"connectionId"`
	Model              string                        `json:"model"`
	ModelVersion       string                        `json:"modelVersion"`
	CredentialRevision int64                         `json:"credentialRevision,string"`
	Status             string                        `json:"status"`
	Reason             string                        `json:"reason,omitempty"`
	Offer              *PlatformOpenAITextProbeOffer `json:"offer,omitempty"`
	Response           string                        `json:"response,omitempty"`
	Usage              *PlatformOpenAITextProbeUsage `json:"usage,omitempty"`
	CheckedAt          *time.Time                    `json:"checkedAt,omitempty"`
}

type PlatformOpenAITextProbeUsage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
	Total  int `json:"total"`
}

type openAITextTarget struct {
	registrationRevision int64
	meta                 credential.Metadata
	model                d.PlatformTextModel
}

func (s *PlatformChannels) openAITextTarget(ctx context.Context, connection, model string) (openAITextTarget, error) {
	var zero openAITextTarget
	if s == nil || s.Catalog == nil || s.Catalog.Managed == nil || !credential.IsRegisteredConnection(connection) ||
		!aicapability.ValidRegisteredPlainChatModel(model) {
		return zero, d.ErrNotFound
	}
	m := s.Catalog.Managed
	reg, err := m.Registrations.Registration(ctx, credential.PlatformOwner, connection)
	if err != nil || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != connection ||
		(reg.Template != credential.OfficialMiniTemplate && reg.Template != credential.OpenAIResponsesTemplate) {
		return zero, d.ErrNotFound
	}
	meta, err := m.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
	if err != nil || !reg.Matches(meta) || meta != meta.WithIdentity() || meta.OrganizationID != credential.PlatformOwner ||
		meta.ConnectionID != connection || meta.Provider != "openai" || meta.Channel != credential.OfficialOpenAIChannel ||
		meta.BaseURL != credential.OfficialOpenAIBaseURL || meta.Region != "global" {
		return zero, d.ErrUnavailable
	}
	v, _, err := readPlatformChannelInScope(ctx, s.Reader, connection, reg.Template == credential.OfficialMiniTemplate)
	if err != nil {
		return zero, err
	}
	i := slices.IndexFunc(v.TextModels, func(x d.PlatformTextModel) bool { return x.Model == model })
	if i < 0 {
		return zero, d.ErrNotFound
	}
	return openAITextTarget{meta: meta, model: v.TextModels[i], registrationRevision: reg.Revision}, nil
}

func (p *PlatformOpenAITextProbe) purpose() string {
	if p == nil {
		return ""
	}
	return p.Grant.Purpose
}
func (p *PlatformOpenAITextProbe) reference(t openAITextTarget) string {
	return aicapability.OpenAIPlatformVerificationReference(p.purpose(), t.meta.ConnectionID, t.meta.Reference, t.meta.EndpointDigest, t.model.Model, t.model.Version)
}
func (p *PlatformOpenAITextProbe) priceHead(ctx context.Context, t openAITextTarget, c aicapability.OpenAITextProbePrice) (string, bool) {
	if p.purpose() == "" {
		return "", true
	}
	if p.Prices == nil || t.model.PriceID != c.Reference {
		return "", false
	}
	row, err := p.Prices.Current(ctx)
	if err != nil || row.Payload.PlatformPrices == nil {
		return "", false
	}
	now := time.Now()
	for _, line := range row.Payload.PlatformPrices.Prices {
		if line.ID == c.Reference && line.Version == c.Version && line.PlatformConnectionID == t.meta.ConnectionID &&
			line.Model == t.model.Model && line.Provider == "openai" && line.Channel == credential.OfficialOpenAIChannel &&
			line.Region == "global" && line.ServiceType == "standard-sync" && line.Currency == "USD" && line.SourceURL == c.Source &&
			(line.UsageVersion == "openai-text-v1" || line.UsageVersion == aicapability.ReferenceTextTotalsV1) &&
			line.Rates.InputText == c.InputUSDMicros && line.Rates.OutputText == c.OutputUSDMicros &&
			!now.Before(line.EffectiveFrom) && now.Before(line.EffectiveUntil) {
			return row.ID, true
		}
	}
	return "", false
}

func (s *PlatformChannels) openAIProbeActor(op PlatformOpenAITextProbeOperator, authorize func(context.Context) bool, ctx context.Context) bool {
	return s != nil && ctx != nil && ctx.Err() == nil && op.Organization == s.MaintainerOrganization &&
		op.Organization != credential.PlatformOwner && op.Project == s.ProjectID &&
		d.ValidFact(op.Actor, 128) && d.ValidFact(op.Member, 128) && d.ValidFact(op.Project, 128) && authorize != nil && authorize(ctx)
}

// Receipt visibility uses the current target and role, not a currently active
// pricing grant. Expiry cannot remove access to an already stored result.
func (s *PlatformChannels) currentOpenAIProbeTarget(ctx context.Context, op PlatformOpenAITextProbeOperator, t openAITextTarget, authorize func(context.Context) bool) (openAITextTarget, error) {
	if !s.openAIProbeActor(op, authorize, ctx) {
		return openAITextTarget{}, ErrModelQueryForbidden
	}
	fresh, err := s.openAITextTarget(ctx, t.meta.ConnectionID, t.model.Model)
	if err != nil || fresh.meta != t.meta || fresh.model.Version != t.model.Version {
		return openAITextTarget{}, d.ErrConflict
	}
	return fresh, nil
}

func (p *PlatformOpenAITextProbe) solOriginalMode(t openAITextTarget) bool {
	return p != nil && p.OriginalResponsesReceipts && p.purpose() == "" && t.model.Model == governed.OpenAISolCountModel
}

func (p *PlatformOpenAITextProbe) target(t openAITextTarget, now time.Time) (PlatformOpenAITextProbeTarget, bool) {
	if p == nil || p.Ledger == nil || p.Secrets == nil || p.Transport == nil ||
		!p.Grant.Validate() || !p.Grant.Policy().Active(now) || !t.meta.Enabled || !t.meta.KeyPresent {
		return PlatformOpenAITextProbeTarget{}, false
	}
	if p.purpose() == "" && t.model.Model == governed.OpenAISolCountModel && (!p.solOriginalMode(t) || t.registrationRevision < 1 ||
		p.Grant.ValidUntil.Sub(p.Grant.ValidFrom) > aicapability.OpenAIResponsesConfirmationWindow) {
		return PlatformOpenAITextProbeTarget{}, false
	}
	if p.solOriginalMode(t) {
		if _, ok := p.Ledger.(originalOpenAIResponsesReceiptReader); !ok {
			return PlatformOpenAITextProbeTarget{}, false
		}
	}
	for _, r := range p.Grant.Targets {
		if r.ConnectionID == t.meta.ConnectionID && r.CredentialRevision == t.meta.Revision && r.Model == t.model.Model && r.Price.Model == t.model.Model && r.Price.Active(now) {
			return r, true
		}
	}
	return PlatformOpenAITextProbeTarget{}, false
}

func (p *PlatformOpenAITextProbe) offer(t openAITextTarget, c PlatformOpenAITextProbeTarget, op PlatformOpenAITextProbeOperator, priceHead string) PlatformOpenAITextProbeOffer {
	worst, _ := c.Price.Cost(int64(c.MaximumInputTokens), int64(c.MaximumOutputTokens))
	// The digest binds exact live credential, registered version, short-wire
	// contract, authority, price, time window and payer ceiling.
	identity := []any{c, p.Grant.Policy(), p.reference(t), op.Project, op.Member, aicapability.OpenAITextProbeVersion}
	if p.solOriginalMode(t) {
		identity = append(identity, aicapability.OpenAIResponsesConfirmationVersion, t.registrationRevision)
	}
	if p.purpose() != "" {
		identity = append(identity, p.purpose(), priceHead)
	}
	raw, _ := json.Marshal(identity)
	return PlatformOpenAITextProbeOffer{ID: aicapability.ScopedCommandID("oaip-offer-", "openai-platform-confirm-v1", op.Organization, op.Actor, string(raw)),
		ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, WorstCaseUSDMicros: worst}
}

func (p *PlatformOpenAITextProbe) result(ctx context.Context, org string, t openAITextTarget) (PlatformOpenAITextProbeView, bool, error) {
	view := PlatformOpenAITextProbeView{Purpose: p.purpose(), ConnectionID: t.meta.ConnectionID, Model: t.model.Model, ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, Status: "unavailable"}
	if p == nil || p.Ledger == nil || !t.meta.Enabled || !t.meta.KeyPresent {
		return view, false, nil
	}
	f, ok, err := p.Ledger.FindOpenAITextProbe(ctx, org, aicapability.OpenAITextProbeInvocationID(p.reference(t)))
	if err != nil || !ok {
		return view, ok, err
	}
	if meta := f.PlatformVerification; meta == nil || meta.OpenAI == nil || meta.Reference != p.reference(t) || meta.OpenAI.Purpose != p.purpose() || meta.OpenAI.CredentialRevision != t.meta.Revision ||
		meta.OpenAI.ModelRevision != t.model.Version || f.ModelID != t.model.Model {
		return view, false, d.ErrUnavailable
	}
	view.OriginalReceipt = f.PlatformVerification.OpenAI.Confirmation != nil
	return renderOpenAITextProbeFact(view, f, func() bool {
		if p.purpose() == "" {
			return true
		}
		head, ready := p.priceHead(ctx, t, f.PlatformVerification.OpenAI.Price)
		return ready && head == f.PlatformVerification.OpenAI.PriceHead
	})
}

func renderOpenAITextProbeFact(view PlatformOpenAITextProbeView, f aicapability.InvocationRecord, priceCurrent func() bool) (PlatformOpenAITextProbeView, bool, error) {
	return renderOpenAITextFact(view, f, priceCurrent, true)
}
func renderOpenAITextFact(view PlatformOpenAITextProbeView, f aicapability.InvocationRecord, priceCurrent func() bool, freshness bool) (PlatformOpenAITextProbeView, bool, error) {
	if !f.FinishedAt.IsZero() {
		at := f.FinishedAt
		view.CheckedAt = &at
	} else {
		at := f.StartedAt
		view.CheckedAt = &at
	}
	if f.UsageKnown {
		view.Usage = &PlatformOpenAITextProbeUsage{Input: f.PromptTokens, Output: f.CompletionTokens, Total: f.TotalTokens}
	}
	switch f.Outcome {
	case aicapability.InvocationSucceeded:
		if priceCurrent != nil && !priceCurrent() {
			view.Reason = "verification-configuration-changed"
			return view, true, nil
		}
		if freshness && time.Since(f.FinishedAt) > 7*24*time.Hour {
			view.Status = "unavailable"
			view.Reason = "previous-evidence-expired"
			return view, true, nil
		}
		view.Status = "verified"
		view.Response = "OK"
	case aicapability.InvocationFailed, aicapability.InvocationUsageObservedFailed:
		view.Status = "failed"
		view.Reason = f.ErrorCode
	default:
		view.Status = "unknown"
		view.Reason = f.ErrorCode
		if f.ErrorCode == "" && time.Since(f.StartedAt) < 15*time.Second {
			view.Status = "checking"
		}
	}
	return view, true, nil
}

func (s *PlatformChannels) ViewOpenAITextProbe(ctx context.Context, op PlatformOpenAITextProbeOperator, connection, model string, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	return s.viewOpenAIProbe(ctx, op, connection, model, false, authorize)
}

func (s *PlatformChannels) ViewOpenAIPlainChatVerification(ctx context.Context, op PlatformOpenAITextProbeOperator, connection, model string, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	return s.viewOpenAIProbe(ctx, op, connection, model, true, authorize)
}
func (s *PlatformChannels) openAIProbe(plain bool) *PlatformOpenAITextProbe {
	if !plain {
		if s.OpenAITextProbe.purpose() != "" {
			return nil
		}
		return s.OpenAITextProbe
	}
	p := s.OpenAIPlainChatVerification
	if p != nil && p.purpose() == aicapability.OpenAIPlainChatVerificationPurpose && p.Prices != nil && p.Grant.Validate() {
		return p
	}
	return nil
}
func (s *PlatformChannels) viewOpenAIProbe(ctx context.Context, op PlatformOpenAITextProbeOperator, connection, model string, plain bool, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	out := PlatformOpenAITextProbeView{Model: model, Status: "unavailable"}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return out, ErrModelQueryForbidden
	}
	t, err := s.openAITextTarget(ctx, connection, model)
	if err != nil {
		return out, err
	}
	out.ConnectionID, out.ModelVersion, out.CredentialRevision = connection, t.model.Version, t.meta.Revision
	p := s.openAIProbe(plain)
	if plain && p == nil {
		return out, d.ErrNotFound
	}
	out.Purpose = p.purpose()
	out.OriginalReceipt = p.solOriginalMode(t)
	current, hasResult, err := p.result(ctx, op.Organization, t)
	if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
		return out, identityErr
	}
	if err != nil || hasResult {
		if err == nil && (out.OriginalReceipt || current.OriginalReceipt) {
			out.Reason = "original-confirmation-required"
			return out, nil
		}
		return current, err
	}
	out.Reason = "no-priced-approval"
	if out.OriginalReceipt {
		reader, ok := p.Ledger.(originalOpenAIResponsesReceiptReader)
		if !ok {
			return out, d.ErrUnavailable
		}
		taken, err := reader.OpenAIResponsesSolSlotClaimed(ctx, connection)
		if err != nil {
			return out, err
		}
		if _, err = s.currentOpenAIProbeTarget(ctx, op, t, authorize); err != nil {
			return out, err
		}
		if taken {
			out.Reason = "original-confirmation-required"
			return out, nil
		}
	}
	if x, ok := p.target(t, time.Now()); ok {
		if priceHead, ready := p.priceHead(ctx, t, x.Price); ready {
			offer := p.offer(t, x, op, priceHead)
			out.Offer, out.Status, out.Reason = &offer, "ready", ""
		}
	} else if p != nil && p.purpose() == "" && p.Grant.approvalFailure() == "unproven-input-bound" {
		out.Reason = "unproven-input-bound"
	}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return out, ErrModelQueryForbidden
	}
	return out, nil
}

func (s *PlatformChannels) VerifyOpenAITextProbe(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, in PlatformOpenAITextProbeInput, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	return s.verifyOpenAIProbe(ctx, op, connection, in, false, authorize)
}
func (s *PlatformChannels) VerifyOpenAIPlainChatVerification(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, in PlatformOpenAITextProbeInput, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	return s.verifyOpenAIProbe(ctx, op, connection, in, true, authorize)
}
func (s *PlatformChannels) verifyOpenAIProbe(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, in PlatformOpenAITextProbeInput, plain bool, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	out := PlatformOpenAITextProbeView{Model: in.Model, Status: "unavailable"}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return out, ErrModelQueryForbidden
	}
	t, err := s.openAITextTarget(ctx, connection, in.Model)
	if err != nil {
		return out, err
	}
	if !t.meta.Enabled || !t.meta.KeyPresent || t.meta.Revision != in.CredentialRevision || t.model.Version != in.ModelVersion {
		return out, d.ErrConflict
	}
	out.ConnectionID, out.ModelVersion, out.CredentialRevision = connection, t.model.Version, t.meta.Revision
	p := s.openAIProbe(plain)
	if plain && p == nil {
		return out, d.ErrNotFound
	}
	out.Purpose = p.purpose()
	originalMode := p.solOriginalMode(t)
	if !plain && t.model.Model == governed.OpenAISolCountModel && !originalMode {
		return out, d.ErrConflict
	}
	if originalMode && !aicapability.ValidOpenAIResponsesRequestKey(in.OriginalRequestKey) {
		return out, d.ErrInvalid
	}
	if current, ok, err := p.result(ctx, op.Organization, t); err != nil || ok {
		if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
			return out, identityErr
		}
		if err == nil && (originalMode || current.OriginalReceipt) {
			return out, d.ErrConflict
		}
		return current, err
	}
	c, ok := p.target(t, time.Now())
	if !ok {
		return out, d.ErrConflict
	}
	priceHead, ready := p.priceHead(ctx, t, c.Price)
	if !ready || p.offer(t, c, op, priceHead).ID != in.OfferID {
		return out, d.ErrConflict
	}
	w, ok := p.Grant.wire(in.Model, c.MaximumOutputTokens)
	if !ok || w.Digest() != c.WireSHA {
		return out, d.ErrInvalid
	}
	var quoteExpires time.Time
	if !plain {
		reviewedPrice, proven := p.Grant.Bounds.ReviewedRate(c.Model, c.Price.ServiceTier, w.Digest(), c.BoundsProofVersion, int64(c.MaximumInputTokens), int64(c.MaximumOutputTokens))
		if !proven || !c.Price.MatchesReviewed(reviewedPrice) {
			return out, d.ErrConflict
		}
		quoteExpires = openAIProbeQuoteExpiry(p.Grant.ValidUntil, c.Price.ValidUntil, reviewedPrice.ValidUntil)
	}
	sameTarget := func(active context.Context) bool {
		fresh, err := s.currentOpenAIProbeTarget(active, op, t, authorize)
		if err != nil || originalMode && fresh.registrationRevision != t.registrationRevision {
			return false
		}
		allowed, ready := p.target(fresh, time.Now())
		if s.openAIProbe(plain) != p || !ready || allowed != c {
			return false
		}
		head, valid := p.priceHead(active, fresh, allowed.Price)
		return valid && head == priceHead && p.offer(fresh, allowed, op, head).ID == in.OfferID
	}
	offer := p.offer(t, c, op, priceHead)
	promptVersion := aicapability.OpenAITextProbeVersion
	if plain {
		promptVersion = aicapability.OpenAIPlainChatVerificationVersion
	}
	now := time.Now().UTC()
	fact := aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference: p.reference(t), ClaimRevision: p.Grant.Version, Account: aicapability.OpenAITextProbeAccount, ConnectionID: connection,
			EndpointSHA: t.meta.EndpointDigest, PriceID: c.Price.Reference, OpenAI: &aicapability.OpenAITextProbeEvidence{
				Purpose: p.purpose(), PriceHead: priceHead,
				GrantVersion: p.Grant.Version, GrantFingerprint: p.Grant.Policy().GrantFingerprint, CredentialRevision: t.meta.Revision, ModelRevision: t.model.Version,
				BoundsProofVersion: c.BoundsProofVersion, WireSHA: c.WireSHA, Price: c.Price, WorstCaseUSDMicros: offer.WorstCaseUSDMicros}},
		InvocationID: aicapability.OpenAITextProbeInvocationID(p.reference(t)), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member,
		BillingMode: aicapability.ModelPlatformVerification, Capability: aicapability.CapabilityPlatformModelVerification,
		Operation: aicapability.OperationPlatformModelVerification, Outcome: aicapability.InvocationDispatched,
		ProviderID: "openai", ModelID: in.Model, CredentialReference: t.meta.Reference, PolicyVersion: p.Grant.Version,
		PromptVersion: promptVersion, ConfigurationVersion: t.model.Version, Currency: "USD", Attempt: 1,
		InputHash: w.Digest(), StartedAt: now, MaximumPromptTokens: int64(c.MaximumInputTokens), MaximumCompletionTokens: int64(c.MaximumOutputTokens),
	}
	policy := p.Grant.Policy()
	if originalMode {
		fact.PlatformVerification.OpenAI.Confirmation = &aicapability.OpenAIResponsesProbeConfirmation{
			Version: aicapability.OpenAIResponsesConfirmationVersion, RequestKey: in.OriginalRequestKey, Project: op.Project,
			RegistrationRevision: t.registrationRevision, OfferID: in.OfferID, Expires: quoteExpires}
		policy.RequireResponsesConfirmation = true
	}
	claimed, err := p.Ledger.ClaimOpenAITextProbe(ctx, fact, policy, sameTarget)
	if errors.Is(err, store.ErrOpenAIResponsesOriginalClaimed) {
		return out, d.ErrConflict
	}
	if errors.Is(err, store.ErrOpenAITextProbeBudget) {
		out.Reason = "test-budget-exhausted"
		return out, nil
	}
	if errors.Is(err, store.ErrOpenAITextProbePending) {
		out.Reason = "prior-test-awaits-verification"
		return out, nil
	}
	if err != nil || !claimed {
		if originalMode {
			return out, d.ErrOutcomeUnknown
		}
		v, found, readErr := p.result(ctx, op.Organization, t)
		if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
			return out, identityErr
		}
		if found && readErr == nil {
			return v, nil
		}
		out.Status = "unknown"
		return out, nil
	}
	observation := governed.OpenAITextProbeObservation{}
	if sameTarget(ctx) {
		secret, err := p.Secrets.Resolve(ctx, credential.PlatformOwner, connection, t.meta.Reference)
		if err == nil && secret.Metadata == t.meta && secret.APIKey != "" {
			if plain {
				observation = governed.SendOpenAITextProbe(ctx, w, fact.InvocationID, secret.APIKey, sameTarget, p.Transport)
			} else {
				observation = governed.SendApprovedOpenAITextProbe(ctx, w, fact.InvocationID, secret.APIKey, quoteExpires, sameTarget, p.Transport)
			}
		}
	}
	recordOpenAITextProbeObservation(ctx, p.Ledger, fact, c, observation)
	// Only the reread stored result is authoritative, including an ACK lost
	// after a committed terminal; no in-memory result becomes verification.
	if originalMode {
		result, err := s.OpenAIResponsesOriginalReceipt(ctx, op, connection, in.OriginalRequestKey, authorize)
		if err != nil {
			return out, d.ErrOutcomeUnknown
		}
		return result, nil
	}
	v, found, readErr := p.result(ctx, op.Organization, t)
	if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
		return out, identityErr
	}
	if found && readErr == nil {
		return v, nil
	}
	out.Status = "unknown"
	return out, nil
}

func recordOpenAITextProbeObservation(ctx context.Context, ledger openAITextProbeLedger, fact aicapability.InvocationRecord,
	c PlatformOpenAITextProbeTarget, observation governed.OpenAITextProbeObservation) {
	// An authorized send belongs to the original payer even if the browser
	// disconnected or the viewer's membership changed during the response.
	fact.PlatformVerification.Sent = observation.Sent
	switch {
	case !observation.Sent:
		fact.Outcome = aicapability.InvocationFailed
		fact.ErrorCode = "rejected_before_dispatch"
		fact.FinishedAt = time.Now().UTC()
	case !observation.Usage.Known:
		fact.ErrorCode = observation.Status
		fact.ProviderRequestID = observation.RequestHash
	default:
		fact.ProviderRequestID = observation.RequestHash
		fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = observation.Usage.PromptTokens, observation.Usage.CompletionTokens, observation.Usage.TotalTokens
		fact.BillableUsage, fact.UsageKnown = observation.Usage.BillableUsage, true
		fact.FinishedAt = time.Now().UTC()
		fact.Outcome = aicapability.InvocationUsageObservedFailed
		fact.ErrorCode = "probe_reply_unverified"
		if fact.PromptTokens > c.MaximumInputTokens || fact.CompletionTokens > c.MaximumOutputTokens {
			fact.ErrorCode = "probe_usage_bound_exceeded"
		} else if observation.Passed {
			fact.Outcome = aicapability.InvocationSucceeded
			fact.ErrorCode = ""
			fact.PlatformVerification.Passed = true
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	_ = ledger.RecordInvocation(finish, fact)
	cancel()
}

func (s *PlatformChannels) verifiedOpenAITextProbe(ctx context.Context, org, connection, model string) bool {
	t, err := s.openAITextTarget(ctx, connection, model)
	if err != nil {
		return false
	}
	v, found, err := s.OpenAITextProbe.result(ctx, org, t)
	return err == nil && found && !v.OriginalReceipt && v.Status == "verified"
}
