package routeconfiguration

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// This approval selects a single operator and a single saved credential. It
// cannot specify an endpoint, prompt, tariff, model, wire, or token limit.
type FixedMiniActivation struct {
	Operator              PlatformOpenAITextProbeOperator
	ConnectionID          string
	CredentialRevision    int64
	PriceID, PriceVersion string
	ValidFrom, ValidUntil time.Time
	PriceFence            aicapability.FixedMiniPriceFenceV2Seal
}

const miniReviewVersion = "mini-default-project-global-standard-count-v1"
const miniCreateSHA = "df4bf0c7270c903130bbd2769c7eed2b4d43acb9e90a7ebef21eef36b632efc1"
const miniPriceSource = "https://developers.openai.com/api/docs/models/gpt-5.4-mini"

func (a FixedMiniActivation) Valid() bool {
	op := a.Operator
	return d.ValidFact(op.Actor, 128) && d.ValidFact(op.Member, 128) && d.ValidFact(op.Project, 128) && d.ValidFact(op.Organization, 128) &&
		op.Organization != credential.PlatformOwner && credential.IsRegisteredConnection(a.ConnectionID) && a.CredentialRevision > 0 &&
		d.ValidFact(a.PriceID, 128) && d.ValidFact(a.PriceVersion, 128) && a.PriceFence.Valid() &&
		!a.ValidFrom.IsZero() && a.ValidFrom.Before(a.ValidUntil) && a.ValidUntil.Sub(a.ValidFrom) <= 24*time.Hour
}

// The reviewed bounds are conditional on the corresponding provider count
// being durably committed before generation. A quote alone cannot send.
func (a FixedMiniActivation) Open(ctx context.Context, ledger *store.GormInvocationRecorder, prices *d.PlatformPricesService, secrets credential.SecretReader, tr http.RoundTripper) (*FixedMiniDiagnostic, error) {
	invalid := errors.New("fixed Mini test needs its exact operator, original ledger and reviewed price lock")
	if !a.Valid() || prices == nil || ledger == nil || !ledger.SharedPlatformDispatchPrepared(ctx) || ledger.VerifyFixedMiniPriceFenceV2(ctx, a.PriceFence) != nil {
		return nil, invalid
	}
	rate := aicapability.OpenAITextProbePrice{Reference: a.PriceID, Version: a.PriceVersion, Model: miniModel, ServiceTier: "default", Source: miniPriceSource, ValidFrom: a.ValidFrom, ValidUntil: a.ValidUntil, InputUSDMicros: 750000, OutputUSDMicros: 4500000}
	target := FixedMiniTargetApproval{MiniProtocol: aicapability.OpenAIFixedMiniResponsesVersion, PlatformOpenAITextProbeTarget: PlatformOpenAITextProbeTarget{
		ConnectionID: a.ConnectionID, CredentialRevision: a.CredentialRevision, Model: miniModel, WireSHA: miniCreateSHA, BoundsProofVersion: miniReviewVersion, MaximumInputTokens: 128, MaximumOutputTokens: 32, Price: rate}}
	g := FixedMiniGrant{Version: miniReviewVersion, ValidFrom: a.ValidFrom, ValidUntil: a.ValidUntil, LimitUSDMicros: 240, Targets: []FixedMiniTargetApproval{target}}
	g.MiniReview = func(digest, proof string, in, out int64) (aicapability.OpenAITextProbePrice, bool) {
		return rate, digest == miniCreateSHA && proof == miniReviewVersion && in == 128 && out == 32
	}
	p := &FixedMiniDiagnostic{activation: &a, Ledger: ledger, Prices: prices, Grant: g}
	if !g.validForReceiptRead() {
		return nil, invalid
	}
	if !g.ValidUntil.After(time.Now()) {
		return p, nil
	}
	wire, ok := governed.NewFixedMiniTextProbeWire(target.MiniProtocol)
	if !ok || wire.Digest() != miniCreateSHA || secrets == nil || tr == nil {
		return nil, invalid
	}
	signer, err := NewFixedMiniQuoteSigner(45 * time.Second)
	if err != nil {
		return nil, err
	}
	p.Secrets, p.Transport, p.MiniQuoteSigner = secrets, tr, signer
	return p, nil
}

func (p *FixedMiniDiagnostic) countForSend(ctx context.Context, wire governed.OpenAITextProbeWire, key string, fact aicapability.InvocationRecord, policy aicapability.OpenAITextProbeBudgetPolicy, same func(context.Context) bool) bool {
	ledger, ok := p.Ledger.(*store.GormInvocationRecorder)
	if !ok || p.activation == nil || policy.FixedMiniPriceFenceV2 == nil {
		return false
	}
	n, reason := governed.CountFixedMiniInput(ctx, wire, key, same, p.Transport)
	write := ctx
	if reason != "" {
		var cancel context.CancelFunc
		write, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
	}
	if ledger.CommitFixedMiniCount(write, fact, policy, n, reason, same) != nil {
		return false
	}
	receipt := fact.PlatformVerification.OpenAI.Mini
	receipt.InputCount, receipt.CountFailure = n, reason
	return reason == "" && n > 0 && n <= 128 && same(ctx)
}
