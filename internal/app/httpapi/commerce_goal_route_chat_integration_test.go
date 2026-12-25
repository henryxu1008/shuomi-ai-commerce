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
	testCommerceGoalChat(t, 200_000_000, nil)
}

func TestCommerceGoalInsufficientPoints(t *testing.T) {
	// The fixture's published price and 80 input + 14 output tokens cost
	// exactly 72,424 micropoints. Only the original #1997 owner consumes it.
	testCommerceGoalChat(t, 72_424, goalNegativeFixture.insufficientPoints)
}

func testCommerceGoalChat(t *testing.T, initialFunds int64, check func(goalNegativeFixture, *witnessGoalSecrets)) {
	t.Helper()
	g := newGoalWire(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{commerceTaskFunds: initialFunds, plainReply: true, transport: func(*testing.T, *atomic.Int32) http.RoundTripper { return g }, exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, s *httptest.Server, _ *collection.Service, legacy, plans *atomic.Int32) {
		r := newGoalRouteAccounts(t, f, app)
		exerciseGoalRoutes(t, ctx, f, app, s, g, r, check)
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
	Plain             bool                   `json:"plainReplyAvailable"`
	Offer             *commerceGoalOfferView `json:"commerceGoalOffer"`
	Unavailable       bool                   `json:"commerceGoalUnavailable"`
	NeedsModelRefresh bool                   `json:"commerceGoalNeedsModelRefresh"`
	Messages          []struct {
		ID           string
		Usage        *commerceUsageView `json:"commerceGoalUsage"`
		CommerceGoal *struct {
			Text           string
			OwnPreparation *ownIntakeView
		}
	}
}
