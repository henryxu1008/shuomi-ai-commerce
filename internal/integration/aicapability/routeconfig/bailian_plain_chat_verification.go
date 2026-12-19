package routeconfiguration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type bailianPlainVerificationLedger interface {
	aicapability.SharedPlatformDispatchClaimer
	RecordInvocation(context.Context, aicapability.InvocationRecord) error
	FindPlatformVerificationInvocation(context.Context, string, string, string, string) (aicapability.InvocationRecord, bool, error)
}

// An independently approved protocol and spend bound for one registered
// account/model. Failing to prove the same payer as the other Bailian
// consumers must leave this isolated composition disabled.
type BailianPlainChatApproval struct {
	ConnectionID, Model, Endpoint, PriceID, PriceVersion, WireSHA, ContractEvidence string
	CredentialRevision                                                              int64
	NotBefore, NotAfter                                                             time.Time
	MaximumInput, MaximumRequestedOutput                                            int
	Policy                                                                          aicapability.SharedPlatformSendPolicy
}
type PlatformBailianPlainChatVerification struct {
	Approvals []BailianPlainChatApproval
	Ledger    bailianPlainVerificationLedger
	Secrets   credential.SecretReader
	Transport http.RoundTripper
	// ResolvePayer is the same owner policy used by existing Bailian sends. No
	// independent account alias or invented currency conversion is allowed.
	ResolvePayer func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error)
}
type bailianPlainChatTarget struct {
	approval BailianPlainChatApproval
	meta     credential.Metadata
	model    d.PlatformTextModel
	wire     governed.OpenAITextProbeWire
}

func (s *PlatformChannels) bailianPlainTarget(ctx context.Context, connection, model string) (bailianPlainChatTarget, error) {
	p := s.BailianPlainChatVerification
	if p == nil || p.Secrets == nil || p.Ledger == nil || p.Transport == nil || p.ResolvePayer == nil ||
		len(p.Approvals) == 0 || len(p.Approvals) > 32 || !aicapability.ValidRegisteredPlainChatModel(model) {
		return bailianPlainChatTarget{}, d.ErrNotFound
	}
	match := -1
	for i, g := range p.Approvals {
		if g.ConnectionID == connection && g.Model == model {
			if match >= 0 {
				return bailianPlainChatTarget{}, d.ErrInvalid
			}
			match = i
		}
	}
	if match < 0 {
		return bailianPlainChatTarget{}, d.ErrNotFound
	}
	g := p.Approvals[match]
	meta, err := s.bailianPlatformMetadata(ctx, connection)
	if err != nil {
		return bailianPlainChatTarget{}, err
	}
	release, _, err := s.read(ctx, connection)
	if err != nil {
		return bailianPlainChatTarget{}, err
	}
	i := slices.IndexFunc(release.TextModels, func(m d.PlatformTextModel) bool { return m.Model == model })
	if i < 0 {
		return bailianPlainChatTarget{}, d.ErrNotFound
	}
	w, ok := governed.NewBailianPlainChatVerificationWire(meta.BaseURL, model, g.MaximumRequestedOutput)
	if !ok || w.Digest() != g.WireSHA || g.Endpoint != meta.BaseURL || g.ContractEvidence == "" ||
		!d.ValidFact(g.ContractEvidence, 128) || g.MaximumInput <= 0 || g.MaximumInput > 128 || !g.Policy.Valid() ||
		g.Policy.MaxInFlight != 1 || g.NotBefore.IsZero() || !g.NotAfter.After(g.NotBefore) {
		return bailianPlainChatTarget{}, d.ErrUnavailable
	}
	return bailianPlainChatTarget{approval: g, meta: meta, model: release.TextModels[i], wire: w}, nil
}
func (t bailianPlainChatTarget) reference() string {
	return aicapability.BailianPlainChatProofReference(t.meta.ConnectionID, t.meta.Reference, t.meta.EndpointDigest, t.model.Model, t.model.Version)
}
func (t bailianPlainChatTarget) invocation() string {
	return aicapability.PlatformVerificationInvocationID(t.reference(), t.model.Version, aicapability.BailianPlainChatVerificationVersion, 1)
}
func (s *PlatformChannels) bailianPlainQuote(ctx context.Context, t bailianPlainChatTarget) (d.Revision, d.PublishedModelPrice, aicapability.OfficialModelTariff, int64, int64, bool) {
	var r d.Revision
	var line d.PublishedModelPrice
	var tariff aicapability.OfficialModelTariff
	g := t.approval
	now := time.Now()
	if !t.meta.Enabled || !t.meta.KeyPresent || t.meta.Revision != g.CredentialRevision || now.Before(g.NotBefore) || !now.Before(g.NotAfter) || s.Catalog.Prices == nil {
		return r, line, tariff, 0, 0, false
	}
	policy, err := s.BailianPlainChatVerification.ResolvePayer(ctx, t.meta.ConnectionID, t.meta.Reference)
	if err != nil || policy != g.Policy {
		return r, line, tariff, 0, 0, false
	}
	r, err = s.Catalog.Prices.Current(ctx)
	if err != nil || r.Payload.PlatformPrices == nil {
		return r, line, tariff, 0, 0, false
	}
	snap := r.Payload.PlatformPrices
	for _, price := range snap.Prices {
		if price.ID == g.PriceID && price.Version == g.PriceVersion && price.Channel == aicapability.BailianPlainChatVerificationPriceChannel &&
			price.PlatformConnectionID == t.meta.ConnectionID && price.Model == t.model.Model && price.Currency == "CNY" && price.Region == credential.BailianResponsesRegion &&
			price.Provider == "qwen" && price.ServiceType == "ordinary-chat-verification" && !now.Before(price.EffectiveFrom) && now.Before(price.EffectiveUntil) {
			tariff, err = snap.Resolve(price.ID, price.Model, price.Channel, now)
			if err != nil || tariff.Currency != "CNY" || tariff.FXVersion != "cny-identity-v1" {
				return r, line, tariff, 0, 0, false
			}
			output := g.MaximumRequestedOutput + aicapability.BailianPlainChatVerificationOutputTolerance
			worst, err := tariff.SettlementMicropoints(aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: int64(g.MaximumInput), OutputText: int64(output)})
			cny := bailianReferenceMicros(tariff.Rates, g.MaximumInput, output)
			return r, price, tariff, worst, cny, err == nil && cny > 0 && cny <= 50_000 && worst > 0 && worst <= policy.ActualLimitMicropoints
		}
	}
	return r, line, tariff, 0, 0, false
}
func (t bailianPlainChatTarget) offer(op PlatformOpenAITextProbeOperator, head string, cny int64) PlatformOpenAITextProbeOffer {
	digest, _ := json.Marshal([]any{t.approval, t.reference(), head, op.Project, op.Member, cny})
	return PlatformOpenAITextProbeOffer{
		ID:           aicapability.ScopedCommandID("oaip-offer-", "bailian-plain-chat-confirm-v1", op.Organization, op.Actor, string(digest)),
		ModelVersion: t.model.Version, CredentialRevision: t.meta.Revision, WorstCaseCNYMicros: cny,
	}
}

func (s *PlatformChannels) BailianPlainChatVerificationCommand(ctx context.Context, op PlatformOpenAITextProbeOperator, connection, model string,
	in *PlatformOpenAITextProbeInput, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	v := PlatformOpenAITextProbeView{Purpose: aicapability.OpenAIPlainChatVerificationPurpose, Provider: "bailian", Model: model, Status: "unavailable"}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return v, ErrModelQueryForbidden
	}
	t, err := s.bailianPlainTarget(ctx, connection, model)
	if err != nil {
		return v, err
	}
	v.ConnectionID, v.ModelVersion, v.CredentialRevision = connection, t.model.Version, t.meta.Revision
	if in != nil && (in.Model != model || in.ModelVersion != v.ModelVersion || in.CredentialRevision != v.CredentialRevision) {
		return v, d.ErrConflict
	}
	p := s.BailianPlainChatVerification
	sameIdentity := func(gate context.Context) bool {
		if !s.openAIProbeActor(op, authorize, gate) {
			return false
		}
		fresh, e := s.bailianPlainTarget(gate, connection, model)
		return e == nil && fresh.meta == t.meta && fresh.model.Version == t.model.Version && fresh.approval == t.approval
	}
	read := func() (PlatformOpenAITextProbeView, bool, error) {
		out := v
		fact, found, e := p.Ledger.FindPlatformVerificationInvocation(ctx, op.Organization, op.Member, t.invocation(), t.wire.Digest())
		if e != nil || !found {
			return out, found, e
		}
		if !sameIdentity(ctx) || fact.PlatformVerification == nil || fact.PlatformVerification.BailianPlain == nil || fact.PlatformVerification.Reference != t.reference() {
			return out, false, d.ErrConflict
		}
		checked := fact.FinishedAt
		if checked.IsZero() {
			checked = fact.StartedAt
		}
		out.CheckedAt = &checked
		if fact.UsageKnown {
			out.Usage = &PlatformOpenAITextProbeUsage{Input: fact.PromptTokens, Output: fact.CompletionTokens, Total: fact.TotalTokens}
		}
		switch fact.Outcome {
		case aicapability.InvocationSucceeded:
			row, _, _, _, _, ready := s.bailianPlainQuote(ctx, t)
			if !ready || row.ID != fact.PlatformVerification.BailianPlain.PriceHead {
				out.Reason = "verification-configuration-changed"
			} else if time.Since(fact.FinishedAt) > 7*24*time.Hour {
				out.Reason = "previous-evidence-expired"
			} else {
				out.Status, out.Response = "verified", "OK"
			}
		case aicapability.InvocationFailed, aicapability.InvocationUsageObservedFailed:
			out.Status, out.Reason = "failed", fact.ErrorCode
		default:
			out.Status, out.Reason = "unknown", fact.ErrorCode
			if out.Reason == "" && time.Since(fact.StartedAt) < 15*time.Second {
				out.Status = "checking"
			}
		}
		return out, true, nil
	}
	if result, found, e := read(); e != nil || found {
		return result, e
	}
	row, line, tariff, worst, cny, ready := s.bailianPlainQuote(ctx, t)
	if !sameIdentity(ctx) {
		return v, d.ErrConflict
	}
	if !ready {
		v.Reason = "no-priced-approval"
		if in != nil {
			return v, d.ErrConflict
		}
		return v, nil
	}
	offer := t.offer(op, row.ID, cny)
	if in == nil {
		v.Status, v.Offer = "ready", &offer
		return v, nil
	}
	if in.OfferID != offer.ID {
		return v, d.ErrConflict
	}
	current := func(gate context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		if !sameIdentity(gate) {
			return aicapability.SharedPlatformSendPolicy{}, aicapability.ErrSharedPlatformSendStopped
		}
		live, _, price, _, cap, ok := s.bailianPlainQuote(gate, t)
		if !ok || live.ID != row.ID || price != tariff || t.offer(op, live.ID, cap).ID != offer.ID {
			return aicapability.SharedPlatformSendPolicy{}, aicapability.ErrSharedPlatformSendStopped
		}
		return t.approval.Policy, nil
	}
	g := t.approval
	fact := aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference: t.reference(), ClaimRevision: g.ContractEvidence, Account: g.Policy.Account, ConnectionID: connection, EndpointSHA: t.meta.EndpointDigest, PriceID: line.ID,
			BailianPlain: &aicapability.BailianPlainChatVerificationEvidence{CredentialRevision: t.meta.Revision, PriceHead: row.ID, PriceFrom: line.EffectiveFrom.UTC(),
				PriceUntil: line.EffectiveUntil.UTC(), AuthorizationUntil: g.NotAfter.UTC(), MaximumRequestedOutput: int64(g.MaximumRequestedOutput), WorstCaseMicropoints: worst},
		},
		InvocationID: t.invocation(), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member, InputHash: t.wire.Digest(), StartedAt: time.Now().UTC(),
		Operation: aicapability.OperationPlatformModelVerification, Capability: aicapability.CapabilityPlatformModelVerification,
		BillingMode: aicapability.ModelPlatformVerification, ProviderID: credential.BailianResponsesProvider, ModelID: model, CredentialReference: t.meta.Reference,
		PromptVersion: aicapability.BailianPlainChatVerificationVersion, ConfigurationVersion: t.model.Version, PolicyVersion: tariff.PriceVersion, OfficialTariff: tariff, Currency: "CNY",
		Outcome: aicapability.InvocationDispatched, Attempt: 1, MaximumPromptTokens: int64(g.MaximumInput),
		MaximumCompletionTokens: int64(g.MaximumRequestedOutput + aicapability.BailianPlainChatVerificationOutputTolerance),
	}
	acquired, err := p.Ledger.ClaimSharedPlatformDispatch(ctx, fact, g.Policy, current)
	if !acquired {
		if prior, found, e := read(); found || e != nil {
			return prior, e
		}
		if errors.Is(err, aicapability.ErrPlatformVerificationPayerBusy) || errors.Is(err, aicapability.ErrSharedPlatformSendPending) {
			v.Reason = "prior-test-awaits-verification"
		} else if errors.Is(err, aicapability.ErrSharedPlatformSendStopped) {
			v.Reason = "test-budget-exhausted"
		} else {
			v.Status = "unknown"
		}
		return v, nil
	}
	pass := func(gate context.Context) bool { _, err := current(gate); return err == nil }
	var observed governed.OpenAITextProbeObservation
	if pass(ctx) {
		secret, e := p.Secrets.Resolve(ctx, credential.PlatformOwner, connection, t.meta.Reference)
		if e == nil && secret.Metadata == t.meta && secret.APIKey != "" {
			observed = governed.SendOpenAITextProbe(ctx, t.wire, fact.InvocationID, secret.APIKey, pass, p.Transport)
		}
	}
	fact.PlatformVerification.Sent = observed.Sent
	if !observed.Sent {
		fact.Outcome, fact.ErrorCode, fact.FinishedAt = aicapability.InvocationFailed, "rejected_before_dispatch", time.Now().UTC()
	} else if !observed.Usage.Known {
		fact.ErrorCode, fact.ProviderRequestID = observed.Status, observed.RequestHash
	} else {
		fact.Outcome, fact.ErrorCode = aicapability.InvocationUsageObservedFailed, "probe_reply_unverified"
		fact.FinishedAt, fact.UsageKnown, fact.BillableUsage, fact.ProviderRequestID = time.Now().UTC(), true, observed.Usage.BillableUsage, observed.RequestHash
		fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = observed.Usage.PromptTokens, observed.Usage.CompletionTokens, observed.Usage.TotalTokens
		if int64(fact.PromptTokens) > fact.MaximumPromptTokens || int64(fact.CompletionTokens) > fact.MaximumCompletionTokens {
			fact.ErrorCode = "probe_usage_bound_exceeded"
		} else if observed.Passed {
			fact.Outcome, fact.ErrorCode, fact.PlatformVerification.Passed = aicapability.InvocationSucceeded, "", true
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	_ = p.Ledger.RecordInvocation(finish, fact)
	cancel()
	if out, found, e := read(); found || e != nil {
		return out, e
	}
	v.Status = "unknown"
	return v, nil
}
