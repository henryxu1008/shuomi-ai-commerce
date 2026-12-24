package httpapi

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/stretchr/testify/require"
)

func TestResearchChoiceRequiresCurrentStoreRead(t *testing.T) {
	var checked []string
	_, err := researchChoiceReadPermissions(context.Background(), func(ctx context.Context, p string) (context.Context, error) {
		checked = append(checked, p)
		if p == authz.PermissionWorkbenchStoreRead {
			return nil, aiworkbench.ErrNotFound
		}
		return ctx, nil
	})
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	require.Equal(t, []string{authz.PermissionWorkbenchCollectionRead, authz.PermissionWorkbenchStoreRead}, checked)
}
