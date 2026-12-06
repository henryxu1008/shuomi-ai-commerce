package einoruntime

import (
	"context"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/stretchr/testify/require"
)

func TestObservedInvalidKeepsBoundedReasonsOnOriginalReadback(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		r, request, model, _, _, _ := readonlyRuntime(t)
		model.observedInvalid = true
		model.observedUnresolved = []string{`own-intake-validation:{"field":"rows[0].stock","code":"stock_evidence"}`}
		if oversized {
			model.observedUnresolved = []string{strings.Repeat("x", agent.MaxModelOutputBytes)}
		}
		record, err := r.Start(context.Background(), request)
		require.NoError(t, err)
		require.Equal(t, agent.StopInvalidOutput, record.State.StopReason)
		if oversized {
			require.Empty(t, record.State.Unresolved)
		} else {
			require.Equal(t, model.observedUnresolved, record.State.Unresolved)
		}
		replay, err := r.Start(context.Background(), request)
		require.NoError(t, err)
		require.Equal(t, record.State.Unresolved, replay.State.Unresolved)
		require.Equal(t, 1, model.calls)
		require.EqualValues(t, 2, record.State.Usage.Tokens)
		require.Nil(t, record.State.DomainProposal)
	}
}

type readonlyValidator struct {
	valid bool
	calls int
}

func (v *readonlyValidator) ValidateDomain(_ context.Context, r agent.Request, _ agent.DomainProposal, _ []agent.Observation) (agent.Validation, error) {
	v.calls++
	return agent.Validation{Valid: v.valid, PolicyVersion: r.PolicyVersion}, nil
}

func readonlyRuntime(t *testing.T) (*Runtime, agent.Request, *fakeModel, *fakeTools, *readonlyValidator, *fakeStore) {
	t.Helper()
	r, request, m, _, store := listingDomainFixture(t, domainProposalFixture())
	cfg := r.config
	cfg.SingleCallReadOnly = true
	cfg.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
	v := &readonlyValidator{valid: true}
	cfg.DomainValidator = v
	r, err := New(cfg)
	require.NoError(t, err)
	request.Limits.ModelCalls = 1
	return r, request, m, cfg.Gateway.(*fakeTools), v, store
}

func TestReadonlySingleCallReadsActualEvidenceBeforeModelAndReplaysOnly(t *testing.T) {
	r, request, model, tools, validator, _ := readonlyRuntime(t)
	record, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, 1, tools.calls)
	require.Equal(t, 1, model.calls)
	require.Equal(t, 1, validator.calls)
	require.Len(t, model.lastInput.History, 1, "fixed pre-read is real Tool evidence, not a paid model decision")
	require.Equal(t, canonicalinspect.Definition().Ref, model.lastInput.History[0].Tool)
	require.Equal(t, commercetool.AuditStatusRecorded, model.lastInput.History[0].AuditStatus)
	require.Empty(t, model.lastInput.History[0].InvocationID)
	require.Equal(t, 1, record.State.Usage.ModelCalls)
	require.Zero(t, record.State.Repairs)
	replay, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, record.State.RunID, replay.State.RunID)
	require.Equal(t, 1, model.calls)
	require.Equal(t, 1, tools.calls)
	_, err = r.Resume(context.Background(), request, record.State.Revision, "try again")
	require.ErrorIs(t, err, agent.ErrInvalid, "readonly analysis has no resume path that can send again")
}

func TestReadonlySingleCallAuditFailurePreventsAnyModelCall(t *testing.T) {
	r, request, model, tools, validator, _ := readonlyRuntime(t)
	tools.auditFail = true
	record, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.StopAudit, record.State.StopReason)
	require.Zero(t, model.calls)
	require.Zero(t, validator.calls)
}

func TestReadonlySingleCallInvalidResultDoesNotRepair(t *testing.T) {
	r, request, model, _, validator, _ := readonlyRuntime(t)
	validator.valid = false
	record, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, 1, model.calls)
	require.Equal(t, 1, validator.calls)
	require.Zero(t, record.State.Repairs)
	require.Equal(t, agent.StopInvalidOutput, record.State.StopReason)
	require.Equal(t, agent.Stopped, record.State.Phase)
}

func TestInvalidCandidateStopsWhenTheRequestDisallowsRepair(t *testing.T) {
	r, request, model, _, _, _, _ := fixture(t, proposal("bad"), proposal("supported title"))
	config := r.config
	config.StopOnInvalidCandidate = func(checked agent.Request) bool {
		return checked.PromptVersion == request.PromptVersion
	}
	r, err := New(config)
	require.NoError(t, err)

	record, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.StopInvalidOutput, record.State.StopReason)
	require.Equal(t, agent.Stopped, record.State.Phase)
	require.Equal(t, 1, model.calls)
	require.Zero(t, record.State.Repairs)
	require.False(t, record.State.Validation.Valid)
}

func TestReadonlySingleCallRejectsExpandedBudgetBeforeClaim(t *testing.T) {
	r, request, model, _, _, store := readonlyRuntime(t)
	request.Limits.ModelCalls = 2
	_, err := r.Start(context.Background(), request)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.False(t, store.exists)
	require.Zero(t, model.calls)
}

func TestPreReadPreservesFeedbackAndOriginalRun(t *testing.T) {
	r, request, model, tools, _, _, _ := fixture(t,
		agent.Action{Kind: "interrupt", Unresolved: []string{"need user input"}}, proposal("supported title"))
	config := r.config
	config.PreReadTools = []commercetool.ToolRef{canonicalinspect.Definition().Ref}
	r, err := New(config)
	require.NoError(t, err)
	paused, err := r.Start(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, agent.Interrupted, paused.State.Phase)
	require.Equal(t, 1, model.calls)
	require.Equal(t, 1, tools.calls)
	require.Len(t, model.lastInput.History, 1)
	require.Equal(t, canonicalinspect.Definition().Ref, model.lastInput.History[0].Tool)
	resumed, err := r.Resume(context.Background(), request, paused.State.Revision, "user clarification")
	require.NoError(t, err)
	require.Equal(t, paused.State.RunID, resumed.State.RunID)
	require.Equal(t, paused.State.Deadline, resumed.State.Deadline)
	require.Equal(t, agent.HumanReviewRequired, resumed.State.Phase)
	require.Equal(t, "user clarification", model.lastFeedback)
	require.Equal(t, 1, tools.calls)
	require.Equal(t, 2, model.calls)
}
