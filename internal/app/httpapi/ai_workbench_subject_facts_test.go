package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/description"
	"github.com/stretchr/testify/require"
)

// Presence is a plain-text fact of the authorized version, not metadata about
// review, locale or readiness to sell. Never serialize source copy here.
func TestOwnSubjectContentFacts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		snapshot catalog.ProductSnapshot
		want     string
	}{
		{"blank and image only", catalog.ProductSnapshot{Title: " \t", Description: `<p><img src="https://example.org/x.png" alt="alt"></p>`, DescriptionFormat: description.HTML, SellingPoints: []string{"", "  "}}, `{"titlePresent":false,"descriptionPresent":false,"sellingPointCount":0}`},
		{"effective text", catalog.ProductSnapshot{Title: " Owned ", Description: "<p>One &amp; two</p>", DescriptionFormat: description.HTML, SellingPoints: []string{"first", " ", "second"}}, `{"titlePresent":true,"descriptionPresent":true,"sellingPointCount":2}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(ownSubjectContentFacts(tc.snapshot))
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(data))
		})
	}
}
