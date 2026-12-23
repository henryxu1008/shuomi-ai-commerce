package research

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGoalEvidenceExactHistoryWithoutPromotingArchivedOrRemoved(t *testing.T) {
	s, scope, choices, repo, projects, sources := analysisReadFixture()
	c := choices[0]
	ctx := context.Background()
	v, e := s.ReadGoalEvidence(ctx, scope, analysisProjectID, c)
	require.NoError(t, e)
	require.True(t, v.Current)
	require.Equal(t, "amazon_data", v.SourceKind)
	future := c
	future.ExpectedRevision++
	_, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, future)
	require.ErrorIs(t, e, ErrConflict)
	current := repo.rows[c.CandidateID]
	current.Revision++
	repo.rows[current.ID] = current
	v, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, c)
	require.NoError(t, e)
	require.False(t, v.Current)
	changed := c
	changed.Selection.Version++
	_, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, changed)
	require.ErrorIs(t, e, ErrConflict)
	wrong := scope
	wrong.MemberID = "other"
	_, e = s.ReadGoalEvidence(ctx, wrong, analysisProjectID, c)
	require.Error(t, e)
	projects.archived = true
	_, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, c)
	require.ErrorIs(t, e, ErrArchived)
	projects.archived = false
	sources.deny = c.Selection.ItemID
	_, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, c)
	require.ErrorIs(t, e, ErrForbidden)
	sources.deny = ""
	current.Links[0].Removed = true
	repo.rows[current.ID] = current
	_, e = s.ReadGoalEvidence(ctx, scope, analysisProjectID, c)
	require.ErrorIs(t, e, ErrNotFound)
}
