package einomodel

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

type mixedUsage struct {
	parallelAdmissionLedger
	settled sync.Map
}

func (m *mixedUsage) SettleAIInvocationUsage(_ context.Context, _, _, id string, tokens int64, _ time.Time) error {
	m.settled.Store(id, tokens)
	return nil
}

func TestInFlightChatKeepsItsWriterWhenSkillStarts(t *testing.T) {
	for _, size := range []int{2, 3} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
			require.NoError(t, err)
			pool, err := db.DB()
			require.NoError(t, err)
			defer pool.Close()
			pool.SetMaxOpenConns(size)
			require.NoError(t, store.AutoMigrateInvocationLedger(db))
			ledger := store.NewGormInvocationRecorder(db)
			usage := &mixedUsage{}
			ledger.SetUsageSettler(usage)

			plainSent, skillReady, plainFinished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			ready := sync.OnceFunc(func() { close(skillReady) })
			finish := sync.OnceFunc(func() { close(plainFinished) })
			var sends atomic.Int32
			server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, req *http.Request) {
				wait := skillReady
				if sends.Add(1) == 1 {
					close(plainSent)
				} else {
					ready()
					wait = plainFinished
				}
				select {
				case <-wait:
				case <-req.Context().Done():
					return
				}
				fmt.Fprint(w, `{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"synthetic-model","choices":[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0}}}`)
			}))
			defer server.Close()
			defer finish()
			defer ready()
			profile := testTextProfile(server.URL)
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "fixture"}, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
			run := func(id string, op aicapability.Operation) <-chan error {
				input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "user", MemberID: "member",
					Operation: op, InvocationID: id, System: "system", Prompt: "prompt", Profile: profile}
				quote, err := aicapability.QuoteText(input)
				require.NoError(t, err)
				done := make(chan error, 1)
				go func() {
					ctx := t.Context()
					var gate func(context.Context) (func(), error)
					if id == "skill" {
						defer ready()
						ctx = WithSkillFence(ctx)
						gate = func(ctx context.Context) (func(), error) {
							// Hold a permit slot with no database table locks.
							tx := db.WithContext(ctx).Begin()
							return func() { _ = tx.Rollback().Error }, tx.Error
						}
					}
					_, err := executor.GenerateWithGate(ctx, input, quote, nil, gate)
					done <- err
				}()
				return done
			}
			plain := run("plain", aicapability.OperationAIWorkbenchChatPlan)
			select {
			case <-plainSent:
			case err := <-plain:
				t.Fatalf("missing first dispatch: %v", err)
			}
			skill := run("skill", aicapability.OperationAIWorkbenchSkillAuthoring)
			plainErr := <-plain
			finish()
			skillErr := <-skill
			require.NoError(t, plainErr)
			fact, err := ledger.ReadModelInvocation(t.Context(), "org", "plain")
			require.NoError(t, err)
			require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
			tokens, ok := usage.settled.Load("plain")
			require.True(t, ok)
			require.EqualValues(t, 15, tokens)
			if size == 2 {
				require.ErrorIs(t, skillErr, ErrNoDispatchReleased)
				require.EqualValues(t, 1, sends.Load())
			} else {
				require.NoError(t, skillErr)
				require.EqualValues(t, 2, sends.Load())
			}
			require.Zero(t, pool.Stats().InUse)
		})
	}
}
