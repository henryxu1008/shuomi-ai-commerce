package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

const miniPurpose = aicapability.OpenAIFixedMiniDiagnosticPurpose
const miniModel = aicapability.OpenAIFixedMiniDiagnosticModel

// FixedMiniDiagnostic is a maintenance-only route. The ordinary application
// can mount only the operator-bound, count-gated Responses path.
type FixedMiniDiagnostic struct {
	activation      *FixedMiniActivation
	Grant           FixedMiniGrant
	Ledger          openAITextProbeLedger
	Prices          *d.PlatformPricesService
	Secrets         credential.SecretReader
	Transport       http.RoundTripper
	MiniQuoteSigner *FixedMiniQuoteSigner
}

type FixedMiniGrant struct {
	MiniReview     aicapability.MiniProbeReview `json:"-"`
	Version        string                       `json:"version"`
	ValidFrom      time.Time                    `json:"validFrom"`
	ValidUntil     time.Time                    `json:"validUntil"`
	LimitUSDMicros int64                        `json:"limitUsdMicros"`
	Targets        []FixedMiniTargetApproval    `json:"targets"`
}

type FixedMiniTargetApproval struct {
	PlatformOpenAITextProbeTarget
	MiniProtocol string `json:"miniProtocol,omitempty"`
}

type FixedMiniInput struct {
	PlatformOpenAITextProbeInput
	QuoteToken string `json:"quoteToken"`
}

func (x FixedMiniTargetApproval) miniVersion() string {
	switch x.MiniProtocol {
	case "", aicapability.OpenAIFixedMiniResponsesVersion:
		return aicapability.OpenAIFixedMiniResponsesVersion
	case aicapability.OpenAIFixedMiniDiagnosticVersion:
		return aicapability.OpenAIFixedMiniDiagnosticVersion
	}
	return ""
}

func (g FixedMiniGrant) Policy() aicapability.OpenAITextProbeBudgetPolicy {
	g.Targets = slices.Clone(g.Targets)
	identity := g
	identity.Targets = slices.Clone(g.Targets)
	for i, x := range identity.Targets {
		identity.Targets[i].MiniProtocol = x.miniVersion()
		if x.miniVersion() == aicapability.OpenAIFixedMiniDiagnosticVersion {
			identity.Targets[i].MiniProtocol = ""
		}
	}
	raw, err := json.Marshal(identity)
	if err != nil {
		return aicapability.OpenAITextProbeBudgetPolicy{}
	}
	h := sha256.Sum256(raw)
	approved := func(connection, version string, ev aicapability.OpenAITextProbeEvidence, input, output int64) bool {
		for _, x := range g.Targets {
			if x.ConnectionID != connection || x.CredentialRevision != ev.CredentialRevision || x.Model != miniModel ||
				x.miniVersion() != version || x.WireSHA != ev.WireSHA || x.BoundsProofVersion != ev.BoundsProofVersion ||
				x.Price != ev.Price || int64(x.MaximumInputTokens) != input || int64(x.MaximumOutputTokens) != output {
				continue
			}
			w, ok := governed.NewFixedMiniTextProbeWire(x.miniVersion())
			return ok && w.Digest() == ev.WireSHA
		}
		return false
	}
	return aicapability.OpenAITextProbeBudgetPolicy{MiniWireApproved: approved, MiniReview: g.MiniReview, GrantVersion: g.Version,
		GrantFingerprint: hex.EncodeToString(h[:]), ValidFrom: g.ValidFrom, ValidUntil: g.ValidUntil, LimitUSD: g.LimitUSDMicros}
}

func (g FixedMiniGrant) validForReceiptRead() bool {
	if !g.Policy().Active(g.ValidFrom) || len(g.Targets) < 1 || len(g.Targets) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, x := range g.Targets {
		price, ok := x.Price.Cost(int64(x.MaximumInputTokens), int64(x.MaximumOutputTokens))
		if seen[x.ConnectionID] || !credential.IsRegisteredConnection(x.ConnectionID) || x.Model != miniModel || x.miniVersion() == "" ||
			x.CredentialRevision <= 0 || !d.ValidFact(x.BoundsProofVersion, 128) || !aicapability.ValidOpenAITextProbeGrantFingerprint(x.WireSHA) ||
			x.Price.Model != miniModel || x.MaximumInputTokens != aicapability.OpenAITextProbeMaximumInput || x.MaximumOutputTokens != aicapability.OpenAITextProbeMaximumOutput ||
			!ok || price <= 0 || price > g.LimitUSDMicros || g.ValidFrom.Before(x.Price.ValidFrom) || g.ValidUntil.After(x.Price.ValidUntil) {
			return false
		}
		seen[x.ConnectionID] = true
	}
	return true
}

func (p *FixedMiniDiagnostic) target(t openAITextTarget, now time.Time) (FixedMiniTargetApproval, bool) {
	g := p.Grant
	if p.Transport == nil || p.Secrets == nil || g.MiniReview == nil || p.MiniQuoteSigner == nil || !g.validForReceiptRead() || !g.Policy().Active(now) {
		return FixedMiniTargetApproval{}, false
	}
	for _, x := range g.Targets {
		if x.ConnectionID == t.meta.ConnectionID && x.CredentialRevision == t.meta.Revision && x.Price.Active(now) {
			return x, true
		}
	}
	return FixedMiniTargetApproval{}, false
}

// reviewedTarget proves the exact bytes before making an offer and again at
// the handoff gate. A deployment proposal alone can never supply cost evidence.
func (p *FixedMiniDiagnostic) reviewedTarget(target FixedMiniTargetApproval) (governed.OpenAITextProbeWire, aicapability.OpenAITextProbePrice, bool) {
	wire, ok := governed.NewFixedMiniTextProbeWire(target.miniVersion())
	if !ok || wire.Digest() != target.WireSHA || p.Grant.MiniReview == nil {
		return governed.OpenAITextProbeWire{}, aicapability.OpenAITextProbePrice{}, false
	}
	reviewed, ok := p.Grant.MiniReview(wire.Digest(), target.BoundsProofVersion, int64(target.MaximumInputTokens), int64(target.MaximumOutputTokens))
	return wire, reviewed, ok && target.Price.MatchesReviewed(reviewed)
}

func (p *FixedMiniDiagnostic) reference(t openAITextTarget) string {
	return aicapability.OpenAIFixedMiniReference(t.meta.ConnectionID, t.meta.Reference, t.meta.EndpointDigest, t.model.Version)
}
func (p *FixedMiniDiagnostic) offer(t openAITextTarget, c FixedMiniTargetApproval, op PlatformOpenAITextProbeOperator, head string) PlatformOpenAITextProbeOffer {
	worst, _ := c.Price.Cost(int64(c.MaximumInputTokens), int64(c.MaximumOutputTokens))
	if c.miniVersion() == aicapability.OpenAIFixedMiniDiagnosticVersion {
		c.MiniProtocol = ""
	} else {
		c.MiniProtocol = c.miniVersion()
	}
	raw, _ := json.Marshal([]any{c, p.Grant.Policy(), p.reference(t), op.Project, op.Member, aicapability.OpenAITextProbeVersion, miniPurpose, head})
	return PlatformOpenAITextProbeOffer{ID: aicapability.ScopedCommandID("oaip-offer-", "openai-platform-confirm-v1", op.Organization, op.Actor, string(raw)),
		ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, WorstCaseUSDMicros: worst}
}

func (p *FixedMiniDiagnostic) priceHead(ctx context.Context, t openAITextTarget, c aicapability.OpenAITextProbePrice) (string, bool) {
	if p.Prices == nil || t.model.PriceID != c.Reference {
		return "", false
	}
	row, err := p.Prices.Current(ctx)
	if err != nil || row.Payload.PlatformPrices == nil {
		return "", false
	}
	now := time.Now()
	for _, line := range row.Payload.PlatformPrices.Prices {
		validTierUnit := line.UsageVersion == "openai-text-v1" && !line.EffectiveFrom.After(c.ValidFrom) && !line.EffectiveUntil.Before(c.ValidUntil)
		if line.ID == c.Reference && line.Version == c.Version && line.PlatformConnectionID == t.meta.ConnectionID &&
			line.Model == t.model.Model && line.Provider == "openai" && line.Channel == credential.OfficialOpenAIChannel &&
			line.Region == "global" && line.ServiceType == "standard-sync" && line.Currency == "USD" && line.SourceURL == c.Source &&
			validTierUnit &&
			line.Rates.InputText == c.InputUSDMicros && line.Rates.OutputText == c.OutputUSDMicros &&
			!now.Before(line.EffectiveFrom) && now.Before(line.EffectiveUntil) {
			return row.ID, true
		}
	}
	return "", false
}

type fixedMiniTarget struct {
	openAITextTarget
	registration credential.Registration
}

func miniDiagnosticRevision(connection string, registration int64, publication string) string {
	return aicapability.ScopedCommandID("mini-", aicapability.OpenAIFixedMiniDiagnosticVersion, connection, strconv.FormatInt(registration, 10), publication)
}
func (s *PlatformChannels) fixedMiniProbe() *FixedMiniDiagnostic {
	if s == nil || s.OpenAIFixedMiniDiagnostic == nil {
		return nil
	}
	p := s.OpenAIFixedMiniDiagnostic
	if p.Ledger == nil || p.Prices == nil || !p.Grant.validForReceiptRead() {
		return nil
	}
	return p
}
func (s *PlatformChannels) miniTarget(ctx context.Context, conn string) (fixedMiniTarget, error) {
	var zero fixedMiniTarget
	if s == nil || s.Catalog == nil || s.Catalog.Managed == nil || !credential.IsRegisteredConnection(conn) {
		return zero, d.ErrNotFound
	}
	m := s.Catalog.Managed
	reg, e := m.Registrations.Registration(ctx, credential.PlatformOwner, conn)
	if e != nil || reg.Template != credential.OfficialMiniTemplate || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != conn || reg.Revision <= 0 {
		return zero, d.ErrNotFound
	}
	meta, e := m.Metadata.Metadata(ctx, credential.PlatformOwner, conn)
	if e != nil || !reg.Matches(meta) || meta != meta.WithIdentity() || meta.OrganizationID != credential.PlatformOwner ||
		meta.ConnectionID != conn || meta.Provider != "openai" || meta.Channel != credential.OfficialOpenAIChannel ||
		meta.BaseURL != credential.OfficialOpenAIBaseURL || meta.Region != "global" || !meta.Enabled || !meta.KeyPresent {
		return zero, d.ErrConflict
	}
	c, v, e := s.read(ctx, conn)
	if errors.Is(e, d.ErrNotFound) {
		v = d.NoRevision
	} else if e != nil || len(c.TextModels) != 0 {
		return zero, d.ErrUnavailable
	}
	return fixedMiniTarget{openAITextTarget{meta: meta, model: d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: miniModel, PriceID: c.PriceID}, Version: miniDiagnosticRevision(conn, reg.Revision, v)}}, reg}, nil
}
func sameFixedMini(a, b fixedMiniTarget) bool {
	return a.meta == b.meta && a.registration == b.registration && a.model.Version == b.model.Version && a.model.PriceID == b.model.PriceID
}
func miniView(t fixedMiniTarget) PlatformOpenAITextProbeView {
	return PlatformOpenAITextProbeView{ConnectionID: t.meta.ConnectionID, Model: miniModel, ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, Status: "unavailable"}
}

// miniReceipt is never a send path. A read without the original key may see only
// that this logical slot has already been consumed, never another operator's result.
func (p *FixedMiniDiagnostic) miniReceipt(ctx context.Context, op PlatformOpenAITextProbeOperator, t fixedMiniTarget, key, offer string) (PlatformOpenAITextProbeView, bool, error) {
	view := miniView(t)
	f, found, err := p.Ledger.FindOpenAITextProbe(ctx, op.Organization, aicapability.OpenAIFixedMiniInvocationID(t.meta.ConnectionID))
	if err != nil || !found {
		return view, found, err
	}
	if key == "" {
		view.Reason = "original-test-record-exists"
		return view, true, nil
	}
	ev := f.PlatformVerification
	if !matchesMiniReceipt(f, op, t, key) || offer != "" && ev.OpenAI.Mini.OfferID != offer || ev.Reference != p.reference(t.openAITextTarget) {
		return view, true, d.ErrNotFound
	}
	if failure := ev.OpenAI.Mini.CountFailure; failure != "" {
		view.MiniProtocol, view.Reason, view.Status = f.PromptVersion, failure, "failed"
		return view, true, nil
	}
	view.MiniProtocol = f.PromptVersion // Show what was actually tested, regardless of the current selection.
	if f.Outcome == aicapability.InvocationSucceeded {
		if head, ok := p.priceHead(ctx, t.openAITextTarget, ev.OpenAI.Price); !ok || head != ev.OpenAI.PriceHead {
			view.Reason = "verification-configuration-changed"
			return view, true, nil
		}
	}
	return renderOpenAITextProbeFact(view, f, nil)
}

func matchesMiniReceipt(f aicapability.InvocationRecord, op PlatformOpenAITextProbeOperator, t fixedMiniTarget, key string) bool {
	ev := f.PlatformVerification
	return ev != nil && ev.OpenAI != nil && ev.OpenAI.Mini != nil && ev.OpenAI.Purpose == miniPurpose &&
		ev.ConnectionID == t.meta.ConnectionID && ev.EndpointSHA == t.meta.EndpointDigest && f.CredentialReference == t.meta.Reference &&
		ev.OpenAI.CredentialRevision == t.meta.Revision && ev.OpenAI.Mini.RegistrationRevision == t.registration.Revision &&
		f.TenantID == op.Organization && f.UserID == op.Actor && f.MemberID == op.Member && ev.OpenAI.Mini.Project == op.Project &&
		ev.OpenAI.Mini.RequestKey == key && f.ModelID == miniModel
}

// A retained receipt belongs to the original publication. The ordinary test
// service cannot issue an old offer or confer current eligibility from it.
func (s *PlatformChannels) originalMiniReceipt(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	var zero PlatformOpenAITextProbeView
	tests := s.TextTests
	allowed := func() bool {
		if !s.openAIProbeActor(op, authorize, ctx) || s.TextTests != tests || tests.cfg.Operator != op {
			return false
		}
		p := s.OpenAIFixedMiniDiagnostic
		return p == nil || p.activation == nil || p.activation.Operator == op && p.activation.ConnectionID == conn
	}
	if !allowed() {
		return zero, ErrModelQueryForbidden
	}
	if key == "" {
		return zero, d.ErrNotFound
	}
	if !aicapability.ValidOpenAIFixedMiniRequestKey(key) {
		return zero, d.ErrInvalid
	}
	t, err := s.miniTarget(ctx, conn)
	if err != nil {
		return zero, err
	}
	if tests.ledger == nil {
		return zero, d.ErrUnavailable
	}
	f, found, err := tests.ledger.FindOpenAITextProbe(ctx, op.Organization, aicapability.OpenAIFixedMiniInvocationID(conn))
	if err != nil {
		return zero, err
	}
	current, e := s.miniTarget(ctx, conn)
	if !allowed() {
		return zero, ErrModelQueryForbidden
	}
	if e != nil || !sameFixedMini(t, current) {
		return zero, d.ErrConflict
	}
	if !found || !matchesMiniReceipt(f, op, t, key) {
		return zero, d.ErrNotFound
	}
	ev := f.PlatformVerification
	t.model.Version = ev.OpenAI.ModelRevision
	if ev.Reference != aicapability.OpenAIFixedMiniReference(conn, t.meta.Reference, t.meta.EndpointDigest, t.model.Version) {
		return zero, d.ErrNotFound
	}
	view := miniView(t)
	view.MiniProtocol = f.PromptVersion
	if failure := ev.OpenAI.Mini.CountFailure; failure != "" {
		view.Status, view.Reason = "failed", failure
		return view, nil
	}
	view, _, err = renderOpenAITextFact(view, f, nil, false)
	return view, err
}

func (s *PlatformChannels) FixedMiniTextDiagnostic(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, input *FixedMiniInput, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	if !s.openAIProbeActor(op, authorize, ctx) {
		return PlatformOpenAITextProbeView{}, ErrModelQueryForbidden
	}
	if s.TextTests != nil {
		if input != nil {
			return PlatformOpenAITextProbeView{}, d.ErrConflict
		}
		return s.originalMiniReceipt(ctx, op, conn, key, authorize)
	}
	p := s.fixedMiniProbe()
	if p == nil {
		return PlatformOpenAITextProbeView{}, d.ErrNotFound
	}
	if p.activation != nil && (p.activation.Operator != op || p.activation.ConnectionID != conn) {
		return PlatformOpenAITextProbeView{}, ErrModelQueryForbidden
	}
	if (input != nil || key != "") && !aicapability.ValidOpenAIFixedMiniRequestKey(key) {
		return PlatformOpenAITextProbeView{}, d.ErrInvalid
	}
	t, err := s.miniTarget(ctx, conn)
	if err != nil {
		return PlatformOpenAITextProbeView{}, err
	}
	out := miniView(t)
	live := func(active context.Context) bool {
		if !s.openAIProbeActor(op, authorize, active) {
			return false
		}
		f, e := s.miniTarget(active, conn)
		return e == nil && sameFixedMini(f, t) && s.fixedMiniProbe() == p && (p.activation == nil || p.activation.Operator == op && p.activation.ConnectionID == conn)
	}
	offerID := ""
	if input != nil {
		if input.Model != miniModel || input.CredentialRevision != t.meta.Revision || input.ModelVersion != t.model.Version {
			return out, d.ErrConflict
		}
		offerID = input.OfferID
	}
	read := func() (PlatformOpenAITextProbeView, bool, error) {
		v, ok, e := p.miniReceipt(ctx, op, t, key, offerID)
		if !live(ctx) {
			return out, false, ErrModelQueryForbidden
		}
		return v, ok, e
	}
	old, found, e := read()
	if e != nil || found {
		return old, e
	}
	if key != "" && input == nil {
		return out, d.ErrNotFound
	}
	target, allowed := p.target(t.openAITextTarget, time.Now())
	head, ready := p.priceHead(ctx, t.openAITextTarget, target.Price)
	if !allowed || !ready || !live(ctx) || (target.BoundsProofVersion == miniReviewVersion) != (p.activation != nil) {
		if input != nil {
			return out, d.ErrConflict
		}
		out.Reason = "no-priced-approval"
		if p.Grant.MiniReview == nil {
			out.Reason = "unproven-input-bound"
		}
		return out, nil
	}
	offer := p.offer(t.openAITextTarget, target, op, head)
	if p.Grant.MiniReview == nil || p.MiniQuoteSigner == nil {
		return out, d.ErrConflict
	}
	wire, reviewed, ok := p.reviewedTarget(target)
	if !ok {
		if input != nil {
			return out, d.ErrConflict
		}
		out.Reason = "unproven-input-bound"
		return out, nil
	}
	deadline := openAIProbeQuoteExpiry(p.Grant.ValidUntil, target.Price.ValidUntil, reviewed.ValidUntil)
	if input == nil {
		token, expires, ok := p.MiniQuoteSigner.issue(offer.ID, time.Now(), deadline)
		if !ok || !live(ctx) {
			return out, d.ErrConflict
		}
		offer.QuoteToken, offer.QuoteExpires = token, &expires
		out.Offer, out.Status, out.MiniProtocol = &offer, "ready", target.miniVersion()
		return out, nil
	}
	if input.OfferID != offer.ID {
		return out, d.ErrConflict
	}
	expires, ok := p.MiniQuoteSigner.validate(offer.ID, input.QuoteToken, time.Now())
	if !ok {
		return out, d.ErrConflict
	}
	if expires.Before(deadline) {
		deadline = expires
	}
	requestDeadline, ok := ctx.Deadline()
	if !ok {
		return out, d.ErrConflict
	}
	if requestDeadline.Before(deadline) {
		deadline = requestDeadline
	}
	sendCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	same := func(active context.Context) bool {
		if !time.Now().Before(deadline) || !live(active) {
			return false
		}
		c, ok := p.target(t.openAITextTarget, time.Now())
		current, priced := p.priceHead(active, t.openAITextTarget, c.Price)
		if !ok || !priced || c != target {
			return false
		}
		approvedWire, rate, proven := p.reviewedTarget(c)
		return proven && approvedWire.Digest() == wire.Digest() && rate == reviewed && current == head && p.offer(t.openAITextTarget, c, op, current).ID == offer.ID && active.Err() == nil
	}
	fact := aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference: p.reference(t.openAITextTarget), ClaimRevision: p.Grant.Version, Account: aicapability.OpenAITextProbeAccount, ConnectionID: conn, EndpointSHA: t.meta.EndpointDigest, PriceID: target.Price.Reference,
			OpenAI: &aicapability.OpenAITextProbeEvidence{
				Purpose: miniPurpose, PriceHead: head, GrantVersion: p.Grant.Version, GrantFingerprint: p.Grant.Policy().GrantFingerprint,
				CredentialRevision: t.meta.Revision, ModelRevision: t.model.Version, BoundsProofVersion: target.BoundsProofVersion, WireSHA: wire.Digest(), Price: target.Price, WorstCaseUSDMicros: offer.WorstCaseUSDMicros,
				Mini: &aicapability.OpenAIFixedMiniReceipt{RequestKey: key, Project: op.Project, RegistrationRevision: t.registration.Revision, OfferID: offer.ID, Expires: deadline},
			},
		},
		InvocationID: aicapability.OpenAIFixedMiniInvocationID(conn), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member, BillingMode: aicapability.ModelPlatformVerification,
		Capability: aicapability.CapabilityPlatformModelVerification, Operation: aicapability.OperationPlatformModelVerification, Outcome: aicapability.InvocationDispatched,
		ProviderID: "openai", ModelID: miniModel, CredentialReference: t.meta.Reference, PolicyVersion: p.Grant.Version, PromptVersion: target.miniVersion(), ConfigurationVersion: t.model.Version,
		Currency: "USD", Attempt: 1, InputHash: wire.Digest(), StartedAt: time.Now().UTC(), MaximumPromptTokens: int64(target.MaximumInputTokens), MaximumCompletionTokens: int64(target.MaximumOutputTokens),
	}
	if !same(sendCtx) {
		return out, d.ErrConflict
	}
	policy := p.Grant.Policy()
	if p.activation != nil {
		policy.FixedMiniPriceFenceV2 = &p.activation.PriceFence
		fact.PlatformVerification.OpenAI.Mini.PriceFenceVersion = aicapability.OpenAIFixedMiniPriceFenceV2
	}
	claimed, err := p.Ledger.ClaimOpenAITextProbe(sendCtx, fact, policy, same)
	if errors.Is(err, store.ErrOpenAIFixedMiniRequestKey) {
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
	if !claimed || err != nil {
		if v, ok, e := read(); ok || e != nil {
			return v, e
		}
		out.Status = "unknown"
		return out, nil
	}
	// After the authoritative commit only the holder may use the fixed wire.
	// An ACK loss, cancellation or sender exit never reacquires this slot.
	observation := governed.OpenAITextProbeObservation{}
	if same(sendCtx) {
		secret, e := p.Secrets.Resolve(sendCtx, credential.PlatformOwner, conn, t.meta.Reference)
		if e == nil && secret.Metadata == t.meta && secret.APIKey != "" {
			if p.activation == nil || p.countForSend(sendCtx, wire, secret.APIKey, fact, policy, same) {
				observation = governed.SendApprovedOpenAIMiniDiagnostic(sendCtx, wire, fact.InvocationID, secret.APIKey, deadline, same, p.Transport)
			}
		}
	}
	recordOpenAITextProbeObservation(ctx, p.Ledger, fact, target.PlatformOpenAITextProbeTarget, observation)
	if v, ok, e := read(); ok || e != nil {
		return v, e
	}
	out.Status = "unknown"
	return out, nil
}
