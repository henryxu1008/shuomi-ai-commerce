package httpapi

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestCatalogChoiceIsExactShortLivedAndScoped(t *testing.T) {
	now := time.Now()
	d := newDirectoryChoices()
	d.now = func() time.Time { return now }
	id := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "enterprise", UserID: "admin", EffectiveMemberID: "m"}
	first := d.begin(id, platformBailian, "account", 4, 1)
	first("listed", []string{"first", "Second"})
	d.begin(id, platformBailian, "account", 4, 2)("listed", []string{"third"})
	for _, model := range []string{"first", "Second", "third"} {
		require.True(t, d.contains(id, platformBailian, "account", 4, model))
	}
	require.False(t, d.contains(id, platformBailian, "account", 4, "second"))
	require.False(t, d.contains(id, enterpriseBailian, "account", 4, "first"))
	require.False(t, d.contains(id, platformOpenAI, "account", 4, "first"))
	require.False(t, d.contains(id, platformBailian, "account", 3, "first"))
	require.False(t, d.contains(id, platformBailian, "other", 4, "first"))
	for _, change := range []func(*authidentity.AuthenticatedIdentity){
		func(v *authidentity.AuthenticatedIdentity) { v.UserID = "other" },
		func(v *authidentity.AuthenticatedIdentity) { v.EffectiveMemberID = "other" },
		func(v *authidentity.AuthenticatedIdentity) { v.EffectiveOrganizationID = "other" },
	} {
		other := id
		change(&other)
		require.False(t, d.contains(other, platformBailian, "account", 4, "first"))
	}
	now = now.Add(10 * time.Minute)
	require.False(t, d.contains(id, platformBailian, "account", 4, "first"))
}
func TestDirectoryAbilityHintsAreScopedAndExpireWithChoices(t *testing.T) {
	now := time.Now()
	d := newDirectoryChoices()
	d.now = func() time.Time { return now }
	id := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "org", UserID: "user", EffectiveMemberID: "member"}
	rows := []qualified.DirectoryEntry{{Model: "future", Abilities: []string{"generation", "editing"}}}
	d.beginEntries(id, platformUnified, "conn", 5, 1)("partial", rows)
	rows[0].Abilities[0] = "text"
	want := qualified.DirectoryHint{Generation: true, Editing: true}
	module := modelRoutePricingModule{choices: d}
	base := &qualified.PlatformChannels{}
	platform := module.channelDirectoryHints(base, id, platformUnified)
	enterprise := module.channelDirectoryHints(base, id, enterpriseUnified)
	require.Nil(t, base.DirectoryHint)
	require.Equal(t, want, platform.DirectoryHint("conn", 5, "future"))
	require.Zero(t, enterprise.DirectoryHint("conn", 5, "future"))
	otherMember := id
	otherMember.EffectiveMemberID = "other"
	require.Zero(t, module.channelDirectoryHints(base, otherMember, platformUnified).DirectoryHint("conn", 5, "future"))
	require.Equal(t, want, d.hint(id, platformUnified, "conn", 5, "future"))
	require.True(t, d.contains(id, platformUnified, "conn", 5, "future"))
	require.Zero(t, d.hint(id, enterpriseUnified, "conn", 5, "future"))
	require.Zero(t, d.hint(id, platformUnified, "other", 5, "future"))
	require.Zero(t, d.hint(id, platformUnified, "conn", 6, "future"))
	require.Zero(t, d.hint(id, platformUnified, "conn", 5, "Future"))
	other := id
	other.EffectiveOrganizationID = "other"
	require.Zero(t, d.hint(other, platformUnified, "conn", 5, "future"))
	late := d.beginEntries(id, platformUnified, "conn", 5, 1)
	d.beginEntries(id, platformUnified, "conn", 5, 1)("unavailable", nil)
	late("listed", rows)
	require.Zero(t, d.hint(id, platformUnified, "conn", 5, "future"))
	d.beginEntries(id, enterpriseUnified, "conn", 5, 1)("listed", rows)
	require.True(t, d.hint(id, enterpriseUnified, "conn", 5, "future").Text)
	require.True(t, enterprise.DirectoryHint("conn", 5, "future").Text)
	now = now.Add(10 * time.Minute)
	require.Zero(t, enterprise.DirectoryHint("conn", 5, "future"))
	require.Zero(t, d.hint(id, enterpriseUnified, "conn", 5, "future"))
}
func TestCompatibleChoiceOnlyOnAuthoritativeAbsence(t *testing.T) {
	d := newDirectoryChoices()
	id := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "enterprise", UserID: "admin", EffectiveMemberID: "member"}
	start := func() func(string, []string) { return d.beginCompatible(id, "id", 1) }
	allows := func(model string) bool { return d.compatible(id, "id", 1, model) }
	require.False(t, allows("x"))
	start()("unsupported", nil)
	require.True(t, allows("x"))
	older := start()
	require.False(t, allows("x"))
	start()("listed", []string{"a"})
	older("empty", nil)
	require.False(t, allows("x"))
	require.True(t, allows("a"))
	require.False(t, d.compatible(id, "id", 2, "a"))
	require.False(t, d.contains(id, platformOpenAI, "id", 1, "a"))
	for _, status := range []string{"partial", "denied", "timeout", "throttled", "unavailable", "unconfirmed", "listed"} {
		start()("empty", nil)
		require.True(t, allows("x"))
		start()(status, nil)
		require.False(t, allows("x"))
	}
	start()("empty", []string{"a"})
	require.False(t, allows("x"))
}

func TestDirectoryChoiceDoesNotOverrideVerifiedImageEndpoints(t *testing.T) {
	id := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	for _, kind := range []directoryKind{enterpriseUnified, platformUnified} {
		choices := newDirectoryChoices()
		row := qualified.DirectoryEntry{Model: "future", Abilities: []string{"generation", "editing"}, ImageTokens: &testrates.ImageTokenRate{TextInput: 5e6, ImageInput: 8e6, ImageOutput: 30e6}}
		choices.beginEntries(id, kind, "conn", 1, 1)("listed", []qualified.DirectoryEntry{row})
		require.True(t, choices.contains(id, kind, "conn", 1, row.Model))
		hint := choices.hint(id, kind, "conn", 1, row.Model)
		confirmed := qualified.DirectoryHint{Generation: true}
		require.Equal(t, confirmed, confirmed.Merge(hint))
		require.Zero(t, hint)
	}
}
