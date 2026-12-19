package routeconfiguration

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFixedMiniQuoteIsSignedTimedAndBoundToOriginalOffer(t *testing.T) {
	signer, e := NewFixedMiniQuoteSigner(time.Minute)
	require.NoError(t, e)
	now := time.Date(2026, 12, 18, 4, 0, 0, 0, time.UTC)
	ceiling := now.Add(3 * time.Second)
	token, expires, ok := signer.issue("original-exact-offer", now, ceiling)
	require.True(t, ok)
	require.Equal(t, ceiling, expires)
	got, ok := signer.validate("original-exact-offer", token, now)
	require.True(t, ok)
	require.Equal(t, ceiling, got)
	_, ok = signer.validate("other-exact-offer", token, now)
	require.False(t, ok)
	_, ok = signer.validate("original-exact-offer", token, ceiling)
	require.False(t, ok)
	_, ok = signer.validate("original-exact-offer", token, now.Add(-time.Nanosecond))
	require.False(t, ok)
	parts := strings.Split(token, ".")
	parts[1] = "1797567000000000000"
	_, ok = signer.validate("original-exact-offer", strings.Join(parts, "."), now)
	require.False(t, ok, "client cannot choose the expiry")
	other, e := NewFixedMiniQuoteSigner(time.Minute)
	require.NoError(t, e)
	_, ok = other.validate("original-exact-offer", token, now)
	require.False(t, ok)
	_, _, ok = signer.issue("original-exact-offer", now, now)
	require.False(t, ok)
	_, e = NewFixedMiniQuoteSigner(time.Minute + time.Nanosecond)
	require.Error(t, e)
}
