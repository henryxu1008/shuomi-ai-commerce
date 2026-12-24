package imageagentworker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ac "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/objectstore"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
	"github.com/stretchr/testify/require"
)

type presetImagesFixture struct {
	*abilityImagesFixture
	tr http.RoundTripper
}

func (f *presetImagesFixture) PresetImageTransport(owned bool, provider string) http.RoundTripper {
	if owned != (f.row.CredentialOwner != cred.PlatformOwner) || provider != f.row.Credential.Provider {
		return nil
	}
	return f.tr
}

func TestPresetAbilityBundleAndFinalGate(t *testing.T) {
	for _, owner := range []string{cred.PlatformOwner, "org-1"} {
		for _, kind := range []string{"generation", "editing"} {
			t.Run(owner+"-"+kind, func(t *testing.T) {
				editing := kind == "editing"
				ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
				conn := ac.ScopedCommandID("uc-", "fixture", owner, "actor", "one")
				m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Provider: "volcengine", Region: "cn-beijing", Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true, Channel: "ark-beijing-chat-v1", BaseURL: "https://ark.cn-beijing.volces.com/api/v3"}.WithIdentity()
				p := d.ImageProfile{Provider: m.Provider, ConnectionID: conn, Model: "ark-test", Protocol: d.PresetImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: ac.ScopedCommandID("media-", "fixture", owner, kind, conn), DeadlineSeconds: 12}
				p.Billing = ac.OfficialModelBilling{ImageVariant: "ark-single-v1", BoundEvidenceVersion: ac.ScopedCommandID("ability-", "fixture", owner, kind, conn), UsageBound: ac.BillableModelUsage{Complete: true, MappingVersion: ac.PresetImageItemsV1, OutputImageItems: 1}, OfficialTariff: ac.OfficialModelTariff{UnitVersion: ac.AIPointMicrounitV1, PriceVersion: p.ConfigurationVersion, Currency: "CNY", Model: p.Model, Channel: m.Channel, UsageVersion: ac.PresetImageItemsV1, Rates: ac.OfficialModelRates{OutputImagePerItem: 130000}}}
				if editing {
					p.Billing.ImageVariant = "ark-paid-input-v1"
					p.Billing.UsageBound.InputImage = 1
					p.Billing.OfficialTariff.Rates.InputImage = 50000
				}
				if owner == cred.PlatformOwner {
					p.Points, p.PriceVersion = ac.OpenAIImageMaxMicropoints, p.ConfigurationVersion
					p.Billing.OfficialTariff.FXVersion, p.Billing.OfficialTariff.CNYMicrosPerCurrencyUnit = "cny-native-v1", 1_000_000
				}
				fixture := &presetImagesFixture{abilityImagesFixture: &abilityImagesFixture{row: d.AbilityImageOption{Ability: kind, CredentialOwner: owner, Credential: m, BaseURL: m.BaseURL, Profile: p, BindingID: d.AbilityImageBinding(kind, owner, conn, p.Model), RevisionID: p.ConfigurationVersion}}}
				var pixels bytes.Buffer
				require.NoError(t, png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 1024, 1024))))
				encoded := base64.StdEncoding.EncodeToString(pixels.Bytes())
				store, err := objectstore.NewDurableArtifactStore(&flareMemoryObjects{objects: map[string]objectstore.ImmutableObjectPut{}}, objectstore.DurableArtifactStoreConfig{MaxArtifactBytes: 32 << 20, OperationTimeout: time.Second})
				require.NoError(t, err)
				calls, observed, status := 0, 0, 200
				fixture.tr = qwenFactoryTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Nil(t, r.GetBody)
					require.Equal(t, m.BaseURL+"/images/generations", r.URL.String())
					require.Equal(t, "Bearer synthetic-only", r.Header.Get("Authorization"))
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					require.Equal(t, p.Model, body["model"])
					if editing {
						require.Equal(t, "data:image/png;base64,"+encoded, body["image"])
					} else {
						require.NotContains(t, body, "image")
					}
					pay := fmt.Sprintf(`{"model":"ark-test","data":[{"size":"1024x1024","b64_json":%q}],"usage":{"generated_images":1,"input_images":%d}}`, encoded, p.Billing.UsageBound.InputImage)
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(pay))}, nil
				})
				f := generationProviderFactory{current: fixture, credentials: organizationCredentialAdmission{resolver: fixture}, price: config.ImageAgentGenerationConfig{Enabled: true, OwnedOpenAIOrganization: "org-1", UnitVersion: "provider-image-count-v1", AbilityMaximumMicropoints: ac.OpenAIImageMaxMicropoints}, profile: synchronousEditProfile{}, artifacts: store, facts: unusedArtworkFacts{}}
				selected := imageagent.ImageRouteSelection{BindingID: fixture.row.BindingID, RevisionID: p.ConfigurationVersion}
				_, meta, err := f.resolve(ctx, &selected)
				require.NoError(t, err)
				q := meta.ImageQuote()
				require.True(t, q.Valid())
				require.Equal(t, "low", q.Quality)
				bad := fixture.row
				bad.Credential.BaseURL = "https://example.invalid"
				bad.Credential = bad.Credential.WithIdentity()
				bad.BaseURL, bad.Profile.EndpointDigest, bad.Profile.CredentialReference = bad.Credential.BaseURL, bad.Credential.EndpointDigest, bad.Credential.Reference
				_, ok := f.abilityMetadata("org-1", bad)
				require.False(t, ok)
				input, id := bundleAbilityInput(t, &f, q, pixels.Bytes(), editing, owner)
				var proof imageagent.GenerationSuccess
				provider, err := f.prepare(ctx, input, func(_ context.Context, p imageagent.GenerationSuccess) error { observed++; proof = p; return nil })
				require.NoError(t, err)
				quote, err := provider.Executor.QuoteSlot(ctx, input, imageagent.BudgetPolicy{})
				require.NoError(t, err)
				require.Zero(t, fixture.secrets)
				require.Equal(t, ac.ReferenceImageCNYMicros(q.Points), quote.Maximum.CostMicros)
				fixture.revokeAfterOpen = true
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				rejection, rejected := provider.Rejection(err)
				require.True(t, rejected, "%v", err)
				require.Equal(t, "preset_image_preflight", rejection.Kind)
				require.Zero(t, calls)
				fixture.revoked, fixture.revokeAfterOpen = false, false
				status = 307
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				_, rejected = provider.Rejection(err)
				require.False(t, rejected)
				require.Equal(t, 1, calls)
				require.Zero(t, observed)
				status = 500
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				require.Equal(t, 1, observed)
				require.Equal(t, "invalid_result", proof.ResultUnavailable)
				require.Equal(t, p.Billing.UsageBound, proof.BillableUsage)
				status = 200
				output, err := provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.NoError(t, err)
				require.Equal(t, 3, calls)
				require.Equal(t, 2, observed)
				require.Equal(t, p.Billing.UsageBound, proof.BillableUsage)
				require.Zero(t, proof.TotalTokens)
				require.Equal(t, "artifact_bundle", proof.ResultLocatorKind)
				require.Equal(t, "sha256:"+proof.ResultDigest, proof.ResponseID)
				require.Equal(t, proof.ResultDigest, output.Assets[0].ProviderReceiptID)
				recovered, err := store.RecoverSlotArtifacts(ctx, id, imageagent.StagingManifest{})
				require.NoError(t, err)
				require.Equal(t, proof.ResultDigest, recovered.Manifest.Assets[0].ProviderReceiptID)
				require.Equal(t, !editing, recovered.Manifest.Assets[0].Artwork != nil)
			})
		}
	}
}

func TestPresetGRSaiCredentialBoundary(t *testing.T) {
	org := "org-1"
	conn := ac.ScopedCommandID("uc-", "fixture", org, "actor", "one")
	m := cred.Metadata{OrganizationID: org, ConnectionID: conn, Provider: "grsai", Region: "global", Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true, Channel: cred.GRSaiImageChannel, BaseURL: ac.GRSaiProductImageBaseURL}.WithIdentity()
	row := d.AbilityImageOption{Credential: m, BaseURL: m.BaseURL}
	row.Profile.Billing.OfficialTariff.Channel = m.Channel
	require.True(t, validPresetImageAccount(row))
	for _, change := range []func(*d.AbilityImageOption){
		func(r *d.AbilityImageOption) { r.Credential.OrganizationID = cred.PlatformOwner },
		func(r *d.AbilityImageOption) {
			r.Credential.Region = "cn"
			r.Credential.BaseURL = ac.GRSaiProductImageChinaBaseURL
		},
		func(r *d.AbilityImageOption) { r.Credential.BaseURL += "/v1" },
		func(r *d.AbilityImageOption) { r.Profile.Billing.OfficialTariff.Channel = cred.GRSaiResponsesChannel },
	} {
		bad := row
		change(&bad)
		bad.Credential = bad.Credential.WithIdentity()
		bad.BaseURL = bad.Credential.BaseURL
		require.False(t, validPresetImageAccount(bad))
	}
}

func TestPresetAbilityTokenChargeSurvivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	conn := ac.ScopedCommandID("uc-", "fixture", "org-1", "actor", "one")
	m := imageagent.GenerationProviderMetadata{Provider: "minimax", Model: "test-image", Protocol: d.PresetImageProtocol, ConfigurationVersion: "version", CredentialReference: "credential", RouteReference: d.AbilityImageBinding("generation", "org-1", conn, "test-image")}
	m.Billing = ac.OfficialModelBilling{ImageVariant: "minimax-h3-v1", OfficialTariff: ac.OfficialModelTariff{Model: m.Model, Rates: ac.OfficialModelRates{InputText: 15_000_000, InputImage: 10_000_000, OutputImage: 25_000_000}}, UsageBound: ac.BillableModelUsage{Complete: true, MappingVersion: ac.PresetImageTokensV1, InputText: 8192, OutputImage: 4096}}
	var proof imageagent.GenerationSuccess
	a := abilityImageClient{meta: m, observe: func(final context.Context, p imageagent.GenerationSuccess) error {
		require.NoError(t, final.Err())
		proof = p
		return nil
	}}
	calls := 0
	c := presetAbilityClient{owner: a, cfg: &openai.ClientConfig{APIKey: "synthetic-only", Timeout: time.Second}, gate: func(context.Context) bool { return true }, tr: qwenFactoryTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		cancel()
		body := `{"model":"test-image","data":[{"size":"1024x1024","b64_json":"bad!"}],"usage":{"generated_images":1,"input_tokens":10,"output_tokens":52,"total_tokens":62,"input_tokens_details":{"text_tokens":10,"image_tokens":0},"output_tokens_details":{"image_tokens":52}}}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	route := imagecontract.ImageRouteSelection{CredentialReference: m.CredentialReference, ConfigurationVersion: m.ConfigurationVersion}
	req := imagecontract.ImageGenerateRequest{Model: m.Model, Prompt: "probe", N: 2, Quality: "low", Size: "1024x1024"}
	_, err := c.GenerateImageWithRoute(ctx, &req, route)
	require.ErrorIs(t, err, errPresetImagePreflight)
	require.Zero(t, calls)
	req.N = 1
	_, err = c.GenerateImageWithRoute(ctx, &req, route)
	require.ErrorIs(t, err, imageagent.ErrProviderContractViolation)
	require.Equal(t, 1, calls)
	require.True(t, proof.UsageKnown)
	require.Equal(t, int64(10), proof.InputTokens)
	require.Equal(t, int64(52), proof.OutputTokens)
	require.Equal(t, int64(62), proof.TotalTokens)
	require.Equal(t, "invalid_result", proof.ResultUnavailable)
	require.Empty(t, proof.ResultLocatorKind)
}
