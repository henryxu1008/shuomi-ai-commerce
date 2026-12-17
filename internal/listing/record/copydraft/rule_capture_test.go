package copydraft

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/stretchr/testify/require"
)

func TestWalmartCapturedRuleRejectsContradictoryProviderFeedHeader(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Microsecond)
	raw := []byte(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"MPItemFeedHeader":{"type":"object","required":["feedType"],"properties":{"feedType":{"const":"MP_ITEM_MATCH"}}}}}`)
	sum := sha256.Sum256(raw)
	snap := walmart.RuleSnapshot{Selection: walmart.RuleSelection{FeedType: walmart.FullFeed, ProductType: "Storage", Version: "configured"},
		Header: walmart.FeedHeader{BusinessUnit: "WALMART_US", Locale: "en", Version: "configured", FeedType: walmart.MatchFeed}, Schema: raw, ObservedAt: at}
	// The shared official compiler still deliberately permits this header
	// metadata. New captured evidence must add the narrower full-feed guard.
	require.NoError(t, snap.Validate())
	e := CapturedRule{Snapshot: snap, Ref: RuleRef{ID: uuid.NewString(), Version: "configured", ProductType: "Storage", ObservedAt: at, Hash: snap.Hash()},
		BindingHash: strings.Repeat("1", 64), RawHash: hex.EncodeToString(sum[:])}
	require.False(t, e.Valid(), "matching raw and semantic hashes do not repair a contradictory provider header")
	require.True(t, fullRuleHeader(walmart.FeedHeader{FeedType: walmart.FullFeed}))
	require.True(t, fullRuleHeader(walmart.FeedHeader{}), "official response may omit an optional header field")
}
