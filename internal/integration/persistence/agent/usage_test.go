package agentpersistence

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

func TestVisitMessageGoalRunsUsesOneScopedRead(t *testing.T) {
	db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: ":memory:"}, &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, db.AutoMigrate(&runRow{}))
	var ids []string
	scope := initialRecord().State.Scope
	for _, change := range []string{"first", "other-member", "other-user", "other-org", "bad-message", "bad-envelope", "corrupt", "second"} {
		r := initialRecord()
		s := &r.State
		s.RunID = change
		s.Request.Binding, err = agent.NewMessageGoalBinding(uuid.NewString(), uuid.NewString(), "member", "")
		require.NoError(t, err)
		s.Request.Key = s.Request.Binding.ContextID
		switch change {
		case "other-member":
			s.Request.Binding.MessageGoal.MemberID = "other"
		case "other-user":
			s.Scope.ActorID = "other"
		case "other-org":
			s.Scope.OrganizationID = "other"
		case "bad-message":
			s.Request.Key = uuid.NewString()
		}
		row, e := encode(r)
		require.NoError(t, e)
		if change == "bad-envelope" {
			row.Fingerprint = strings.Repeat("b", 64)
		}
		if change == "corrupt" {
			row.Payload = []byte("invalid")
		}
		require.NoError(t, db.Create(&row).Error)
		ids = append(ids, s.RunID)
	}
	count := 0
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register("count", func(*gorm.DB) { count++ }))
	var got []string
	visit := func(r agent.Record) { got = append(got, r.State.RunID) }
	reader := &Store{db: db}
	require.NoError(t, reader.VisitMessageGoalRuns(context.Background(), scope, "member", ids, visit))
	require.ElementsMatch(t, []string{"first", "second"}, got)
	require.Equal(t, 1, count)
	require.Error(t, reader.VisitMessageGoalRuns(context.Background(), scope, "member", make([]string, 51), visit))
}
