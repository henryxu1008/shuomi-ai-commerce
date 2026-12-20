package image

import (
	"context"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

type sourceEditorFunc func(context.Context, SourceEditRequest) (Candidate, error)

func (f sourceEditorFunc) EditSources(ctx context.Context, r SourceEditRequest) (Candidate, error) {
	return f(ctx, r)
}

func validSourceEditRequest() SourceEditRequest {
	second := validSourceAsset()
	second.MediaType = "image/png"
	second.SourceAssetID = "source-2"
	second.URL = "https://example.com/two.png"
	second.SourceURL = second.URL
	first := validSourceAsset()
	first.MediaType = "image/png"
	return SourceEditRequest{Sources: []Asset{first, second}, ReferenceBytes: [][]byte{[]byte("one"), []byte("two")}, Product: validProductContext(), Prompt: "preserve actual product, show its details", PromptVersion: "source-edit-v1", Authorization: &UsageQuote{Operation: SourceEditOperation, Provider: "grsai", RouteReference: "route", Model: "gpt-image-2.5", CredentialReference: "credential", ConfigurationVersion: "version", PricingVersion: "price", Fingerprint: "fingerprint", MaximumOutputs: 1, MaximumModelCalls: 1}}
}

func TestSourceEditCapabilityCopiesEveryReferenceAndRequiresSingleCall(t *testing.T) {
	request := validSourceEditRequest()
	var received SourceEditRequest
	capability, err := NewSourceEditCapability(sourceEditorFunc(func(_ context.Context, r SourceEditRequest) (Candidate, error) {
		received = r
		return Candidate{Asset: validInlineGeneratedAsset(RoleScene, SourceEditOperation, []byte("generated"))}, nil
	}))
	require.NoError(t, err)
	_, err = capability.EditSources(context.Background(), request)
	require.NoError(t, err)
	request.ReferenceBytes[1][0] = 'X'
	request.Sources[1].Operations[0] = "changed"
	require.Equal(t, []byte("two"), received.ReferenceBytes[1])
	require.NotEqual(t, "changed", received.Sources[1].Operations[0])
	for _, mode := range []string{"authorization", "calls", "sourceCount", "missingBytes", "duplicate", "prompt"} {
		t.Run(mode, func(t *testing.T) {
			bad := validSourceEditRequest()
			switch mode {
			case "authorization":
				bad.Authorization = nil
			case "calls":
				bad.Authorization.MaximumModelCalls = 2
			case "sourceCount":
				bad.Sources = bad.Sources[:1]
			case "missingBytes":
				bad.ReferenceBytes[1] = nil
			case "duplicate":
				bad.Sources[1] = bad.Sources[0]
			case "prompt":
				bad.Prompt = ""
			}
			_, err := capability.EditSources(context.Background(), bad)
			require.ErrorIs(t, err, ErrInputInvalid)
		})
	}
}

func TestSourceEditRejectsPassThroughOfAnyOriginal(t *testing.T) {
	request := validSourceEditRequest()
	capability, err := NewSourceEditCapability(sourceEditorFunc(func(_ context.Context, r SourceEditRequest) (Candidate, error) {
		asset := validInlineGeneratedAsset(RoleScene, SourceEditOperation, []byte("generated"))
		asset.Bytes = nil
		asset.URL = r.Sources[1].URL
		return Candidate{Asset: asset}, nil
	}))
	require.NoError(t, err)
	_, err = capability.EditSources(context.Background(), request)
	require.ErrorIs(t, err, ErrOutputValidation)
}

func TestOpenAILowEditRequiresOneInlinePNGOrJPEGAndBoundPricing(t *testing.T) {
	for _, owned := range []bool{true, false} {
		request := validSourceEditRequest()
		q := request.Authorization
		q.OpenAILowEdit, q.Provider, q.Model = true, "openai", "gpt-image-2"
		q.PricingVersion = ""
		if !owned {
			q.ReferencePriceVersion, q.PricingVersion, q.MaximumCostMicros = q.ConfigurationVersion, q.ConfigurationVersion, 700000
		}
		_, err := CloneSourceEditRequest(request)
		require.ErrorIs(t, err, ErrInputInvalid)
		request.Sources, request.ReferenceBytes = request.Sources[:1], request.ReferenceBytes[:1]
		source := &request.Sources[0]
		source.URL, source.SourceURL, source.ManagedSourceDigest = "", "", strings.Repeat("a", 64)
		_, err = CloneSourceEditRequest(request)
		require.NoError(t, err)
		source.MediaType = "image/webp"
		_, err = CloneSourceEditRequest(request)
		require.ErrorIs(t, err, ErrInputInvalid)
		source.MediaType = "image/jpeg"
		q.PricingVersion = "different"
		_, err = CloneSourceEditRequest(request)
		require.ErrorIs(t, err, ErrInputInvalid)
	}
}

func TestPresetImageRequiresSingleEditWithoutMixedAuthorization(t *testing.T) {
	for _, owned := range []bool{false, true} {
		request := validSourceEditRequest()
		q := request.Authorization
		q.PresetImageEdit, q.Provider, q.Model = true, "volcengine", "ark-test"
		q.PricingVersion = ""
		if !owned {
			q.ReferencePriceVersion, q.PricingVersion, q.MaximumCostMicros = q.ConfigurationVersion, q.ConfigurationVersion, 700000
		}
		_, err := CloneSourceEditRequest(request)
		require.ErrorIs(t, err, ErrInputInvalid)
		request.Sources, request.ReferenceBytes = request.Sources[:1], request.ReferenceBytes[:1]
		source := &request.Sources[0]
		source.URL, source.SourceURL, source.ManagedSourceDigest = "", "", strings.Repeat("b", 64)
		_, err = CloneSourceEditRequest(request)
		require.NoError(t, err)
		for _, mutate := range []func(*UsageQuote){
			func(a *UsageQuote) { a.OpenAILowEdit = true },
			func(a *UsageQuote) { a.Provider = "openai" },
			func(a *UsageQuote) { a.Provider = "bailian" },
			func(a *UsageQuote) { a.MaximumModelCalls = 2 },
			func(a *UsageQuote) { a.ReferencePriceVersion = "stale" },
		} {
			invalid := *q
			mutate(&invalid)
			_, err = NormalizeUsageAuthorization(invalid, SourceEditOperation)
			require.ErrorIs(t, err, ErrInputInvalid)
		}
	}
}

func TestSourceEditAcceptsAConfirmedPrivateOriginalWithoutURL(t *testing.T) {
	request := validSourceEditRequest()
	source := &request.Sources[0]
	request.Authorization.Provider = "openai"
	request.Authorization.Model = "gpt-image-2.5-flare-2026-09-08"
	request.Authorization.ReferencePriceVersion = request.Authorization.PricingVersion
	request.Authorization.MaximumCostMicros = 1
	source.URL, source.SourceURL = "", ""
	source.ManagedSourceDigest = strings.Repeat("a", 64)
	capability, err := NewSourceEditCapability(sourceEditorFunc(func(_ context.Context, r SourceEditRequest) (Candidate, error) {
		require.Equal(t, request.Sources, r.Sources)
		asset := validInlineGeneratedAsset(RoleScene, SourceEditOperation, []byte("generated"))
		asset.SourceURL = ""
		asset.ManagedSourceDigest = r.Sources[0].ManagedSourceDigest
		return Candidate{Asset: asset}, nil
	}))
	require.NoError(t, err)
	result, err := capability.EditSources(context.Background(), request)
	require.NoError(t, err)
	require.Empty(t, result.Asset.SourceURL)
	require.Equal(t, source.ManagedSourceDigest, result.Asset.ManagedSourceDigest)

	request.Authorization = validSourceEditRequest().Authorization
	_, err = capability.EditSources(context.Background(), request)
	require.ErrorIs(t, err, ErrInputInvalid)

	source.ManagedSourceDigest = ""
	_, err = capability.EditSources(context.Background(), request)
	require.ErrorIs(t, err, ErrInputInvalid)
}

func TestSourceEditPreservesBoundedPromptTextIncludingMethodNewlines(t *testing.T) {
	request := validSourceEditRequest()
	request.Prompt = "\n" + request.Prompt + "\n"
	cloned, err := CloneSourceEditRequest(request)
	require.NoError(t, err)
	require.Equal(t, request.Prompt, cloned.Prompt, "text must not be trimmed or re-fingerprinted")
	for _, invalid := range []string{"", " \t\r\n", strings.Repeat("x", (64<<10)+1)} {
		request.Prompt = invalid
		_, err := CloneSourceEditRequest(request)
		require.ErrorIs(t, err, ErrInputInvalid)
	}
}
