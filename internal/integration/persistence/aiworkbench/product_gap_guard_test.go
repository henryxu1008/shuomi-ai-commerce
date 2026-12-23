package aiworkbenchpersistence

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"testing"
)

// The old byte-for-byte wire digest is still used by unmarked messages; the
// opt-in cannot claim an ordinary optimization receipt (or the reverse).
func TestMissingFieldBindsMessageFingerprint(t *testing.T) {
	in := aiworkbench.MessageInput{Content: "Localize", TaskSelection: &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "current-pub"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}}
	old := messageFingerprint("conversation", in)
	require.Equal(t, "d034f715f401089f760b245255e78377d26931bf9e13ba08fa9c58f7fbaf2506", old)
	in.CompleteMissing = true
	require.True(t, validMessage(in))
	require.NotEqual(t, old, messageFingerprint("conversation", in))
	withoutGoal := messageFingerprint("conversation", in)
	legacyScope := digest(in.WorkScope())
	require.Empty(t, in.WorkScope().ListingGoalMessageID)
	in.ListingGoalMessageID = "693a8306-f4af-4ee9-a386-4d7193ea540d"
	require.True(t, validMessage(in))
	require.Equal(t, in.ListingGoalMessageID, in.WorkScope().ListingGoalMessageID)
	require.NotEqual(t, withoutGoal, messageFingerprint("conversation", in))
	require.NotEqual(t, legacyScope, digest(in.WorkScope()))
	in.CompleteMissing = false
	require.False(t, validMessage(in), "a parent without an explicit missing-field request is not a valid command")
}
