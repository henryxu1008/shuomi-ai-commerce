package imageagent

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestPresetImageReceiptCannotReplaceOtherBilling(t *testing.T) {
	f, err := NewGenerationFact(generationTestIntent())
	require.NoError(t, err)
	f, err = f.BindReservation(generationTestReceipt(f))
	require.NoError(t, err)
	f, _, err = f.BeginDispatch()
	require.NoError(t, err)
	_, err = f.RecordSuccess(GenerationSuccess{RequestID: "request", ResponseID: "request", ResultDigest: strings.Repeat("e", 64), ResultUnavailable: "invalid_result", UsageKnown: true, BillableUsage: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}})
	require.ErrorIs(t, err, ErrValidation)
}

func TestPresetImageRetainsFailedUsageAndCeiling(t *testing.T) {
	i := generationTestIntent()
	i.Quality = "low"
	i.Provider, i.Model, i.Protocol = "openrouter", "test/image", d.PresetImageProtocol
	i.ConnectionID = ai.ScopedCommandID("uc-", "fixture", "scope", "actor", "id")
	i.InputProtocol, i.PromptVersion, i.InputDigest = ImageSetSchema, ImageSetSchema, i.SourceDigest
	i.RouteReference = d.AbilityImageBinding("editing", cred.PlatformOwner, i.ConnectionID, i.Model)
	i.ConfigurationVersion = ai.ScopedCommandID("media-", "fixture", cred.PlatformOwner, "editing", i.ConnectionID)
	i.BillingMode, i.Points, i.PriceVersion = ai.ModelPlatformPoints, 70000000, i.ConfigurationVersion
	u := ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}
	i.Billing = ImageBilling{UsageBound: u, ImageRoute: "up|Up", ImageVariant: "router-1k", BoundEvidenceVersion: "proof", OfficialTariff: ai.OfficialModelTariff{
		UnitVersion: ai.AIPointMicrounitV1, PriceVersion: i.PriceVersion, FXVersion: "fx", Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, Model: i.Model, Channel: "openrouter-chat-v1", UsageVersion: ai.PresetImageItemsV1, Rates: ai.OfficialModelRates{OutputImagePerItem: 40000}}}
	require.True(t, i.imageQuote().Valid())
	f, err := NewGenerationFact(i)
	require.NoError(t, err)
	f, err = f.BindReservation(generationTestReceipt(f))
	require.NoError(t, err)
	f, won, err := f.BeginDispatch()
	require.True(t, won)
	require.NoError(t, err)
	u.ImageCostMicros = 39000
	debit, err := i.Billing.ActualMicropoints(i.Model, u)
	require.NoError(t, err)
	require.EqualValues(t, 27300000, debit)
	u.ImageCostMicros = 160000
	proof := GenerationSuccess{ResponseID: "request", RequestID: "request", ResultDigest: strings.Repeat("e", 64), UsageKnown: true, BillableUsage: u, ResultUnavailable: "invalid_result"}
	missing := proof
	missing.BillableUsage.ImageCostMicros = 0
	_, err = f.RecordSuccess(missing)
	require.ErrorIs(t, err, ErrValidation)
	f, err = f.RecordSuccess(proof)
	require.NoError(t, err)
	require.True(t, f.OpenAIImageOverage)
	require.NoError(t, f.Validate())
	debit, err = i.Billing.ActualMicropoints(i.Model, u)
	require.NoError(t, err)
	require.EqualValues(t, 70000000, debit)
	i.Billing.ImageRoute = ""
	require.False(t, i.imageQuote().Valid())
}
