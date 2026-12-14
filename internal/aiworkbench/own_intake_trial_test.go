package aiworkbench

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOwnIntakeTrialRequiresExactActiveSendApproval(t *testing.T) {
	now := time.Now()
	org, actor, member := "org", "actor", "member"
	scope := Scope{OrganizationID: org, ActorID: actor}
	conversation, message := uuid.NewString(), uuid.NewString()
	hash := strings.Repeat("a", 64)
	trial := OwnIntakeTrial{Organization: org}
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, hash, ""))
	trial.Send = &OwnIntakeTrialSend{Actor: actor, Member: member, Conversation: conversation, Message: message, MaterialHash: hash, ExpiresAt: now.Add(time.Minute)}
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, hash, ""))
	trial.Send.Protocol = OwnProposalV2
	trial.Send.AnalysisHash = OwnAnalysisHash(hash)
	require.True(t, trial.AllowsSend(now, scope, member, conversation, message, hash, ""))
	previous := uuid.NewString()
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, hash, previous))
	trial.Send.Previous = previous
	require.True(t, trial.AllowsSend(now, scope, member, conversation, message, hash, previous))
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, hash, uuid.NewString()))
	retry := OwnAnalysis{Protocol: OwnProposalV2, Material: hash, Previous: previous, ManualRetry: true, Confirmed: true}
	oldHash := OwnAnalysisHash(hash)
	require.False(t, trial.AllowsAnalysis(now, scope, member, conversation, message, retry))
	trial.Send.RetryOf = oldHash
	trial.Send.AnalysisHash = OwnManualRetryHash(oldHash)
	require.True(t, trial.AllowsAnalysis(now, scope, member, conversation, message, retry))
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, hash, previous))
	require.False(t, trial.AllowsAnalysis(trial.Send.ExpiresAt, scope, member, conversation, message, retry))
	require.False(t, trial.AllowsAnalysis(now, scope, member, conversation, uuid.NewString(), retry))
	got, err := ParseOwnAnalysis(retry.Receipt(), trial.Send.AnalysisHash)
	require.NoError(t, err)
	require.Equal(t, &retry, got)
	retry.Run, retry.Invocation = "original-run", "original-invocation"
	_, err = ParseOwnAnalysis(retry.Receipt(), trial.Send.AnalysisHash)
	require.Error(t, err)
	retry.Previous, retry.Run, retry.Invocation = "", "", ""
	require.False(t, trial.AllowsAnalysis(now, scope, member, conversation, message, retry))
	trial.Send.RetryOf, trial.Send.AnalysisHash = "", oldHash
	trial.Send.Previous = ""
	require.False(t, trial.AllowsSend(trial.Send.ExpiresAt, scope, member, conversation, message, hash, ""))
	require.False(t, trial.AllowsSend(now, Scope{OrganizationID: "other", ActorID: actor}, member, conversation, message, hash, ""))
	require.False(t, trial.AllowsSend(now, Scope{OrganizationID: org, ActorID: "other"}, member, conversation, message, hash, ""))
	require.False(t, trial.AllowsSend(now, scope, "other", conversation, message, hash, ""))
	require.False(t, trial.AllowsSend(now, scope, member, uuid.NewString(), message, hash, ""))
	require.False(t, trial.AllowsSend(now, scope, member, conversation, uuid.NewString(), hash, ""))
	require.False(t, trial.AllowsSend(now, scope, member, conversation, message, strings.Repeat("b", 64), ""))
}
