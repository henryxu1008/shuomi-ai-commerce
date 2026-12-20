package routeconfiguration

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestOpenAIImageOptionScopeAndFX(t *testing.T) {
	const model = "image-next"
	s := &PlatformChannels{AbilityMaximumMicropoints: 70_000_000}
	a := admittedAbility{Owner: cred.PlatformOwner, Proof: "probe-v1", Version: "revision", Target: textTestTarget{model: model, ability: "editing", enterpriseOpenAI: true, meta: cred.Metadata{
		Provider: "openai", OrganizationID: cred.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "test", "image", "account", "platform"), BaseURL: cred.OfficialOpenAIBaseURL, Channel: cred.OfficialOpenAIChannel, Region: "global", Revision: 1, KeyPresent: true, Enabled: true,
	}.WithIdentity()}, Rate: testrates.Observation{Price: testrates.Price{Provider: "openai", Model: model, Snapshot: model + "-2026-01-02"}, ImageCandidate: true, ImageTokens: testrates.ImageTokenRate{TextInput: 5e6, ImageInput: 8e6, ImageOutput: 30e6}}}
	fx := d.PublishedFXRate{Version: "rate", Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, EffectiveFrom: time.Now().Add(-time.Hour), EffectiveUntil: time.Now().Add(time.Hour)}
	require.True(t, s.openAIImageStopped(t.Context(), a.Target.meta))
	s.OpenAIImageStop = func(_ context.Context, owner, connection string) (bool, error) { return false, nil }
	require.False(t, s.openAIImageStopped(t.Context(), a.Target.meta))
	_, ok := a.openAIOption(s.AbilityMaximumMicropoints, nil)
	require.False(t, ok)
	_, ok = a.openAIOption(s.AbilityMaximumMicropoints, []d.PublishedFXRate{fx, fx})
	require.False(t, ok)
	_, ok = a.openAIOption(s.AbilityMaximumMicropoints-1, []d.PublishedFXRate{fx})
	require.False(t, ok)
	option, ok := a.openAIOption(s.AbilityMaximumMicropoints, []d.PublishedFXRate{fx})
	require.True(t, ok)
	require.Equal(t, d.OpenAIAbilityImageProtocol, option.Profile.Protocol)
	require.Equal(t, option.RevisionID, option.Profile.PriceVersion)
	require.EqualValues(t, 70000000, option.Profile.Points)
	fx.Version = "new-rate"
	next, ok := a.openAIOption(s.AbilityMaximumMicropoints, []d.PublishedFXRate{fx})
	require.True(t, ok)
	require.NotEqual(t, option.RevisionID, next.RevisionID)
	fx.CNYMicrosPerCurrencyUnit = 10000000
	_, ok = a.openAIOption(s.AbilityMaximumMicropoints, []d.PublishedFXRate{fx})
	require.False(t, ok)
	a.Owner = "tenant"
	a.Target.meta.OrganizationID = a.Owner
	a.Target.meta = a.Target.meta.WithIdentity()
	own, ok := a.openAIOption(0, nil)
	require.True(t, ok)
	require.Zero(t, own.Profile.Points)
	require.True(t, own.Profile.Billing.ValidOwnedOpenAIImage(model, true))
	a.Target.meta.BaseURL = "https://example.invalid/v1"
	_, ok = a.openAIOption(0, nil)
	require.False(t, ok)
}
