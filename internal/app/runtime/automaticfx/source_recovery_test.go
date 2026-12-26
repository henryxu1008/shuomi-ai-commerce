package automaticfxruntime

import (
	"context"
	"errors"
	"testing"
	"time"

	fx "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/automaticfx"
	"github.com/stretchr/testify/require"
	servicepb "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"google.golang.org/grpc"
)

func TestSourceFailureRecoverySignal(t *testing.T) {
	for _, test := range []struct {
		name            string
		status          string
		stop            bool
		delay, mismatch time.Duration
		want            int
	}{
		{"original failure", "SOURCE_UNAVAILABLE", false, 15 * time.Minute, 0, 1},
		{"early", "SOURCE_UNAVAILABLE", false, 14 * time.Minute, 0, 0},
		{"wrong failure", "SOURCE_UNAVAILABLE", false, time.Hour, -time.Hour, 0},
		{"stop", "SOURCE_UNAVAILABLE", true, time.Hour, 0, 0},
		{"publication not ready", "NOT_READY", false, time.Hour, 0, 0},
		{"already published", "PUBLISHED", false, time.Hour, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
			env.SetStartTime(start)
			calls := 0
			env.RegisterActivityWithOptions(func(context.Context) (fx.Observation, error) {
				calls++
				return fx.Observation{}, errors.New("source unavailable again")
			}, activity.RegisterOptions{Name: FetchActivity})
			send := func() { env.SignalWorkflow(sourceRecoverySignal, start.Add(test.mismatch)) }
			env.RegisterDelayedCallback(send, test.delay)
			// Late duplicates must not cause a second fetch even after a new failure.
			if test.want > 0 {
				env.RegisterDelayedCallback(send, test.delay+time.Hour)
			}
			env.RegisterDelayedCallback(env.CancelWorkflow, test.delay+2*time.Hour)
			env.ExecuteWorkflow(CoordinatorWorkflow, CoordinatorState{Status: test.status, StatusAt: start, StopRequested: test.stop})
			require.Equal(t, test.want, calls)
		})
	}
}

type recoveryService struct {
	servicepb.WorkflowServiceClient
	active bool
}

func (s recoveryService) DescribeSchedule(context.Context, *servicepb.DescribeScheduleRequest, ...grpc.CallOption) (*servicepb.DescribeScheduleResponse, error) {
	plan := preparedFixture()
	if s.active {
		plan.State.Paused = false
		plan.State.Notes = "explicit verified initial activation"
	}
	return &servicepb.DescribeScheduleResponse{Schedule: plan}, nil
}

type recoveryClient struct {
	client.Client
	t            *testing.T
	state        StatusSnapshot
	active       bool
	sends, reads int
}

func (s *recoveryClient) WorkflowService() servicepb.WorkflowServiceClient {
	return recoveryService{active: s.active}
}
func (s *recoveryClient) DescribeWorkflowExecution(ctx context.Context, w, r string) (*servicepb.DescribeWorkflowExecutionResponse, error) {
	return (&stoppedQuery{}).DescribeWorkflowExecution(ctx, w, r)
}

type recoveryValue struct{ state StatusSnapshot }

func (v recoveryValue) HasValue() bool           { return true }
func (v recoveryValue) Get(to interface{}) error { *to.(*StatusSnapshot) = v.state; return nil }
func (s *recoveryClient) QueryWorkflowWithOptions(_ context.Context, q *client.QueryWorkflowWithOptionsRequest) (*client.QueryWorkflowWithOptionsResponse, error) {
	s.reads++
	require.Equal(s.t, "fixture", q.RunID)
	return &client.QueryWorkflowWithOptionsResponse{QueryResult: recoveryValue{s.state}}, nil
}
func (s *recoveryClient) SignalWorkflow(_ context.Context, w, r, sig string, v interface{}) error {
	require.Equal(s.t, CoordinatorID, w)
	require.Equal(s.t, "fixture", r)
	require.Equal(s.t, sourceRecoverySignal, sig)
	require.Equal(s.t, s.state.CheckedAt, v)
	s.sends++
	return errors.New("ambiguous signal")
}
func TestControlRecoversOnlyConfirmedActiveFailure(t *testing.T) {
	s := &recoveryClient{t: t, state: StatusSnapshot{State: "SOURCE_UNAVAILABLE", CheckedAt: time.Now().Add(-time.Hour)}}
	c := Control{Client: s, Namespace: "default"}
	c.recoverSource(t.Context())
	require.Zero(t, s.sends)
	s.active = true
	c.recoverSource(t.Context())
	require.Equal(t, 1, s.sends)
	c.recoverSource(t.Context())
	require.Equal(t, 2, s.sends)
	require.Equal(t, 3, s.reads)
	s.state.State = "UNKNOWN"
	c.recoverSource(t.Context())
	s.state.State = "SOURCE_UNAVAILABLE"
	s.state.StopRequested = true
	c.recoverSource(t.Context())
	require.Equal(t, 2, s.sends)
}
