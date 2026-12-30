//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
)

// The CI service launcher owns a fresh loopback cluster. Do not install over
// existing tables. Use the same JSONB projection and process API as the adapter.
func TestRetainedSnapshotsPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dsn := os.Getenv("TASK_PROCESSOR_TEST_POSTGRES_DSN")
	require.NotEmpty(t, dsn)
	cfg, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", cfg.Host)
	require.Equal(t, "issue688_tests", cfg.Database)
	db, err := pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	defer db.Close(ctx)
	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	var empty bool
	require.NoError(t, tx.QueryRow(ctx, "SELECT NOT EXISTS (SELECT FROM pg_class WHERE relnamespace='public'::regnamespace AND relname LIKE 'ai_route_config_%')").Scan(&empty))
	require.True(t, empty)
	_, err = tx.Exec(ctx, store.SchemaSQL)
	require.NoError(t, err)
	observe := func() sample {
		t.Helper()
		var raw []byte
		require.NoError(t, tx.QueryRow(ctx, query).Scan(&raw))
		require.NotContains(t, string(raw), "private-value")
		var s sample
		require.NoError(t, decode(raw, &s))
		return s
	}
	publish := func(r d.Revision) {
		t.Helper()
		payload, err := json.Marshal(r.Payload)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `INSERT INTO public.ai_route_config_revisions VALUES($1,$2,$3,$4,1,$5,$6,$7,$8,$9,$10,'')`,
			r.ID, r.Scope.OrganizationID, r.Scope.Capability, r.Parent, payload, stamp(r.Payload), r.ActorID, r.PublishedAt, r.Key, r.Fingerprint)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `INSERT INTO public.ai_route_config_current VALUES ($1,$2,$3)
   ON CONFLICT (organization_id,capability) DO UPDATE SET revision_id=excluded.revision_id`, r.Scope.OrganizationID, r.Scope.Capability, r.ID)
		require.NoError(t, err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.ai_route_config_revisions VALUES('manual','org','routing','NONE',1,'{"bindingId":"private-value"}','sum','admin',now(),'key','fp','');
 INSERT INTO public.ai_route_config_current VALUES('org','routing','manual')`)
	require.NoError(t, err)
	base := renewalBase(t, "plain", time.Hour)
	base.ID = "route-" + uuid.NewString()
	base.Parent = d.NoRevision
	base.Key = "manual"
	base.ActorID = "operator"
	base.Fingerprint = stamp("manual")
	publish(base)
	before := first(t, observe())
	var public d.Revision
	pub := publicRow(1, d.NoRevision, "bailian", map[string]d.PublicAbilities{"example": {Vision: true}})
	require.NoError(t, json.Unmarshal(pub.Data, &public))
	public.Fingerprint = pub.Fingerprint
	publish(public)
	prepare := observe()
	mid, err := check(before, prepare)
	require.NoError(t, err)
	// Two models renewed in the same refresh pass during backup. The
	// scheduler then publishes a new weekly FX rate before readback.
	priced := renewalWithID(t, base, 0, nil, "route-"+uuid.NewString(), base.ID)
	priced.Fingerprint = stamp("renew")
	publish(priced)
	draft := renewalWithID(t, priced, 0, nil, "route-"+uuid.NewString(), base.ID)
	draft.Fingerprint = stamp("draft")
	publish(draft)
	backup := observe()
	backed, err := check(mid, backup)
	require.NoError(t, err)
	next := fxNext(t, draft, base.Payload.PlatformPrices.FX[0].EffectiveUntil)
	next.ID = "route-" + uuid.NewString()
	in := refreezeInput(next)
	frozen, err := d.FreezePlatformPrices(in, next.ID, draft.Payload.PlatformPrices, next.PublishedAt)
	require.NoError(t, err)
	next.Payload.PlatformPrices = &frozen
	publish(next)
	current := observe()
	after, err := check(backed, current)
	require.NoError(t, err)
	direct, err := check(before, current)
	require.NoError(t, err)
	require.Equal(t, after, direct)
	_, err = check(after, backup)
	require.Error(t, err)
	data, err := json.Marshal(request{Before: mid, Current: current})
	require.NoError(t, err)
	var output bytes.Buffer
	require.NoError(t, run([]string{"--verify"}, bytes.NewReader(data), &output))
	require.NotContains(t, output.String(), next.Key)
	var read seal
	require.NoError(t, decode(output.Bytes(), &read))
	require.Equal(t, after, read)
	// Rewriting even an intermediate successful publication must fail.
	_, err = tx.Exec(ctx, "SAVEPOINT unchanged")
	require.NoError(t, err)
	_, err = tx.Exec(ctx, "UPDATE public.ai_route_config_revisions SET actor_id='manual' WHERE revision_id=$1", priced.ID)
	require.NoError(t, err)
	_, err = check(mid, observe())
	require.Error(t, err)
	_, err = tx.Exec(ctx, "ROLLBACK TO unchanged")
	require.NoError(t, err)
	for _, change := range []string{
		"UPDATE public.ai_route_config_revisions SET actor_id='other' WHERE capability='routing'",
		"UPDATE public.ai_route_config_revisions SET request_fingerprint='other' WHERE idempotency_key='manual'",
		"UPDATE public.ai_route_config_current SET revision_id=(SELECT revision_id FROM public.ai_route_config_revisions WHERE idempotency_key='manual') WHERE capability='ai.models.official-prices'",
		"INSERT INTO public.ai_route_config_options VALUES ('org','routing','x','manual')",
		"DELETE FROM public.ai_route_config_current WHERE capability LIKE 'ai.models.public-capabilities.%'",
	} {
		_, err = tx.Exec(ctx, "SAVEPOINT prior")
		require.NoError(t, err)
		_, err = tx.Exec(ctx, change)
		require.NoError(t, err)
		_, err = check(after, observe())
		require.Error(t, err)
		_, err = tx.Exec(ctx, "ROLLBACK TO prior")
		require.NoError(t, err)
	}
}
func refreezeInput(r d.Revision) d.PlatformPricesInput {
	p := r.Payload.PlatformPrices
	in := d.PlatformPricesInput{ExpectedRevision: r.Parent, Prices: p.Prices, FX: p.FX}
	for i := range in.Prices {
		in.Prices[i].Version = ""
	}
	for i := range in.FX {
		in.FX[i].Version = ""
	}
	return in
}
