package imageagentworker

import (
	"context"
	"encoding/base64"
	"net/http"
	"time"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/presetimage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
)

type presetImagePreflightError struct{}

func (presetImagePreflightError) Error() string          { return "preset image dispatch refused before send" }
func (presetImagePreflightError) NoExternalEffect() bool { return true }

var errPresetImagePreflight = presetImagePreflightError{}

// Credentials and tariff must refer to the same approved channel. Enterprise
// GRSai registers its global origin; the shared adapter owns the /v1 path.
func validPresetImageAccount(row d.AbilityImageOption) bool {
	m, p := row.Credential, row.Profile
	if m.BaseURL != row.BaseURL || p.Billing.OfficialTariff.Channel != m.Channel {
		return false
	}
	if m.OwnedGRSaiImageAccount() {
		return true
	}
	profile, ok := providerpreset.PlatformTextProfile(m.Channel)
	return ok && profile.BaseURL() == row.BaseURL && profile.Region == m.Region && profile.BillingService == m.Provider &&
		(m.OrganizationID == cred.PlatformOwner || m.OwnedTextAccount())
}

type presetAbilityClient struct {
	owner abilityImageClient
	cfg   *openai.ClientConfig
	gate  func(context.Context) bool
	tr    http.RoundTripper
}

func (c presetAbilityClient) GenerateImageWithRoute(ctx context.Context, r *imagecontract.ImageGenerateRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if r == nil || r.N != 1 || r.Size != "1024x1024" || r.Quality != "low" || r.ResponseFormat != "" {
		return nil, c.owner.refusal()
	}
	return c.run(ctx, route, r.Model, "generation", r.Prompt, "")
}
func (c presetAbilityClient) EditImageWithRoute(ctx context.Context, r *imagecontract.ImageEditRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if r == nil || r.N != 1 || r.Size != "1024x1024" || r.Quality != "low" || r.ResponseFormat != "" ||
		r.MaxRetries == nil || *r.MaxRetries != 0 || r.ImageURL != "" || len(r.ImageURLs) != 0 || len(r.ReferenceImages) != 0 || len(r.Mask) != 0 ||
		len(r.Image) == 0 || len(r.Image) > 10<<20 || r.ImageContentType != "image/png" && r.ImageContentType != "image/jpeg" {
		return nil, c.owner.refusal()
	}
	reference := "data:" + r.ImageContentType + ";base64," + base64.StdEncoding.EncodeToString(r.Image)
	return c.run(ctx, route, r.Model, "editing", r.Prompt, reference)
}
func (c presetAbilityClient) run(ctx context.Context, route imagecontract.ImageRouteSelection, model, kind, prompt, reference string) (*imagecontract.ImageResponse, error) {
	m := c.owner.meta
	p := m.Billing.ImageTerms(m.Provider, d.ImageBindingAbility(m.RouteReference))
	if route.CredentialReference != m.CredentialReference || route.ConfigurationVersion != m.ConfigurationVersion ||
		model != m.Model || !p.Matches(m.Provider, model, kind) {
		return nil, c.owner.refusal()
	}
	wire, ok := presetimage.Build(p, prompt, reference)
	if !ok {
		return nil, c.owner.refusal()
	}
	send, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	r := presetimage.Send(send, wire, c.cfg.APIKey, c.gate, c.tr)
	if !r.Sent {
		return nil, c.owner.refusal()
	}
	if _, ok := p.ObservedCost(r.Usage); !ok || r.Digest == "" {
		return nil, imageagent.ErrProviderContractViolation
	}

	// A received charge survives cancellation or unusable output. Only the
	// validated bytes enter the original immutable artifact bundle.
	in, out := r.Usage.TokenTotals()
	proof := imageagent.GenerationSuccess{BillableUsage: r.Usage, UsageKnown: true, InputTokens: in, OutputTokens: out, TotalTokens: in + out, ResultDigest: r.Digest, ResponseID: "sha256:" + r.Digest}
	if cred.ValidID(r.ID) {
		proof.ResponseID, proof.RequestID = r.ID, r.ID
	}
	if !r.Valid {
		proof.ResultUnavailable = "invalid_result"
	}
	final, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if err := c.owner.factory.observeSingleImage(final, c.owner.input, proof, r.Image, c.owner.observe); err != nil {
		return nil, imageagent.ErrProviderContractViolation
	}
	return &imagecontract.ImageResponse{RequestID: proof.RequestID, UpstreamJobID: proof.ResultDigest, UsageKnown: true,
		Usage: imagecontract.Usage{PromptTokens: int(in), CompletionTokens: int(out), TotalTokens: int(in + out)},
		Data:  []imagecontract.ImageData{{B64JSON: base64.StdEncoding.EncodeToString(r.Image)}}}, nil
}
