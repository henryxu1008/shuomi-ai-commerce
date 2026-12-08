package storecenterapp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShopifyChannelWriterChecksRevocationImmediatelyBeforeEachSend(t *testing.T) {
	ctx := context.Background()
	checks := 0
	writer := guardedShopifyChannelWriter{check: func(checked context.Context) error {
		require.Equal(t, ctx, checked)
		checks++
		return ErrProductAccessChanged
	}}
	// No wire writer exists here. An attempted send would panic.
	require.ErrorIs(t, writer.Activate(ctx), ErrProductAccessChanged)
	require.ErrorIs(t, writer.Publish(ctx), ErrProductAccessChanged)
	require.Equal(t, 2, checks)
}
