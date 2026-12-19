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
		wire, ok := governed.NewOpenAITextProbeWire(x.Model, x.MaximumOutputTokens)
		if !ok || wire.Digest() != x.WireSHA {
			return "unproven-input-bound"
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
	if !g.Policy().Active(g.ValidFrom) || len(g.Targets) < 1 || len(g.Targets) > 32 {
		return false
	}
	seen := map[[2]string]bool{}
	for _, x := range g.Targets {
		key := [2]string{x.ConnectionID, x.Model}
		price, ok := x.Price.Cost(int64(x.MaximumInputTokens), int64(x.MaximumOutputTokens))
		if seen[key] || !credential.IsRegisteredConnection(x.ConnectionID) || !aicapability.ValidRegisteredPlatformTextModel(x.Model) ||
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

type openAITextProbeLedger interface {
	RecordInvocation(context.Context, aicapability.InvocationRecord) error
	FindOpenAITextProbe(context.Context, string, string) (aicapability.InvocationRecord, bool, error)
	ClaimOpenAITextProbe(context.Context, aicapability.InvocationRecord, aicapability.OpenAITextProbeBudgetPolicy, func(context.Context) bool) (bool, error)
}

type PlatformOpenAITextProbe struct {
	Grant     PlatformOpenAITextProbeGrant
	Ledger    openAITextProbeLedger
	Secrets   credential.SecretReader
	Transport http.RoundTripper
}

type PlatformOpenAITextProbeOperator struct{ Organization, Project, Actor, Member string }

type PlatformOpenAITextProbeOffer struct {
	QuoteToken         string     `json:"quoteToken,omitempty"`
	QuoteExpires       *time.Time `json:"quoteExpires,omitempty"`
	ID                 string     `json:"id"`
	ModelVersion       string     `json:"modelVersion"`
	CredentialRevision int64      `json:"credentialRevision,string"`
	WorstCaseUSDMicros int64      `json:"worstCaseUsdMicros"`
}

type PlatformOpenAITextProbeInput struct {
	Model              string `json:"model"`
	ModelVersion       string `json:"modelVersion"`
	CredentialRevision int64  `json:"credentialRevision,string"`
	OfferID            string `json:"offerId"`
}

type PlatformOpenAITextProbeView struct {
	MiniProtocol       string                        `json:"miniProtocol,omitempty"`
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
	meta  credential.Metadata
	model d.PlatformTextModel
}

func (s *PlatformChannels) openAITextTarget(ctx context.Context, connection, model string) (openAITextTarget, error) {
	var zero openAITextTarget
	if s == nil || s.Catalog == nil || s.Catalog.Managed == nil || !credential.IsRegisteredConnection(connection) ||
		!aicapability.ValidRegisteredPlatformTextModel(model) {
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
	return openAITextTarget{meta: meta, model: v.TextModels[i]}, nil
}

func (t openAITextTarget) reference() string {
	return aicapability.OpenAITextProbeReference(t.meta.ConnectionID, t.meta.Reference, t.meta.EndpointDigest, t.model.Model, t.model.Version)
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

func (p *PlatformOpenAITextProbe) target(t openAITextTarget, now time.Time) (PlatformOpenAITextProbeTarget, bool) {
	if p == nil || p.Ledger == nil || p.Secrets == nil || p.Transport == nil ||
		!p.Grant.Validate() || !p.Grant.Policy().Active(now) || !t.meta.Enabled || !t.meta.KeyPresent {
		return PlatformOpenAITextProbeTarget{}, false
	}
	for _, r := range p.Grant.Targets {
		if r.ConnectionID == t.meta.ConnectionID && r.CredentialRevision == t.meta.Revision && r.Model == t.model.Model && r.Price.Model == t.model.Model && r.Price.Active(now) {
			return r, true
		}
	}
	return PlatformOpenAITextProbeTarget{}, false
}

func (p *PlatformOpenAITextProbe) offer(t openAITextTarget, c PlatformOpenAITextProbeTarget, op PlatformOpenAITextProbeOperator) PlatformOpenAITextProbeOffer {
	worst, _ := c.Price.Cost(int64(c.MaximumInputTokens), int64(c.MaximumOutputTokens))
	// The digest binds exact live credential, registered version, short-wire
	// contract, authority, price, time window and payer ceiling.
	raw, _ := json.Marshal([]any{c, p.Grant.Policy(), t.reference(), op.Project, op.Member, aicapability.OpenAITextProbeVersion})
	return PlatformOpenAITextProbeOffer{ID: aicapability.ScopedCommandID("oaip-offer-", "openai-platform-confirm-v1", op.Organization, op.Actor, string(raw)),
		ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, WorstCaseUSDMicros: worst}
}

func (p *PlatformOpenAITextProbe) result(ctx context.Context, org string, t openAITextTarget) (PlatformOpenAITextProbeView, bool, error) {
	view := PlatformOpenAITextProbeView{ConnectionID: t.meta.ConnectionID, Model: t.model.Model, ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, Status: "unavailable"}
	if p == nil || p.Ledger == nil || !t.meta.Enabled || !t.meta.KeyPresent {
		return view, false, nil
	}
	f, ok, err := p.Ledger.FindOpenAITextProbe(ctx, org, aicapability.OpenAITextProbeInvocationID(t.reference()))
	if err != nil || !ok {
		return view, ok, err
	}
	if meta := f.PlatformVerification; meta == nil || meta.OpenAI == nil || meta.Reference != t.reference() || meta.OpenAI.CredentialRevision != t.meta.Revision ||
		meta.OpenAI.ModelRevision != t.model.Version || f.ModelID != t.model.Model {
		return view, false, d.ErrUnavailable
	}
	return renderOpenAITextProbeFact(view, f)
}

func renderOpenAITextProbeFact(view PlatformOpenAITextProbeView, f aicapability.InvocationRecord) (PlatformOpenAITextProbeView, bool, error) {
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
		if time.Since(f.FinishedAt) > 7*24*time.Hour {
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
	out := PlatformOpenAITextProbeView{Model: model, Status: "unavailable"}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return out, ErrModelQueryForbidden
	}
	t, err := s.openAITextTarget(ctx, connection, model)
	if err != nil {
		return out, err
	}
	out.ConnectionID, out.ModelVersion, out.CredentialRevision = connection, t.model.Version, t.meta.Revision
	p := s.OpenAITextProbe
	current, hasResult, err := p.result(ctx, op.Organization, t)
	if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
		return out, identityErr
	}
	if err != nil || hasResult {
		return current, err
	}
	if x, ok := p.target(t, time.Now()); ok {
		offer := p.offer(t, x, op)
		out.Offer = &offer
		out.Status = "ready"
	} else {
		out.Reason = "no-priced-approval"
		if p != nil && p.Grant.approvalFailure() == "unproven-input-bound" {
			out.Reason = "unproven-input-bound"
		}
	}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return out, ErrModelQueryForbidden
	}
	return out, nil
}

func (s *PlatformChannels) VerifyOpenAITextProbe(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, in PlatformOpenAITextProbeInput, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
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
	p := s.OpenAITextProbe
	if current, ok, err := p.result(ctx, op.Organization, t); err != nil || ok {
		if _, identityErr := s.currentOpenAIProbeTarget(ctx, op, t, authorize); identityErr != nil {
			return out, identityErr
		}
		return current, err
	}
	c, ok := p.target(t, time.Now())
	if !ok || p.offer(t, c, op).ID != in.OfferID {
		return out, d.ErrConflict
	}
	w, ok := governed.NewOpenAITextProbeWire(in.Model, c.MaximumOutputTokens)
	if !ok || w.Digest() != c.WireSHA {
		return out, d.ErrInvalid
	}
	reviewedPrice, proven := p.Grant.Bounds.ReviewedRate(c.Model, c.Price.ServiceTier, w.Digest(), c.BoundsProofVersion,
		int64(c.MaximumInputTokens), int64(c.MaximumOutputTokens))
	if !proven || !c.Price.MatchesReviewed(reviewedPrice) {
		return out, d.ErrConflict
	}
	quoteExpires := openAIProbeQuoteExpiry(p.Grant.ValidUntil, c.Price.ValidUntil, reviewedPrice.ValidUntil)
	sameTarget := func(active context.Context) bool {
		fresh, err := s.currentOpenAIProbeTarget(active, op, t, authorize)
		if err != nil {
			return false
		}
		allowed, ready := p.target(fresh, time.Now())
		return s.OpenAITextProbe == p && ready && allowed == c && p.offer(fresh, allowed, op).ID == in.OfferID
	}
	offer := p.offer(t, c, op)
	now := time.Now().UTC()
	fact := aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference: t.reference(), ClaimRevision: p.Grant.Version, Account: aicapability.OpenAITextProbeAccount, ConnectionID: connection,
			EndpointSHA: t.meta.EndpointDigest, PriceID: c.Price.Reference, OpenAI: &aicapability.OpenAITextProbeEvidence{
				GrantVersion: p.Grant.Version, GrantFingerprint: p.Grant.Policy().GrantFingerprint, CredentialRevision: t.meta.Revision, ModelRevision: t.model.Version,
				BoundsProofVersion: c.BoundsProofVersion, WireSHA: c.WireSHA, Price: c.Price, WorstCaseUSDMicros: offer.WorstCaseUSDMicros}},
		InvocationID: aicapability.OpenAITextProbeInvocationID(t.reference()), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member,
		BillingMode: aicapability.ModelPlatformVerification, Capability: aicapability.CapabilityPlatformModelVerification,
		Operation: aicapability.OperationPlatformModelVerification, Outcome: aicapability.InvocationDispatched,
		ProviderID: "openai", ModelID: in.Model, CredentialReference: t.meta.Reference, PolicyVersion: p.Grant.Version,
		PromptVersion: aicapability.OpenAITextProbeVersion, ConfigurationVersion: t.model.Version, Currency: "USD", Attempt: 1,
		InputHash: w.Digest(), StartedAt: now, MaximumPromptTokens: int64(c.MaximumInputTokens), MaximumCompletionTokens: int64(c.MaximumOutputTokens),
	}
	claimed, err := p.Ledger.ClaimOpenAITextProbe(ctx, fact, p.Grant.Policy(), sameTarget)
	if errors.Is(err, store.ErrOpenAITextProbeBudget) {
		out.Reason = "test-budget-exhausted"
		return out, nil
	}
	if errors.Is(err, store.ErrOpenAITextProbePending) {
		out.Reason = "prior-test-awaits-verification"
		return out, nil
	}
	if err != nil || !claimed {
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
			observation = governed.SendOpenAITextProbe(ctx, w, fact.InvocationID, secret.APIKey, quoteExpires, sameTarget, p.Transport)
		}
	}
	recordOpenAITextProbeObservation(ctx, p.Ledger, fact, c, observation)
	// Only the reread stored result is authoritative, including an ACK lost
	// after a committed terminal; no in-memory result becomes verification.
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
	return err == nil && found && v.Status == "verified"
}
