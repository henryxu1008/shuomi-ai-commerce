package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"

	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestNativeContentDoesNotDefaultToTitle(t *testing.T) {
	a := &productAgentApplication{
		config: ProductAgentDependencies{AllowedOrganizationIDs: []string{"org"}, PlatformChannels: &qualified.PlatformChannels{
			IsolatedPlatformTextTitle: &qualified.IsolatedPlatformTextTitle{},
		}},
		nativeWorkbenchTitle: new(einoruntime.Runtime),
	}
	require.True(t, a.nativeContentMethod("org", reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}).available(a))
	for _, selection := range []reviewproposal.ContentSelection{
		{}, {TargetLanguage: "en-US", SEOKeywords: true}, {TargetLanguage: "en-US", Title: true, SellingPoints: true},
	} {
		require.False(t, a.nativeContentMethod("org", selection).available(a), "%+v", selection)
	}
}

// Select a method before checking its current model readiness, never instead
// of validating its original source, scope, history and explicit field count.
func TestChatContentMethodAdmission(t *testing.T) {
	general := &aiworkbench.FrozenScope{Scope: aiworkbench.BusinessScope{Kind: "general"}}
	formal := &productAgentApplication{config: ProductAgentDependencies{
		AllowedOrganizationIDs: []string{"org"}, platformTextDescription: true, platformTextSellingPoints: true,
		PlatformChannels: &qualified.PlatformChannels{IsolatedPlatformTextTitle: &qualified.IsolatedPlatformTextTitle{}},
	}}
	isolated := &productAgentApplication{config: ProductAgentDependencies{
		nativeTitle: &isolatedNativeContentConfig{}, nativeDescription: &isolatedNativeContentConfig{}, nativeSellingPoints: &isolatedNativeContentConfig{},
	}}
	title := reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	desc := reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	points := reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}
	message := func(kind string, selection reviewproposal.ContentSelection) aiworkbench.MessageInput {
		return aiworkbench.MessageInput{TaskSelection: &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{
			Kind: kind, ID: "19c72c82-7eee-4300-9982-0c1f65eecaea", CatalogVersion: "1", PublicationID: "pub",
		}, Capability: aiworkbench.ContentTaskKind, Parameters: selection}}
	}
	for _, tc := range []struct {
		name  string
		input aiworkbench.MessageInput
	}{
		{"acquired title", message("acquisition", title)}, {"own description", message("own_product", desc)}, {"own selling points", message("own_product", points)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.input
			if in.TaskSelection.Parameters.SellingPoints {
				n := 3
				in.RequestedSellingPointsCount = &n
			}
			for _, a := range []*productAgentApplication{formal, isolated} {
				m := a.chatContentMethod("org", general, in.WorkScope())
				require.Equal(t, a == formal, m.formal)
				ok, err := m.admit(in, general)
				require.NoError(t, err)
				require.True(t, ok)
			}
			// An unqualified runtime is not a reason to charge the old planner.
			require.False(t, formal.nativeContentMethod("org", in.TaskSelection.Parameters).available(formal))
		})
	}
	noCount := message("own_product", points)
	legacy := formal.chatContentMethod("org", general, noCount.WorkScope())
	require.True(t, legacy.formal)
	ok, err := legacy.admit(noCount, general)
	require.False(t, ok)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	ok, err = isolated.chatContentMethod("org", general, noCount.WorkScope()).admit(noCount, general)
	require.False(t, ok)
	require.NoError(t, err)
	history := message("own_product", desc)
	history.RecentProductHistory = &aiworkbench.ProductHistoryRange{Start: 2, End: 4}
	_, err = formal.chatContentMethod("org", general, history.WorkScope()).admit(history, general)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	_, err = isolated.chatContentMethod("org", general, history.WorkScope()).admit(history, general)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	for _, in := range []aiworkbench.MessageInput{
		message("own_product", title), message("acquisition", desc), message("acquisition", points),
		message("acquisition", reviewproposal.ContentSelection{Title: true, TargetLanguage: "fr-FR"}),
		message("own_product", reviewproposal.ContentSelection{Title: true, Description: true, TargetLanguage: "en-US"}),
	} {
		m := formal.chatContentMethod("org", general, in.WorkScope())
		require.False(t, m.formal)
		require.Nil(t, m.isolated)
	}
	for _, excluded := range []*aiworkbench.FrozenScope{nil, {Scope: aiworkbench.BusinessScope{Kind: "project"}},
		{Scope: aiworkbench.BusinessScope{Kind: "general", TrialQuoteOnly: true}},
		{Scope: general.Scope, StoreChoice: &aiworkbench.StoreChoiceScope{Kind: "selected"}}} {
		require.False(t, formal.chatContentMethod("org", excluded, noCount.WorkScope()).formal)
	}
	require.False(t, formal.chatContentMethod("other", general, noCount.WorkScope()).formal)
}
