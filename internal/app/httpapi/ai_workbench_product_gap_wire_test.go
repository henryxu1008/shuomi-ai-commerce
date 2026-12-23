package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

func TestMissingFieldWireRequiresTrueAndValidSelection(t *testing.T) {
	const base = `{"content":"Complete description","taskSelection":{"capability":"product.content.localize","subject":{"kind":"own_product","id":"fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a","catalogVersion":"1","publicationId":"p1"},"parameters":{"targetLanguage":"en-US","description":true}}`
	for _, tc := range []struct {
		name, field  string
		valid, optIn bool
	}{
		{"ordinary", "", true, false}, {"opt-in", `,"completeMissing":true`, true, true},
		{"explicit false", `,"completeMissing":false`, false, false}, {"null", `,"completeMissing":null`, false, false},
		{"string", `,"completeMissing":"true"`, false, false}, {"revision", `,"completeMissing":true,"revisionTaskId":"fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a"`, false, false},
		{"goal parent", `,"completeMissing":true,"listingGoalMessageId":"6e9ed85a-db96-4cfe-a8cd-bec4193727b9"`, true, true},
		{"parent without gap opt-in", `,"listingGoalMessageId":"6e9ed85a-db96-4cfe-a8cd-bec4193727b9"`, false, false},
		{"wrong parent", `,"completeMissing":true,"listingGoalMessageId":"not-an-id"`, false, false},
		{"null parent", `,"completeMissing":true,"listingGoalMessageId":null`, false, false},
		{"nested parent denied", `,"completeMissing":true,"parent":{"listingGoalMessageId":"6e9ed85a-db96-4cfe-a8cd-bec4193727b9"}`, false, false},
		{"duplicate opt-in", `,"completeMissing":false,"completeMissing":true`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/messages", strings.NewReader(base+tc.field+"}"))
			c.Request.Header.Set("Content-Type", "application/json")
			var incoming workbenchMessageBody
			err := workbenchJSON(c, &incoming)
			if tc.valid {
				require.NoError(t, err)
				require.Equal(t, tc.optIn, incoming.input().CompleteMissing)
			} else {
				require.ErrorIs(t, err, aiworkbench.ErrInvalid)
			}
		})
	}
}

func TestMissingFieldsNotAdmittedByReservedVerification(t *testing.T) {
	for _, key := range []any{contentVerificationMessageKey{}, confirmedChatVerificationKey{}} {
		p := &workbenchPlanner{}
		_, err := p.Admission(context.WithValue(context.Background(), key, true), aiworkbench.Scope{}, "chat", aiworkbench.MessageInput{CompleteMissing: true, PrepareProductContent: true})
		require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	}
}
