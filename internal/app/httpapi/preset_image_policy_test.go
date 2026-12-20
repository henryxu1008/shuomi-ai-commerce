package httpapi

import (
	"net/http"
	"testing"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type presetPolicyReader struct {
	d.SharedCategoryReader
	transport *http.Transport
}

func (r presetPolicyReader) PresetImageTransport(owned bool, provider string) http.RoundTripper {
	if owned && provider == "grsai" {
		return r.transport
	}
	return nil
}

func TestPresetImagePolicyKeepsProviderAndOwner(t *testing.T) {
	tr := &http.Transport{}
	var policies d.SharedCategoryReader = productImagePolicies{SharedCategoryReader: presetPolicyReader{transport: tr}}
	reader, ok := policies.(d.ImageTransportReader)
	require.True(t, ok)
	require.Same(t, tr, reader.PresetImageTransport(true, "grsai"))
	require.Nil(t, reader.PresetImageTransport(false, "grsai"))
	require.Nil(t, reader.PresetImageTransport(true, "google"))
}
