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
	"github.com/stretchr/testify/require"
)

func TestOpenAIImageAbilitySingleSendAndBundle(t *testing.T) {
	for _, owner := range []string{cred.PlatformOwner, "org-1"} {
		for _, kind := range []string{"generation", "editing"} {
			t.Run(owner+"-"+kind, func(t *testing.T) {
				editing := kind == "editing"
				ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
				conn := ac.ScopedCommandID("uc-", "fixture", owner, "actor", "one")
				m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Provider: "openai", Region: "global", Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true, Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL}.WithIdentity()
				p := d.ImageProfile{Provider: m.Provider, ConnectionID: conn, Model: "gpt-image-2", Protocol: d.OpenAIAbilityImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: ac.ScopedCommandID("media-", "fixture", owner, kind, conn), DeadlineSeconds: 12}
				wire := "gpt-image-2-2026-04-21"
				p.Billing = ac.OfficialModelBilling{BoundEvidenceVersion: ac.ScopedCommandID("ability-", "fixture", owner, kind, conn), UsageBound: ac.OpenAIImageEstimate(editing), OfficialTariff: ac.OfficialModelTariff{UnitVersion: ac.AIPointMicrounitV1, PriceVersion: p.ConfigurationVersion, Currency: "USD", Model: p.Model, WireModel: wire, Channel: m.Channel, UsageVersion: ac.OpenAIImageTokensV1, Rates: ac.OfficialModelRates{InputText: 5000000, InputImage: 8000000, OutputImage: 30000000}}}
				if owner == cred.PlatformOwner {
					p.Points, p.PriceVersion = ac.OpenAIImageMaxMicropoints, p.ConfigurationVersion
					p.Billing.OfficialTariff.FXVersion, p.Billing.OfficialTariff.CNYMicrosPerCurrencyUnit = "fx", 7000000
				}
				fixture := &abilityImagesFixture{row: d.AbilityImageOption{Ability: kind, CredentialOwner: owner, Credential: m, BaseURL: m.BaseURL, Profile: p, BindingID: d.AbilityImageBinding(kind, owner, conn, p.Model), RevisionID: p.ConfigurationVersion}}
				var pixels bytes.Buffer
				require.NoError(t, png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 1024, 1024))))
				encoded := base64.StdEncoding.EncodeToString(pixels.Bytes())
				store, err := objectstore.NewDurableArtifactStore(&flareMemoryObjects{objects: map[string]objectstore.ImmutableObjectPut{}}, objectstore.DurableArtifactStoreConfig{MaxArtifactBytes: 32 << 20, OperationTimeout: time.Second})
				require.NoError(t, err)
				calls, observed := 0, 0
				status := 200
				factory := generationProviderFactory{current: fixture, credentials: organizationCredentialAdmission{resolver: fixture}, price: config.ImageAgentGenerationConfig{Enabled: true, OwnedOpenAIOrganization: "org-1", UnitVersion: "provider-image-count-v1", AbilityMaximumMicropoints: ac.OpenAIImageMaxMicropoints}, profile: synchronousEditProfile{}, artifacts: store, facts: unusedArtworkFacts{}, generatedFetcher: func(context.Context, string) ([]byte, error) { t.Fatal("must not download a URL"); return nil, nil }, providerHTTPClient: &http.Client{Transport: qwenFactoryTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, http.MethodPost, r.Method)
					require.Nil(t, r.GetBody)
					require.Equal(t, "Bearer synthetic-only", r.Header.Get("Authorization"))
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					require.Equal(t, wire, body["model"])
					require.Equal(t, "low", body["quality"])
					require.Equal(t, "1024x1024", body["size"])
					require.EqualValues(t, 1, body["n"])
					path, inImg := "/images/generations", 0
					if editing {
						path, inImg = "/images/edits", 300
						require.Equal(t, false, body["store"])
						require.Equal(t, []any{map[string]any{"image_url": "data:image/png;base64," + encoded}}, body["images"])
					} else {
						require.NotContains(t, body, "images")
					}
					require.Equal(t, m.BaseURL+path, r.URL.String())
					payload := fmt.Sprintf(`{"model":%q,"quality":"low","size":"1024x1024","data":[{"b64_json":%q}],"usage":{"input_tokens":%d,"output_tokens":196,"total_tokens":%d,"input_tokens_details":{"text_tokens":100,"image_tokens":%d}}}`, wire, encoded, 100+inImg, 296+inImg, inImg)
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}, "X-Request-Id": []string{"req-test"}, "Location": []string{"https://example.com/forbidden"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
				})}}
				selected := imageagent.ImageRouteSelection{BindingID: fixture.row.BindingID, RevisionID: p.ConfigurationVersion}
				_, meta, err := factory.resolve(ctx, &selected)
				require.NoError(t, err)
				q := meta.ImageQuote()
				require.True(t, q.Valid())
				require.Equal(t, "low", q.Quality)
				require.Equal(t, owner != cred.PlatformOwner, q.UsesProviderUsage())
				bad := fixture.row
				bad.BaseURL = "https://example.com/v1"
				_, ok := factory.abilityMetadata("org-1", bad)
				require.False(t, ok)
				input, id := bundleAbilityInput(t, &factory, q, pixels.Bytes(), editing, owner)
				var proof imageagent.GenerationSuccess
				provider, err := factory.prepare(ctx, input, func(_ context.Context, p imageagent.GenerationSuccess) error { observed++; proof = p; return nil })
				require.NoError(t, err)
				quote, err := provider.Executor.QuoteSlot(ctx, input, imageagent.BudgetPolicy{})
				require.NoError(t, err)
				require.Equal(t, ac.ReferenceImageCNYMicros(q.Points), quote.Maximum.CostMicros)
				require.Zero(t, fixture.secrets)
				fixture.row.Profile.Billing.OfficialTariff.WireModel = "changed"
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				_, rejected := provider.Rejection(err)
				require.True(t, rejected)
				fixture.row.Profile = p
				fixture.revokeAfterOpen = true
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				require.Zero(t, calls)
				fixture.revoked, fixture.revokeAfterOpen = false, false
				status = 307
				_, err = provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.Error(t, err)
				_, rejected = provider.Rejection(err)
				require.False(t, rejected)
				require.Equal(t, 1, calls)
				require.Zero(t, observed)
				status = 200
				output, err := provider.Executor.GenerateQuotedSlot(ctx, input, quote)
				require.NoError(t, err)
				require.Equal(t, 2, calls)
				require.Equal(t, 1, observed)
				require.Equal(t, ac.OpenAIImageTokensV1, proof.BillableUsage.MappingVersion)
				require.Equal(t, editing, proof.BillableUsage.InputImage > 0)
				require.Equal(t, "req-test", proof.RequestID)
				require.Equal(t, "artifact_bundle", proof.ResultLocatorKind)
				require.Equal(t, proof.ResultDigest, output.Assets[0].ProviderReceiptID)
				recovered, err := store.RecoverSlotArtifacts(ctx, id, imageagent.StagingManifest{})
				require.NoError(t, err)
				require.NoError(t, store.EnsureStaged(ctx, recovered))
				require.Equal(t, proof.ResultDigest, recovered.Manifest.Assets[0].ProviderReceiptID)
				require.Equal(t, !editing, recovered.Manifest.Assets[0].Artwork != nil)
			})
		}
	}
}

func bundleAbilityInput(t *testing.T, factory *generationProviderFactory, q imageagent.ImageGenerationQuote, pixels []byte, editing bool, owner string) (imageagent.SlotExecutionInput, imageagent.SlotExternalEffectIdentity) {
	t.Helper()
	var input imageagent.SlotExecutionInput
	if editing {
		input = qwenProductEditInput(t, q, pixels)
		input.ImageSet.Source.OwnProduct = false
		require.False(t, q.ValidAbilityInput(input))
		input.ImageSet.Source.OwnProduct = true
	} else {
		_, input = admittedWorkerArtwork(t)
		input.Artwork.Quote, input.Artwork.MaxPoints, input.Artwork.QuoteDigest = q, q.Points, imageagent.ArtworkQuoteDigest(q)
	}
	input.TenantID, input.UserID = "org-1", "actor"
	input.OrganizationIdentity = imageagent.ExecutionIdentity{TenantID: input.TenantID, UserID: input.UserID, MemberID: "member", ScopeProtocol: imageagent.OrganizationScopeProtocol}
	id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID}, PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt}
	if !editing {
		digest, err := imageagent.ArtworkGenerationInputDigest(input)
		require.NoError(t, err)
		i := imageagent.GenerationIntent{Billing: q.Billing, BillingMode: q.BillingMode, ConnectionID: q.ConnectionID, Identity: id, MemberID: "member", CatalogHash: input.AssetCatalog.Manifest.Hash, SourceDigest: digest, PromptVersion: imageagent.ArtworkSchema, RouteReference: q.RouteReference, CredentialReference: q.CredentialReference, ConfigurationVersion: q.ConfigurationVersion, Provider: q.Provider, Model: q.Model, Protocol: q.Protocol, Resolution: q.Resolution, Quality: q.Quality, PriceVersion: q.PriceVersion, Points: q.Points, InputProtocol: imageagent.ArtworkSchema, InputDigest: digest}
		if owner == cred.PlatformOwner {
			i.LimitVersion, i.MonthStart = 1, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		}
		f, err := imageagent.NewGenerationFact(i)
		require.NoError(t, err)
		if owner == cred.PlatformOwner {
			f, err = f.BindReservation(imageagent.GenerationReservationReceipt{UnitVersion: ac.AIPointMicrounitV1, IntentID: f.IntentID, Fingerprint: f.Fingerprint, OrganizationID: i.Identity.TenantID, MemberID: i.MemberID, OperationID: "image-reserve:" + f.IntentID, ReservationID: "synthetic", ResourceType: "ai_point", Points: i.Points, PriceVersion: i.PriceVersion, LimitVersion: i.LimitVersion, MonthStart: i.MonthStart})
			require.NoError(t, err)
		}
		f, _, err = f.BeginDispatch()
		require.NoError(t, err)
		factory.facts = flareReadFact{fact: f}
	}
	return input, id
}
