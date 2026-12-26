package testrates

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestConfiguredCommerceDocumentsRefreshIsBoundedAndShared(t *testing.T) {
	const model = "gpt-5.4-mini"
	var reads atomic.Int32
	var down atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Nil(t, r.Body)
		end, bounded := r.Context().Deadline()
		require.True(t, bounded)
		require.LessOrEqual(t, time.Until(end), 12*time.Second)
		if reads.Add(1) == 1 {
			close(entered)
			<-release
		}
		if down.Load() {
			return nil, errors.New("unavailable")
		}
		if r.URL.String() == openAIURL {
			return publicReply(openAIStandardFixture), nil
		}
		require.Equal(t, "https://developers.openai.com/api/docs/models/"+model+".md", r.URL.String())
		return publicReply(modelCapacityFixture()), nil
	}))
	now := time.Now().UTC()
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	c.RefreshCommerceDocuments(t.Context(), model, func(context.Context) bool { return false })
	require.Zero(t, reads.Load())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); c.RefreshCommerceDocuments(t.Context(), model, allow) }()
	<-entered
	waiters := make(chan struct{}, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.RefreshCommerceDocuments(t.Context(), model, func(context.Context) bool { waiters <- struct{}{}; return true })
		}()
	}
	for range 10 {
		<-waiters
	}
	close(release)
	wg.Wait()
	require.EqualValues(t, 2, reads.Load())
	f, ok := c.Current("openai", model, now)
	require.True(t, ok)
	// The price owner may have cached this observation before qualification.
	// Model a slightly later still-live receipt and expire only the observation.
	receiptAt := now.Add(30 * time.Second)
	cap := ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: f.PublicModel, Snapshot: f.ConfirmedSnapshot, ContextTokens: f.CommerceLimits.Context, InputTokens: f.CommerceLimits.Input, OutputTokens: f.CommerceLimits.Output, PriceDocumentSHA: hex.EncodeToString(f.Document[:]), ModelCardSHA: hex.EncodeToString(f.Detail[:]), SourceSHA: strings.Repeat("a", 64), ObservedAt: receiptAt.Unix(), ValidUntil: receiptAt.Add(ai.CommerceModelCapacityLifetime).Unix()}
	current := func() bool {
		_, ok := c.CommerceExecutionDocumentsCurrent(model, cap, f.EnterpriseMaxInput, f.Input, f.Output, f.Cached, now)
		return ok
	}
	now = receiptAt
	require.True(t, current())
	now = now.Add(ai.CommerceModelCapacityLifetime - 29*time.Second)
	require.True(t, cap.CurrentAt(now))
	require.False(t, current())
	c.RefreshCommerceDocuments(t.Context(), model, allow)
	require.True(t, current())
	require.EqualValues(t, 4, reads.Load())
	now = now.Add(30 * time.Second)
	require.False(t, current(), "refresh never prolongs the qualification itself")
	// Outage recovery, without spawning a timer or repeating a model test.
	down.Store(true)
	now = now.Add(time.Minute)
	c.RefreshCommerceDocuments(t.Context(), model, allow)
	c.RefreshCommerceDocuments(t.Context(), model, allow)
	require.EqualValues(t, 5, reads.Load())
	now = now.Add(31 * time.Second)
	down.Store(false)
	c.RefreshCommerceDocuments(t.Context(), model, allow)
	require.EqualValues(t, 7, reads.Load())
}

func TestCommerceRefreshDifferentModelsShareFetchSlot(t *testing.T) {
	const first, second = "gpt-5.4-mini", "gpt-other-mini"
	var reads atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	sheet := strings.Replace(openAIStandardFixture, "| gpt-5.4-mini | $0.75 | $4.50 | $0.075 |", "| gpt-5.4-mini | $0.75 | $4.50 | $0.075 |\n| "+second+" | $0.75 | $4.50 | $0.075 |", 1)
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		if reads.Add(1) == 1 {
			close(entered)
			<-release
		}
		if r.URL.String() == openAIURL {
			return publicReply(sheet), nil
		}
		switch r.URL.String() {
		case "https://developers.openai.com/api/docs/models/" + first + ".md":
			return publicReply(modelCapacityFixture()), nil
		case "https://developers.openai.com/api/docs/models/" + second + ".md":
			return publicReply(strings.ReplaceAll(modelCapacityFixture(), first, second)), nil
		default:
			t.Errorf("unexpected official document %s", r.URL)
			return nil, errors.New("unexpected document")
		}
	}))
	allowed := func(context.Context) bool { return true }
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); c.RefreshCommerceDocuments(t.Context(), first, allowed) }()
	<-entered
	// A short deadline while the other model owns the slot is merely local
	// contention. It must not leave the absent model on a 30s cooldown.
	short, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
	c.RefreshCommerceDocuments(short, second, allowed)
	cancel()
	require.EqualValues(t, 1, reads.Load())
	waiting := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		var once sync.Once
		c.RefreshCommerceDocuments(t.Context(), second, func(context.Context) bool {
			once.Do(func() { close(waiting) })
			return true
		})
	}()
	<-waiting
	close(release)
	wg.Wait()
	require.EqualValues(t, 4, reads.Load())
	_, ok := c.Current("openai", second, time.Now())
	require.True(t, ok, "different model fetched rather than incorrectly backed off")
}
