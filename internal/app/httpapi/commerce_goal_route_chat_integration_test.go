//go:build integration

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	channels "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestCommerceGoalAuthorizedRouteChat(t *testing.T) {
	g := newGoalWire(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{commerceTaskFunds: true, plainReply: true, transport: func(*testing.T, *atomic.Int32) http.RoundTripper { return g }, exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, s *httptest.Server, _ *collection.Service, legacy, plans *atomic.Int32) {
		r := newGoalRouteAccounts(t, f, app)
		exerciseGoalRoutes(t, ctx, f, app, s, g, r)
		require.Zero(t, legacy.Load())
		require.Zero(t, plans.Load())
	}})
}

type witnessGoalSecrets struct {
	*channels.Store
	reads atomic.Int32
}

func (w *witnessGoalSecrets) Resolve(ctx context.Context, org, id, key string) (cred.Secret, error) {
	w.reads.Add(1)
	return w.Store.Resolve(ctx, org, id, key)
}
func (w *witnessGoalSecrets) ResolveOwnedText(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	w.reads.Add(1)
	return w.Store.ResolveOwnedText(ctx, m)
}

type goalBalance struct{ Available, Consumed, Reserved, MemberReserved, MemberConsumed, Reservations, HoldEvents, NonDirect, DirectReceipts int64 }
type goalChatRead struct {
	Offer       *commerceGoalOfferView `json:"commerceGoalOffer"`
	Unavailable bool                   `json:"commerceGoalUnavailable"`
	Messages    []struct {
		ID           string
		Usage        *commerceUsageView `json:"commerceGoalUsage"`
		CommerceGoal *struct{ Text string }
	}
}
