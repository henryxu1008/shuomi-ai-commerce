package main

import (
	"context"
	"errors"
	"math"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	invocations "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	runs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	"github.com/jackc/pgx/v5"
	strict "sigs.k8s.io/json"
)

// The old exact retained proof still applies to every residual unresolved row.
// The additional identities come only from the same read-only owner snapshot,
// never a configuration list or change to a model/settlement fact.
func checkModelInvocations(ctx context.Context, tx pgx.Tx, database, legacyDigest string) error {
	if err := requireVisible(ctx, tx, "SELECT NOT row_security_active('public.ai_invocations')", "model invocation"); err != nil {
		return err
	}
	proven := []string{}
	residual := func() (bool, error) {
		var count int64
		if tx.QueryRow(ctx, `SELECT count(*) FROM public.ai_invocations WHERE (outcome='dispatched' OR settlement_due_at IS NOT NULL) AND NOT (invocation_id=ANY($1::text[]))`, proven).Scan(&count) != nil {
			return false, errors.New("model invocation guard unavailable")
		}
		if count == 0 {
			return true, nil
		}
		if legacyDigest == "" {
			return false, nil
		}
		var preserved bool
		if tx.QueryRow(ctx, retainedInvocationsQuery, legacyDigest, database, proven).Scan(&preserved) != nil {
			return false, errors.New("model invocation guard unavailable")
		}
		return preserved, nil
	}
	// Preserve the ordinary idle case and the originally approved three rows
	// without needing the additional Run proof on installations that have none.
	if ok, err := residual(); err != nil || ok {
		return err
	}
	var visible bool
	if tx.QueryRow(ctx, `SELECT current_database()=$1 AND current_user='product_agent_runtime' AND current_setting('transaction_read_only')='on' AND current_setting('transaction_isolation')='repeatable read' AND NOT pg_is_in_recovery() AND current_schema()='public' AND count(*)=3 AND bool_and(c.relkind='r' AND NOT c.relrowsecurity AND has_table_privilege(current_user,c.oid,'SELECT')) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ('ai_invocations','product_agent_runs','product_agent_tool_calls')`, database).Scan(&visible) != nil || !visible {
		return errors.New("model invocation and stopped Run guard visibility unavailable")
	}
	rows, err := tx.Query(ctx, retainedCommerceUnknownCandidates)
	if err != nil {
		return errors.New("model invocation guard unavailable")
	}
	seen := map[string]bool{}
	for rows.Next() {
		var f ai.InvocationRecord
		var r runs.RetainedMessageGoalRun
		var grant string
		var priorRaw []byte
		var priorCount int
		if err := rows.Scan(&f.InvocationID, &f.AgentRunID, &f.TenantID, &f.UserID, &f.MemberID, &f.TraceID, &f.InputHash, &f.Operation, &f.Capability, &f.BillingMode, &f.Outcome, &f.ProviderID, &f.ModelID, &f.RoutingKey, &f.CredentialReference, &f.PolicyVersion, &f.ConfigurationVersion, &f.PromptKey, &f.PromptVersion, &f.MaximumPromptTokens, &f.MaximumCompletionTokens, &f.StartedAt, &f.FinishedAt, &grant, &r.RunID, &r.Org, &r.Actor, &r.ContextKind, &r.ContextID, &r.RequestKey, &r.Fingerprint, &r.Revision, &r.Phase, &r.Payload, &priorCount, &priorRaw); err != nil {
			rows.Close()
			return errors.New("model invocation guard unavailable")
		}
		if seen[f.InvocationID] {
			rows.Close()
			return errors.New("model invocation guard unavailable")
		}
		seen[f.InvocationID] = true
		if validRetainedUnknown(f, grant, r, priorCount, priorRaw) {
			proven = append(proven, f.InvocationID)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return errors.New("model invocation guard unavailable")
	}
	rows.Close()
	if ok, err := residual(); err != nil || ok {
		return err
	}
	return errors.New("model invocation has unfinished work")
}

type settledPriorModel struct {
	ID, Billable                 string
	Prompt, Completion, Total    int64
	PromptLimit, CompletionLimit int64
}

func validRetainedUnknown(f ai.InvocationRecord, grant string, r runs.RetainedMessageGoalRun, priorCount int, priorRaw []byte) bool {
	if f.Outcome != ai.InvocationDispatched || !agent.ValidID(f.InvocationID) || !agent.ValidID(f.TenantID) || !agent.ValidID(f.UserID) || !agent.ValidID(f.MemberID) || !sha256Hex.MatchString(f.InputHash) || f.AgentRunID != r.RunID || f.TenantID != r.Org || f.UserID != r.Actor || !invocations.RetainsOwnedCommerceInvocation(f, grant) ||
		f.MaximumPromptTokens <= 0 || f.MaximumCompletionTokens <= 0 || f.MaximumPromptTokens > math.MaxInt64-f.MaximumCompletionTokens || priorCount < 0 || priorCount >= 8 || len(priorRaw) > 64<<10 {
		return false
	}
	// Each existing commerce owner allows at most eight rounds. A bounded
	// projection of every preceding round must prove known, usage-only text.
	var prior []settledPriorModel
	errs, err := strict.UnmarshalStrict(priorRaw, &prior)
	if err != nil || len(errs) > 0 || len(prior) != priorCount {
		return false
	}
	known := map[string]int64{}
	for _, p := range prior {
		var u ai.BillableModelUsage
		errs, err := strict.UnmarshalStrict([]byte(p.Billable), &u)
		if err != nil || len(errs) > 0 || u.Validate() != nil || u.MappingVersion != f.PolicyVersion || u.InputImage != 0 || u.OutputImage != 0 || u.OutputImageItems != 0 ||
			u.InputText != p.Prompt || u.OutputText != p.Completion || p.Total != u.InputText+u.OutputText || p.Total <= 0 || u.InputText > p.PromptLimit || u.OutputText > p.CompletionLimit || !agent.ValidID(p.ID) || p.ID == f.InvocationID {
			return false
		}
		if _, dup := known[p.ID]; dup {
			return false
		}
		known[p.ID] = p.Total
	}
	promptVersion := "commerce-chat-v1"
	if f.PromptKey == ai.CommerceDecisionSchemaV2 {
		promptVersion = "commerce-chat-v2"
	}
	return r.RetainsUnknownInvocation(f.MemberID, f.TraceID, f.InvocationID, promptVersion, f.StartedAt, f.MaximumPromptTokens+f.MaximumCompletionTokens, known)
}

// Only an immutable usage-only Commerce Goal dispatch with no evidence of
// settlement, provider acknowledgement or business effects is a candidate.
// No age or synthetic finished_at timestamp establishes inactivity. The native
// claim has the Go zero finished_at; a valid diagnostic timestamp may exist.
const retainedCommerceUnknownCandidates = `SELECT a.invocation_id,a.agent_run_id,a.tenant_id,a.user_id,a.member_id,a.trace_id,a.input_hash,a.operation,a.capability,a.billing_mode,a.outcome,a.provider_id,a.model_id,a.routing_key,a.credential_reference,a.policy_version,a.configuration_version,a.prompt_key,a.prompt_version,a.maximum_prompt_tokens,a.maximum_completion_tokens,a.started_at,a.finished_at,a.official_tariff_json,
 r.run_id,r.org,r.actor,r.context_kind,r.context_id,r.request_key,r.fingerprint,r.revision,r.phase,r.payload,earlier.n,earlier.known
 FROM public.ai_invocations a
 JOIN public.product_agent_runs r ON r.run_id=a.agent_run_id AND r.org=a.tenant_id AND r.actor=a.user_id
 CROSS JOIN LATERAL (
   SELECT count(*) AS n,COALESCE(jsonb_agg(jsonb_build_object('ID',p.invocation_id,'Billable',p.billable_usage_json,'Prompt',p.prompt_tokens,'Completion',p.completion_tokens,'Total',p.total_tokens,'PromptLimit',p.maximum_prompt_tokens,'CompletionLimit',p.maximum_completion_tokens)) FILTER (WHERE (
      p.tenant_id=a.tenant_id AND p.user_id=a.user_id AND p.member_id=a.member_id AND p.trace_id=a.trace_id AND p.business_task_id='' AND p.parent_invocation_id=''
      AND p.operation=a.operation AND p.capability=a.capability AND p.billing_mode=a.billing_mode AND p.provider_id=a.provider_id AND p.model_id=a.model_id AND p.routing_key=a.routing_key AND p.credential_reference=a.credential_reference AND p.policy_version=a.policy_version AND p.configuration_version=a.configuration_version AND p.prompt_key=a.prompt_key AND p.prompt_version=a.prompt_version AND p.official_tariff_json=a.official_tariff_json
      AND p.outcome IN ('succeeded','usage_observed_failed') AND p.usage_known AND NOT p.estimated_cost_known AND p.estimated_cost_micros=0 AND p.currency='' AND p.image_count=0
      AND p.settlement_due_at IS NULL AND p.shared_usage_observed_at IS NULL AND COALESCE(p.shared_dispatch_account,'')='' AND p.provider_rejection_proof_json IS NULL
      AND p.maximum_prompt_tokens>0 AND p.maximum_completion_tokens>0 AND p.input_hash ~ '^[0-9a-f]{64}$' AND p.output_hash ~ '^[0-9a-f]{64}$' AND p.upstream_job_id=''
      AND p.attempt=1 AND p.fallback_index=0 AND p.started_at<=p.finished_at AND p.finished_at<=a.started_at
      AND octet_length(p.billable_usage_json)<=8192
   ) IS TRUE),'[]'::jsonb) AS known
   FROM (SELECT * FROM public.ai_invocations p WHERE p.agent_run_id=a.agent_run_id AND p.invocation_id<>a.invocation_id LIMIT 8) p
 ) earlier
 WHERE a.outcome='dispatched' AND a.operation='commerce.goal.decision' AND a.capability='aiworkbench.chat_planning' AND a.billing_mode='usage_only'
   AND a.parent_invocation_id='' AND a.business_task_id='' AND a.usage_known=false AND a.estimated_cost_known=false AND a.estimated_cost_micros=0 AND a.currency='' AND a.image_count=0
   AND a.prompt_tokens=0 AND a.completion_tokens=0 AND a.total_tokens=0 AND a.billable_usage_json='null' AND a.provider_rejection_proof_json IS NULL
   AND a.provider_request_id='' AND a.upstream_job_id='' AND a.output_hash='' AND a.settlement_due_at IS NULL AND a.shared_usage_observed_at IS NULL AND COALESCE(a.shared_dispatch_account,'')=''
   AND a.attempt=1 AND a.fallback_index=0 AND a.started_at> TIMESTAMPTZ '0001-01-01 00:00:00+00' AND a.started_at<=now()
   AND (a.finished_at=TIMESTAMPTZ '0001-01-01 00:00:00+00' OR a.finished_at>=a.started_at AND a.finished_at<=now())
   AND r.phase='stopped' AND r.context_kind='conversation-message-goal-v1' AND octet_length(r.payload)<=2097152 AND octet_length(a.official_tariff_json)<=8192
   AND NOT EXISTS (SELECT 1 FROM public.product_agent_tool_calls t WHERE t.run_id=r.run_id)`
