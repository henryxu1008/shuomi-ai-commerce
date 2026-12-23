//go:build integration

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
)

type archiveOnObserved struct {
	CommerceGoalDisclosure
	archive   func()
	triggered bool
}

func (g *archiveOnObserved) AuthorizeCommerceGoalDisclosure(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding, h []agent.Observation) error {
	if !g.triggered && hasGoalReads(h) {
		g.triggered = true
		g.archive()
	}
	return g.CommerceGoalDisclosure.AuthorizeCommerceGoalDisclosure(ctx, id, p, b, h)
}
func (n goalNegativeFixture) sourceArchived(archive func()) {
	t := n.t
	t.Helper()
	keyBase, key, body := n.scope()
	before := n.balance()
	n.g.serve(func(i int, w http.ResponseWriter, b []byte) { chooseFromLocalObservation(t, w, i, b) })
	old := n.app.commerceGoals.models.disclosure
	gate := &archiveOnObserved{CommerceGoalDisclosure: old, archive: archive}
	n.app.commerceGoals.models.disclosure = gate
	defer func() { n.app.commerceGoals.models.disclosure = old }()
	ack := n.send(keyBase, key, body)
	require.True(t, gate.triggered, "original discover observation arrived before the owner archived its source")
	require.NotEqual(t, "COMPLETE", ack.State)
	require.Equal(t, 1, n.g.count(), "the second round cannot disclose the archived observation")
	_, facts, u := n.truth(ack.UserMessageID)
	require.NotEmpty(t, facts)
	require.Equal(t, 1, u.KnownRounds-u.NotSentRounds)
	require.Equal(t, before, n.balance())
	_, v := n.read(keyBase)
	for _, x := range v.Messages {
		require.Nil(t, x.CommerceGoal)
	}
	require.Equal(t, 1, n.g.count())
}

// This test-only paid-account risk publication is confined to one synthetic
// credential; no production grant is implied. It never changes a balance.
// Uncertainty is held against the account even across different task keys.
type loopbackAccountGrant struct {
	mu         sync.Mutex
	records    *led.GormInvocationRecorder
	connection string
	previous   struct {
		id          agent.ExecutionIdentity
		run, invoke string
	}
}

func (g *loopbackAccountGrant) AllowCommerceGoalRoute(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) error {
	if ctx.Err() != nil || g.connection != p.Model.ConnectionID || id.OrganizationID != "B" {
		return errors.New("synthetic account not in published scope")
	}
	return nil
}
func (g *loopbackAccountGrant) AdmitCommerceGoalSend(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, run, invoke string) (func(), error) {
	if err := g.AllowCommerceGoalRoute(ctx, id, p); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	prev := g.previous
	if prev.invoke != "" {
		rows, err := g.records.ReadCommerceGoalInvocations(ctx, prev.id.OrganizationID, prev.id.ActorID, prev.id.MemberID, prev.run)
		if err != nil {
			return nil, err
		}
		terminal := false
		for _, f := range rows {
			if f.InvocationID == prev.invoke {
				terminal = f.NotSent() || (f.Outcome != ai.InvocationDispatched && f.UsageKnown && f.BillableUsage != nil)
			}
		}
		if !terminal || invoke == prev.invoke {
			return nil, errors.New("synthetic shared account unresolved")
		}
	}
	g.previous.id, g.previous.run, g.previous.invoke = id, run, invoke
	return func() {}, nil
}
