package aicapability

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestChatMergeQuoteBaseline(t *testing.T) {
	in := singleImageQuoteInput(t, nil)
	in.ModelPurpose = "content-title"
	quote, err := QuoteText(in)
	require.NoError(t, err)
	require.Equal(t, "53eab90cd04330955db758ba757a85d9085c567f3a60521d3da50f4fda40bd85", quote.InputHash)
}
