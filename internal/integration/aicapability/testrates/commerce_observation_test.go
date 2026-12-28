package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestCommerceObservationKeepsAnActiveWindowAndRenewsOnlyFromFreshDocuments(t *testing.T) {
	const id = "gpt-5.4-mini"
	start := time.Now().UTC().Truncate(time.Second).Add(500 * time.Millisecond)
	now := start
	reads := 0
	doc, card := openAIStandardFixture, modelCapacityFixture()
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		reads++
		require.Empty(t, r.Header.Get("Authorization"))
		if r.URL.String() == openAIURL {
			return publicReply(doc), nil
		}
		return publicReply(card), nil
	}))
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	read := func() Observation {
		t.Helper()
		r, ok := c.CommerceObservation(id, now)
		require.True(t, ok)
		return r
	}
	_, ok := c.CommerceObservation(id, now)
	require.False(t, ok)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	first := read()
	require.Equal(t, start.Add(time.Minute), first.Until)
	_, ok = c.CommerceObservation(id, start.Add(-time.Nanosecond))
	require.False(t, ok)
	_, ok = c.CommerceObservation(first.ConfirmedSnapshot, now)
	require.False(t, ok, "a named alias does not attest to a different registration")
	now = start.Add(6 * time.Hour)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	require.Equal(t, first, read())
	now = start.Add(12 * time.Hour)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	require.Equal(t, first, read())
	// The purpose owner persists whole seconds. There must not be a gap
	// between the end of that lease and the already confirmed successor.
	now = start.Add(ai.CommerceModelCapacityLifetime).Truncate(time.Second)
	next := read()
	require.Equal(t, start.Add(12*time.Hour+time.Minute), next.Until)
	_, ok = c.Current("openai", id, now)
	require.False(t, ok, "a renewed document is not a signed offer")
	require.Equal(t, 6, reads)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	require.Equal(t, next, read(), "keep the active successor stable too")
	now = now.Add(ai.CommerceModelCapacityLifetime)
	_, ok = c.CommerceObservation(id, now)
	require.False(t, ok)
	require.False(t, c.CommerceSnapshotChanged(id, id, first.ConfirmedSnapshot))
	require.Equal(t, 8, reads)
	// A changed sheet evicts the old estimate even when its card cannot be priced.
	now = now.Add(time.Minute)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	require.Equal(t, first.Detail, read().Detail)
	doc = strings.Replace(doc, "$0.75 |", "$0.76 |", 1)
	now = now.Add(time.Minute)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	_, ok = c.CommerceObservation(id, now)
	require.False(t, ok)
	require.False(t, c.CommerceSnapshotChanged(id, id, first.ConfirmedSnapshot))
	card = strings.Replace(card, "$0.750", "$0.760", 1)
	now = now.Add(time.Minute)
	c.RefreshCommerceDocuments(t.Context(), id, allow)
	require.EqualValues(t, 760000, read().Input)
	require.False(t, c.CommerceSnapshotChanged(id, id, first.ConfirmedSnapshot))
}

func TestCommerceSnapshotChangedRequiresAnExplicitContradiction(t *testing.T) {
	const id = "gpt-5.4-mini"
	const old = id + "-2026-03-17"
	const current = id + "-2026-06-20"
	good := modelCapacityFixture()
	changed := strings.Replace(good, old, current, 1)
	for _, tc := range []struct {
		name, card     string
		changed, ready bool
	}{
		{"new-default", changed, true, true},
		{"no-snapshot", strings.Replace(good, "- Default snapshot: `"+old+"`\n", "", 1), false, false},
		{"unknown-layout", "unparseable", false, false},
		{"duplicate-snapshot", strings.Replace(changed, "## Pricing", "Other specs.\n\n- Default snapshot: `"+old+"`\n\n## Pricing", 1), false, false},
		{"wrong-slug", strings.Replace(changed, "Model ID: `"+id+"`", "Model ID: `other`", 1), false, false},
		{"editorial", good + "\n## Other notes\n", false, true},
		{"capacity-change", strings.Replace(good, "400,000 context", "500,000 context", 1), false, true},
		{"no-capacity", openAIDetailFixture, false, false},
		{"unsupported-structure", strings.Replace(good, "## Supported features", "## Unsupported features", 1), true, false},
		{"conflicting-structure", good + "\n## Unsupported features\n\n- structured_outputs\n", false, false},
		{"no-responses", strings.Replace(good, "| Supported |", "| Unsupported |", 1), true, false},
		{"ambiguous-responses", strings.Replace(good, "| Supported |", "| Unknown |", 1), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == openAIURL {
					return publicReply(openAIStandardFixture), nil
				}
				return publicReply(tc.card), nil
			}))
			require.False(t, c.CommerceSnapshotChanged(id, id, old))
			c.RefreshCommerceDocuments(t.Context(), id, func(context.Context) bool { return true })
			_, ok := c.CommerceObservation(id, time.Now())
			require.Equal(t, tc.ready, ok)
			require.Equal(t, tc.changed, c.CommerceSnapshotChanged(id, id, old))
			require.Equal(t, tc.changed, c.CommerceSnapshotChanged(id, "", old))
			require.Equal(t, tc.changed, c.CommerceSnapshotChanged(old, id, old))
			require.Equal(t, tc.changed, c.CommerceSnapshotChanged(old, "", old))
			require.False(t, c.CommerceSnapshotChanged("other", id, old))
			require.False(t, c.CommerceSnapshotChanged(id, "other", old))
		})
	}
}

func TestCommerceObservationRevocationDuringRefresh(t *testing.T) {
	const model = "gpt-5.4-mini"
	const old = model + "-2026-03-17"
	allowed := true
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == openAIURL {
			return publicReply(openAIStandardFixture), nil
		}
		allowed = false
		return publicReply(strings.Replace(modelCapacityFixture(), old, model+"-2026-05-20", 1)), nil
	}))
	c.RefreshCommerceDocuments(t.Context(), model, func(context.Context) bool {
		_, _ = c.CommerceObservation(model, time.Now())
		return allowed
	})
	require.False(t, allowed)
	_, ok := c.CommerceObservation(model, time.Now())
	require.False(t, ok)
	require.False(t, c.CommerceSnapshotChanged(model, model, old))
}
