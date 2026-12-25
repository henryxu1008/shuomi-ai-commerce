//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestRetainedCommerceUnknownStartupGuardPostgres(t *testing.T) {
	ctx, db := openStartupGuardPostgres(t)
	_, err := db.Exec(ctx, `CREATE ROLE product_agent_runtime;
    CREATE TABLE public.ai_invocations (
      invocation_id text PRIMARY KEY, agent_run_id text DEFAULT '', tenant_id text DEFAULT '', user_id text DEFAULT '', member_id text DEFAULT '', trace_id text DEFAULT '', input_hash text DEFAULT '',
      operation text DEFAULT '', capability text DEFAULT '', billing_mode text DEFAULT '', outcome text DEFAULT '', provider_id text DEFAULT '', model_id text DEFAULT '', routing_key text DEFAULT '', credential_reference text DEFAULT '', policy_version text DEFAULT '', configuration_version text DEFAULT '', prompt_key text DEFAULT '', prompt_version text DEFAULT '', maximum_prompt_tokens bigint DEFAULT 0, maximum_completion_tokens bigint DEFAULT 0,
      started_at timestamptz, finished_at timestamptz DEFAULT TIMESTAMPTZ '0001-01-01 00:00:00+00', official_tariff_json text DEFAULT 'null', parent_invocation_id text DEFAULT '', business_task_id text DEFAULT '', usage_known boolean DEFAULT false, estimated_cost_known boolean DEFAULT false, estimated_cost_micros bigint DEFAULT 0, currency text DEFAULT '', image_count int DEFAULT 0, prompt_tokens int DEFAULT 0, completion_tokens int DEFAULT 0, total_tokens int DEFAULT 0, billable_usage_json text DEFAULT 'null', output_hash text DEFAULT '', provider_request_id text DEFAULT '', upstream_job_id text DEFAULT '', settlement_due_at timestamptz, shared_usage_observed_at timestamptz, shared_dispatch_account text, provider_rejection_proof_json text, attempt int DEFAULT 1, fallback_index int DEFAULT 0, error_code text DEFAULT ''
    ); CREATE TABLE public.product_agent_runs (run_id text PRIMARY KEY,org text,actor text,context_kind text,context_id text,request_key text,fingerprint text,revision bigint,phase text,payload bytea);
    CREATE TABLE public.product_agent_tool_calls (run_id text,call_id text);
    GRANT SELECT ON public.ai_invocations,public.product_agent_runs,public.product_agent_tool_calls TO product_agent_runtime;`)
	require.NoError(t, err)
	raw, err := json.Marshal(struct {
		Version string                  `json:"version"`
		Tariff  ai.OfficialModelTariff  `json:"tariff"`
		Budget  ai.InvocationTaskBudget `json:"budget"`
	}{"commerce-goal-budget-v1", ai.OfficialModelTariff{}, ai.InvocationTaskBudget{Qualification: strings.Repeat("a", 64)}})
	require.NoError(t, err)
	grant := string(raw)
	routing := ai.ScopedCommandID("um-commerce-", "fixture", "org", "binding", "model")
	protocol, ok := ai.CommerceProtocolForSchema(ai.CommerceDecisionSchemaV2)
	require.True(t, ok)
	hash := strings.Repeat("a", 64)
	addLegacy := func() string {
		_, e := db.Exec(ctx, `INSERT INTO ai_invocations(invocation_id,billing_mode,operation,outcome,started_at) VALUES ('old-one','usage_only','aiworkbench_chat_plan','dispatched',now()-interval '2 hour'),('old-two','usage_only','aiworkbench_chat_plan','dispatched',now()-interval '2 hour');
        INSERT INTO ai_invocations(invocation_id,billing_mode,operation,capability,provider_id,outcome,started_at,shared_dispatch_account,provider_request_id,error_code,official_tariff_json) VALUES ('old-probe','platform_verification','platform.model.verification','platform.model.verification','openai','dispatched',now()-interval '2 hour','old-account','old-request','probe_usage_unverified','{"probe":{"sent":true,"passed":false,"textTest":{"expires":"2000-01-01T00:00:00Z"}}}');`)
		require.NoError(t, e)
		var digest string
		require.NoError(t, db.QueryRow(ctx, `SELECT encode(sha256(convert_to(string_agg(encode(sha256(convert_to(to_jsonb(a)::text,'UTF8')),'hex'),'' ORDER BY invocation_id),'UTF8')),'hex') FROM ai_invocations a`).Scan(&digest))
		return digest
	}
	type fixture struct {
		id, run string
		record  agent.Record
	}
	addUnknown := func(prior bool) fixture {
		started := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
		run := uuid.NewString()
		bind, e := agent.NewMessageGoalBinding(uuid.NewString(), uuid.NewString(), "member", "")
		require.NoError(t, e)
		step, modelCalls, tokens := 1, 1, int64(120)
		history := []agent.Observation{}
		if prior {
			step, modelCalls, tokens = 3, 2, 140
			id := agent.StepCallID(run, 1)
			history = append(history, agent.Observation{Step: 1, CallID: id, InvocationID: id, ObservedUsage: &agent.ObservedUsage{Known: true, Tokens: 20, UsageOnly: true}})
		}
		pending := agent.StepCallID(run, step)
		history = append(history, agent.Observation{Step: step, CallID: pending, InvocationID: pending})
		req := agent.Request{Key: bind.ContextID, Binding: bind, GoalSummary: "fixture question", RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: "commerce-goal-v1", PromptVersion: "commerce-chat-v2", Limits: agent.Limits{Steps: 12, ModelCalls: 4, Tokens: 1000, CostMicros: 100, Currency: "USD", Runtime: 2 * time.Minute}}
		rec := agent.Record{State: agent.State{RunID: run, Scope: agent.Scope{OrganizationID: "org", ActorID: "actor"}, Request: req, Fingerprint: hash, Revision: 2, Phase: agent.Stopped, StopReason: agent.StopModelUnknown, StartedAt: started.Add(-time.Second), Deadline: started.Add(time.Minute), HumanReviewRequired: true, Usage: agent.Usage{Steps: step, ModelCalls: modelCalls, Tokens: tokens}, History: history, PendingInvocationID: pending}}
		encoded, e := json.Marshal(rec)
		require.NoError(t, e)
		_, e = db.Exec(ctx, `INSERT INTO product_agent_runs VALUES($1,'org','actor',$2,$3,$3,$4,2,'stopped',$5)`, run, bind.ContextKind, bind.ContextID, hash, encoded)
		require.NoError(t, e)
		insert := func(id string, started time.Time) {
			_, e := db.Exec(ctx, `INSERT INTO ai_invocations (invocation_id,agent_run_id,tenant_id,user_id,member_id,input_hash,operation,capability,billing_mode,outcome,provider_id,model_id,routing_key,credential_reference,policy_version,configuration_version,prompt_key,prompt_version,maximum_prompt_tokens,maximum_completion_tokens,started_at,official_tariff_json) VALUES($1,$2,'org','actor','member',$3,'commerce.goal.decision','aiworkbench.chat_planning','usage_only','dispatched','openai','fixture-model',$4,'credential','openai-text-v1','configuration',$5,$6,100,20,$7,$8)`, id, run, hash, routing, protocol.Schema, protocol.Prompt, started, grant)
			require.NoError(t, e)
		}
		if prior {
			id := history[0].CallID
			insert(id, started.Add(-2*time.Second))
			u, e := json.Marshal(ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 12, OutputText: 8})
			require.NoError(t, e)
			_, e = db.Exec(ctx, `UPDATE ai_invocations SET outcome='succeeded',usage_known=true,prompt_tokens=12,completion_tokens=8,total_tokens=20,billable_usage_json=$2,output_hash=$3,finished_at=$4 WHERE invocation_id=$1`, id, string(u), hash, started.Add(-time.Second))
			require.NoError(t, e)
		}
		insert(pending, started)
		return fixture{pending, run, rec}
	}
	updateRecord := func(f fixture) {
		raw, e := json.Marshal(f.record)
		require.NoError(t, e)
		_, e = db.Exec(ctx, `UPDATE product_agent_runs SET payload=$2 WHERE run_id=$1`, f.run, raw)
		require.NoError(t, e)
	}
	check := func(digest string, want bool) {
		tx, e := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
		require.NoError(t, e)
		defer tx.Rollback(ctx)
		_, e = tx.Exec(ctx, "SET LOCAL ROLE product_agent_runtime")
		require.NoError(t, e)
		e = checkModelInvocations(ctx, tx, "retained_fixture", digest)
		if want {
			require.NoError(t, e)
		} else {
			require.Error(t, e)
		}
	}
	for _, tc := range []struct {
		name                   string
		legacy, prior, unknown bool
		change                 func(f fixture)
		want                   bool
	}{
		{name: "idle", want: true}, {name: "legacy unchanged", legacy: true, want: true}, {name: "new unknown without legacy", unknown: true, want: true},
		{name: "legacy plus multiple unrelated legitimate stopped unknowns", legacy: true, unknown: true, change: func(f fixture) { addUnknown(true) }, want: true},
		{name: "prior separately settled model observation", legacy: true, unknown: true, prior: true, want: true},
		{name: "legacy digest altered", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET input_hash='altered' WHERE invocation_id='old-one'`)
			require.NoError(t, e)
		}},
		{name: "new pending settlement", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET settlement_due_at=now() WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown wrong member", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET member_id='wrong' WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown wrong organization", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET tenant_id='wrong' WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown wrong actor", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET user_id='wrong' WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown missing run", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `DELETE FROM product_agent_runs WHERE run_id=$1`, f.run)
			require.NoError(t, e)
		}},
		{name: "new unknown active phase", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE product_agent_runs SET phase='running' WHERE run_id=$1`, f.run)
			require.NoError(t, e)
		}},
		{name: "new unknown wrong payload phase", legacy: true, unknown: true, change: func(f fixture) { f.record.State.Phase = agent.Running; updateRecord(f) }},
		{name: "new unknown incorrect pending", legacy: true, unknown: true, change: func(f fixture) { f.record.State.PendingInvocationID = "other"; updateRecord(f) }},
		{name: "new unknown wrong request policy", legacy: true, unknown: true, change: func(f fixture) { f.record.State.Request.PolicyVersion = "unrecognized"; updateRecord(f) }},
		{name: "new unknown mismatched request protocol", legacy: true, unknown: true, change: func(f fixture) { f.record.State.Request.PromptVersion = "commerce-chat-v1"; updateRecord(f) }},
		{name: "new unknown wrong reserve", legacy: true, unknown: true, change: func(f fixture) { f.record.State.Usage.Tokens++; updateRecord(f) }},
		{name: "new unknown last observation has usage", legacy: true, unknown: true, change: func(f fixture) {
			f.record.State.History[0].ObservedUsage = &agent.ObservedUsage{Known: true, UsageOnly: true, Tokens: 1}
			updateRecord(f)
		}},
		{name: "new unknown resumable checkpoint", legacy: true, unknown: true, change: func(f fixture) { f.record.Checkpoint = []byte("resume"); updateRecord(f) }},
		{name: "new unknown tool record", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `INSERT INTO product_agent_tool_calls VALUES($1,'unverified')`, f.run)
			require.NoError(t, e)
		}},
		{name: "new unknown wrong fingerprint", legacy: true, unknown: true, change: func(f fixture) { f.record.State.Fingerprint = strings.Repeat("b", 64); updateRecord(f) }},
		{name: "new unknown fictitious usage", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET usage_known=true,total_tokens=1 WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown malformed grant", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET official_tariff_json='{}' WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown unexpected provider receipt", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET provider_request_id='unexpected' WHERE invocation_id=$1`, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown other unresolved on same run", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `INSERT INTO ai_invocations(invocation_id,agent_run_id,billing_mode,outcome) VALUES('conflicting',$1,'usage_only','dispatched')`, f.run)
			require.NoError(t, e)
		}},
		{name: "new unknown prior ledger disagrees", legacy: true, unknown: true, prior: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `UPDATE ai_invocations SET total_tokens=21 WHERE agent_run_id=$1 AND invocation_id<>$2`, f.run, f.id)
			require.NoError(t, e)
		}},
		{name: "new unknown missing usage visibility", legacy: true, unknown: true, change: func(f fixture) {
			_, e := db.Exec(ctx, `ALTER TABLE product_agent_tool_calls ENABLE ROW LEVEL SECURITY`)
			require.NoError(t, e)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, e := db.Exec(ctx, `ALTER TABLE product_agent_tool_calls DISABLE ROW LEVEL SECURITY; TRUNCATE ai_invocations,product_agent_runs,product_agent_tool_calls`)
			require.NoError(t, e)
			digest := ""
			if tc.legacy {
				digest = addLegacy()
			}
			var f fixture
			if tc.unknown {
				f = addUnknown(tc.prior)
			}
			if tc.change != nil {
				tc.change(f)
			}
			var before string
			require.NoError(t, db.QueryRow(ctx, `SELECT encode(sha256(convert_to(jsonb_build_array((SELECT jsonb_agg(to_jsonb(a) ORDER BY invocation_id) FROM ai_invocations a),(SELECT jsonb_agg(to_jsonb(r) ORDER BY run_id) FROM product_agent_runs r),(SELECT jsonb_agg(to_jsonb(t) ORDER BY run_id,call_id) FROM product_agent_tool_calls t))::text,'UTF8')),'hex')`).Scan(&before))
			check(digest, tc.want)
			var after string
			require.NoError(t, db.QueryRow(ctx, `SELECT encode(sha256(convert_to(jsonb_build_array((SELECT jsonb_agg(to_jsonb(a) ORDER BY invocation_id) FROM ai_invocations a),(SELECT jsonb_agg(to_jsonb(r) ORDER BY run_id) FROM product_agent_runs r),(SELECT jsonb_agg(to_jsonb(t) ORDER BY run_id,call_id) FROM product_agent_tool_calls t))::text,'UTF8')),'hex')`).Scan(&after))
			require.Equal(t, before, after, fmt.Sprintf("guard must not mutate any invocation or run (%s)", tc.name))
		})
	}
}
