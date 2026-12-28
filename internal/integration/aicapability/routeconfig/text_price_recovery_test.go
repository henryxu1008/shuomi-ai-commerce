package routeconfiguration

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestRecoverTextPriceSnapshot(t *testing.T) {
	now := time.Now().UTC()
	p := &TextTests{cfg: TextTestConfig{Operator: PlatformOpenAITextProbeOperator{"ops", "project", "user", "member"}, Version: "price-1", From: now.Add(-24 * time.Hour), Until: now.Add(time.Hour)}}
	m := cred.Metadata{OrganizationID: cred.PlatformOwner, Provider: "openai", ConnectionID: "connection", BaseURL: cred.OfficialOpenAIBaseURL, Revision: 1}
	target := textTestTarget{meta: m.WithIdentity(), model: "future-openai", source: "registered-text", version: "v1", registration: 1, enterpriseOpenAI: true}
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: target.model, Snapshot: "future-openai-01", Input: 1000000, Output: 2000000}, EnterpriseMaxInput: 16384, Until: now.Add(-time.Hour)}
	const key = "00112233-4455-4677-8899-aabbccddeeff"
	old, why := p.quote(target, key, rate)
	require.Empty(t, why)
	e := ai.TextTestEvidence{RequestKey: key, OfferID: old.id, Expires: rate.Until}
	rate.Until = now.Add(time.Minute)
	require.True(t, p.matchesPriceSnapshot(target, &e, rate))
	changed := rate
	changed.Snapshot = "future-openai-02"
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	changed = rate
	changed.Detail[1] = 5
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	e.TextSnapshot = rate.Snapshot
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	changed.ConfirmedSnapshot = rate.Snapshot
	changed.Input++
	require.True(t, p.matchesPriceSnapshot(target, &e, changed))
	changed.Snapshot = ""
	changed.ConfirmedSnapshot = ""
	require.False(t, snapshotChanged(e.TextSnapshot, changed))
	changed.ConfirmedSnapshot = target.model
	require.True(t, snapshotChanged(e.TextSnapshot, changed))
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	e.TextSnapshot = target.model
	require.True(t, p.matchesPriceSnapshot(target, &e, changed))
	require.False(t, p.matchesPriceSnapshot(target, &e, rate))
}

func TestRecoverTextPricePreservesPricesAndGrants(t *testing.T) {
	const conn = "a"
	book := &d.PlatformPricesSnapshot{Prices: []d.PublishedModelPrice{{ID: "manual", PlatformConnectionID: conn, Model: "same"}}, Automatic: []d.AutomaticTextPrice{{ConnectionID: conn, Model: "draft", Draft: &d.DraftTextEstimate{}}}}
	require.True(t, priceExists(book, conn, "same"))
	require.True(t, priceExists(book, conn, "draft"))
	require.False(t, priceExists(book, "b", "same"))
	require.False(t, priceExists(book, conn, "new"))
	var l priceLink
	require.True(t, l.unpriced("same"))
	l.channel.Organizations = []string{"trial"}
	require.False(t, l.unpriced("same"))
	l.channel.Organizations = nil
	l.channel.PriceID = "manual"
	require.False(t, l.unpriced("same"))
}
