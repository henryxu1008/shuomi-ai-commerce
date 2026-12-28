package routeconfiguration

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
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

	// A card may name the exact requested model without a default snapshot.
	// Only an exact reconstruction of that offer can replace explicit proof.
	exact := rate
	exact.Snapshot, exact.PublicModel = "", target.model
	exact.Until = e.Expires
	offer, why := p.quote(target, key, exact)
	require.Empty(t, why)
	e.OfferID = offer.id
	exact.Until = now.Add(time.Minute)
	require.True(t, p.matchesPriceSnapshot(target, &e, exact))
	changed = exact
	changed.Detail[0]++
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	changed = exact
	changed.Input++
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	changed = exact
	changed.ConfirmedSnapshot = rate.Snapshot
	require.False(t, p.matchesPriceSnapshot(target, &e, changed))
	e.TextSnapshot = rate.Snapshot
	require.False(t, p.matchesPriceSnapshot(target, &e, exact))
}

func TestRecoverTextPricePreservesPricesAndGrants(t *testing.T) {
	const conn = "a"
	book := &d.PlatformPricesSnapshot{Prices: []d.PublishedModelPrice{{ID: "manual", PlatformConnectionID: conn, Model: "same"}}, Automatic: []d.AutomaticTextPrice{{ConnectionID: conn, Model: "draft", Draft: &d.DraftTextEstimate{}}}}
	p := &TextTests{}
	blocked := func(account, model string) bool {
		return p.priceBlocksRecovery(book, textTestTarget{meta: cred.Metadata{ConnectionID: account}, model: model})
	}
	require.True(t, blocked(conn, "same"))
	require.True(t, blocked(conn, "draft"))
	require.False(t, blocked("b", "same"))
	require.False(t, blocked(conn, "new"))
	var l priceLink
	require.True(t, l.unpriced("same"))
	l.channel.Organizations = []string{"trial"}
	require.False(t, l.unpriced("same"))
	l.channel.Organizations = nil
	l.channel.PriceID = "manual"
	require.False(t, l.unpriced("same"))
}

func TestRecoverTextPriceBailianDraft(t *testing.T) {
	p := &TextTests{cfg: TextTestConfig{BailianEnterpriseText: true}}
	m := cred.Metadata{OrganizationID: cred.PlatformOwner, ConnectionID: "a", Revision: 3, Provider: "bailian", Channel: providerpreset.PlatformBailianTextSetup}
	target := textTestTarget{meta: m, model: "same", version: "v1", source: m.Channel}
	row := d.AutomaticTextPrice{ConnectionID: m.ConnectionID, CredentialRevision: m.Revision, Model: target.model, ModelVersion: target.version, Draft: &d.DraftTextEstimate{Currency: "CNY"}}
	book := &d.PlatformPricesSnapshot{Automatic: []d.AutomaticTextPrice{row}}
	require.False(t, p.priceBlocksRecovery(book, target))
	require.True(t, (&TextTests{}).priceBlocksRecovery(book, target))
	other := target
	other.source = "model-draft"
	require.True(t, p.priceBlocksRecovery(book, other))
	for _, mutate := range []func(*d.AutomaticTextPrice){
		func(a *d.AutomaticTextPrice) { a.CredentialRevision-- },
		func(a *d.AutomaticTextPrice) { a.ModelVersion = "v0" },
		func(a *d.AutomaticTextPrice) { a.Draft = &d.DraftTextEstimate{Currency: "USD"} },
		func(a *d.AutomaticTextPrice) { a.Draft, a.PriceID = nil, "official" },
	} {
		book.Automatic[0] = row
		mutate(&book.Automatic[0])
		require.True(t, p.priceBlocksRecovery(book, target))
	}
	book.Automatic[0] = row
	book.Prices = []d.PublishedModelPrice{{ID: "manual", PlatformConnectionID: m.ConnectionID, Model: target.model}}
	require.True(t, p.priceBlocksRecovery(book, target))
}
