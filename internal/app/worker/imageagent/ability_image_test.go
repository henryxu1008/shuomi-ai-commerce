package imageagentworker

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	ac "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

type abilityImagesFixture struct {
	d.SharedCategoryReader
	cred.SecretReader
	row             d.AbilityImageOption
	revoked         bool
	revokeAfterOpen bool
	secrets         int
}

func (f *abilityImagesFixture) ManualProductImagePreference(context.Context, string) (d.ModelBindingReference, error) {
	return d.ModelBindingReference{ID: f.row.BindingID, Version: f.row.RevisionID}, nil
}
func (f *abilityImagesFixture) ReadImageDispatch(ctx context.Context, org, binding string) (d.AbilityImageOption, error) {
	if f.revoked || org != "org-1" || binding != f.row.BindingID {
		return d.AbilityImageOption{}, d.ErrUnavailable
	}
	return f.row, nil
}
func (f *abilityImagesFixture) ReadAbilityImages(ctx context.Context, org string) ([]d.AbilityImageOption, error) {
	if f.revoked || org != "org-1" {
		return nil, nil
	}
	return []d.AbilityImageOption{f.row}, nil
}
func (f *abilityImagesFixture) ResolveAbilityImage(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	f.secrets++
	f.revoked = f.revokeAfterOpen
	if m != f.row.Credential {
		return cred.Secret{}, cred.ErrChanged
	}
	return cred.Secret{Metadata: m, APIKey: "synthetic-only"}, nil
}

func TestAbilityImageFactoryRechecksBeforeHTTP(t *testing.T) {
	for _, owner := range []string{cred.PlatformOwner, "org-1"} {
		for _, kind := range []string{"generation", "editing"} {
			ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
			conn := ac.ScopedCommandID("uc-", "fixture", owner, "actor", "one")
			m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Provider: "bailian", Region: "cn-beijing", Account: "default", Revision: 1, Enabled: true, KeyPresent: true, Channel: cred.EnterpriseBailianCatalog, BaseURL: cred.EnterpriseBailianCatalogBase("llm-fixture")}
			base := cred.EnterpriseBailianInferenceBase(m.BaseURL)
			if owner == cred.PlatformOwner {
				m.Channel, m.BaseURL = providerpreset.PlatformBailianTextSetup, base
			}
			m = m.WithIdentity()
			p := d.ImageProfile{Provider: m.Provider, ConnectionID: conn, Model: "tomorrow", Protocol: d.AbilityImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: ac.ScopedCommandID("media-", "fixture", owner, kind, conn), DeadlineSeconds: 12}
			if owner == cred.PlatformOwner {
				p.PriceVersion, p.Points = p.ConfigurationVersion, 20000000
				p.Billing = ac.OfficialModelBilling{BoundEvidenceVersion: "one", UsageBound: ac.BillableModelUsage{MappingVersion: ac.QwenImageCountV1, Complete: true, OutputImageItems: 1}, OfficialTariff: ac.OfficialModelTariff{UnitVersion: ac.AIPointMicrounitV1, PriceVersion: p.ConfigurationVersion, FXVersion: "cny-native-v1", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: p.Model, Channel: m.Channel, UsageVersion: ac.QwenImageCountV1, Rates: ac.OfficialModelRates{OutputImagePerItem: 200000}}}
			}
			fixture := &abilityImagesFixture{row: d.AbilityImageOption{Ability: kind, CredentialOwner: owner, Credential: m, BaseURL: base, Profile: p, BindingID: d.AbilityImageBinding(kind, owner, conn, p.Model), RevisionID: p.ConfigurationVersion}}
			calls := 0
			extraCharge := false
			invalidResult := false
			factory := generationProviderFactory{current: fixture, credentials: fixture, price: config.ImageAgentGenerationConfig{OwnedOpenAIOrganization: "org-1", UnitVersion: "provider-image-count-v1", Enabled: true, AbilityMaximumMicropoints: 20000000}, profile: synchronousEditProfile{}, providerHTTPClient: &http.Client{Transport: qwenFactoryTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "https://llm-fixture.cn-beijing.maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation", r.URL.String())
				body, _ := io.ReadAll(r.Body)
				require.Equal(t, kind == "editing", bytes.Contains(body, []byte("data:image/png;base64,")))
				payload := `{"request_id":"fake-id","output":{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":[{"image":"https://dashscope-result-test.oss-cn-beijing.aliyuncs.com/test.png"}]}}]},"usage":{"image_count":1,"width":1024,"height":1024}}`
				if extraCharge {
					payload = strings.Replace(payload, `"image_count":1`, `"image_count":1,"input_tokens":512`, 1)
				}
				if invalidResult {
					payload = strings.Replace(payload, "dashscope-result-test.oss-cn-beijing.aliyuncs.com", "unexpected.example", 1)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})}}
			selection := &imageagent.ImageRouteSelection{BindingID: fixture.row.BindingID, RevisionID: fixture.row.RevisionID}
			factory.credentials = organizationCredentialAdmission{resolver: fixture}
			_, _, err := factory.resolveForSend(aiidentity.WithIdentity(ctx, aiidentity.Identity{TenantID: "org-2", UserID: "actor"}), selection)
			require.Error(t, err)
			_, meta, err := factory.resolve(ctx, selection)
			require.NoError(t, err)
			require.Equal(t, owner != cred.PlatformOwner, meta.ImageQuote().UsesProviderUsage())
			sent := 0
			identity := imageagent.ExecutionIdentity{TenantID: "org-1", UserID: "actor", MemberID: "member", ScopeProtocol: imageagent.OrganizationScopeProtocol}
			reader := imageGenerationQuoteReader{factory: factory}
			options, err := reader.ReadImageGenerationOptions(ctx, identity)
			require.NoError(t, err)
			require.Len(t, options, 1)
			require.Equal(t, kind, options[0].Ability)
			require.Equal(t, kind == "editing", options[0].RecommendedForPlan)
			q, err := reader.ReadImageGenerationQuote(ctx, identity, options[0].Route)
			require.NoError(t, err)
			require.Equal(t, meta.ImageQuote(), q)
			var pixels bytes.Buffer
			require.NoError(t, png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 1024, 1024))))
			var input imageagent.SlotExecutionInput
			if kind == "generation" {
				_, input = admittedWorkerArtwork(t)
				input.Artwork.Quote, input.Artwork.MaxPoints, input.Artwork.QuoteDigest = q, q.Points, imageagent.ArtworkQuoteDigest(q)
			} else {
				input = qwenProductEditInput(t, q, pixels.Bytes())
			}
			input.UserID, input.TenantID, input.OrganizationIdentity = identity.UserID, identity.TenantID, identity
			factory.generatedFetcher = func(context.Context, string) ([]byte, error) {
				require.Equal(t, 1, sent)
				return pixels.Bytes(), nil
			}
			provider, err := factory.prepare(ctx, input, func(_ context.Context, success imageagent.GenerationSuccess) error {
				sent++
				require.EqualValues(t, 1, success.BillableUsage.OutputImageItems)
				if invalidResult {
					require.Empty(t, success.ResultURL)
					require.Equal(t, "invalid_result", success.ResultUnavailable)
				}
				return nil
			})
			require.NoError(t, err)
			quote, err := provider.Executor.QuoteSlot(ctx, input, imageagent.BudgetPolicy{})
			require.NoError(t, err)
			require.NoError(t, imageagent.ValidateSlotUsageQuote(quote))
			require.Zero(t, fixture.secrets)
			send := func() error {
				_, err := provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				return err
			}
			fixture.revoked = true
			require.Error(t, factory.revalidate(ctx, input, meta))
			err = send()
			require.Error(t, err)
			_, known := provider.Rejection(err)
			require.True(t, known, "expected preflight denial for %s/%s: %v", owner, kind, err)
			require.Zero(t, calls)
			require.Zero(t, fixture.secrets)
			fixture.revoked, fixture.revokeAfterOpen = false, true
			require.Error(t, send())
			require.Zero(t, calls)
			require.Equal(t, 1, fixture.secrets)
			fixture.revoked, fixture.revokeAfterOpen = false, false
			require.NoError(t, factory.revalidate(ctx, input, meta))
			require.NoError(t, send())
			require.Equal(t, 1, calls)
			require.Equal(t, 1, sent)
			extraCharge = true
			require.Error(t, send())
			require.Equal(t, 2, calls)
			require.Equal(t, 1, sent)
			extraCharge, invalidResult = false, true
			require.Error(t, send())
			require.Equal(t, 3, calls)
			require.Equal(t, 2, sent, "invalid output must preserve exact billed usage")
			if owner == cred.PlatformOwner {
				factory.price.AbilityMaximumMicropoints--
				_, _, err = factory.resolve(ctx, selection)
				require.Error(t, err)
			}
		}
	}
}
