package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestSharedVisionPointBudgetStillUsesWalletAndMember(t *testing.T) {
	for _, tc := range []struct {
		shared                bool
		points, ceiling, want int64
	}{
		{true, 10, 0, 10}, {true, 0, 0, 0}, {true, 10, 6, 6}, {true, 10, 11, 10}, {true, 10, -1, 0}, {false, 10, 0, 0}, {false, 10, 6, 6},
	} {
		require.Equal(t, tc.want, chatImagePointBudget(tc.shared, tc.points, tc.ceiling))
	}
}

func TestSharedVisionIntakeRequiresImageBeforeFreezing(t *testing.T) {
	p := ai.ModelProfile{AdapterPolicyVersion: ai.SharedProductVisionPolicy}
	empty := ownIntakeTransient{}
	err := empty.checkVisionMedia(p)
	require.ErrorIs(t, err, errIntakeImageRequired)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	writeProductAgentError(c, err)
	require.Equal(t, http.StatusConflict, rec.Code)
	require.JSONEq(t, `{"code":"OWN_INTAKE_IMAGE_REQUIRED"}`, rec.Body.String())
	require.NoError(t, empty.checkVisionMedia(ai.ModelProfile{AdapterPolicyVersion: ai.SingleImageMiniAdapterPolicy}))
	withImage := ownIntakeTransient{image: &ai.SingleImageInput{Width: 2, Height: 2}}
	require.NoError(t, withImage.checkVisionMedia(p))
}
