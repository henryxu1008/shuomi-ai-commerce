package routeconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlatformTextModelEditsPreserveUnrelatedReferences(t *testing.T) {
	const connection = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
	release := PlatformChannel{ConnectionID: connection}
	require.NoError(t, release.SetTextModel(PlatformTextModelInput{Model: "gpt-6.2-sol", PriceID: "first", Organizations: []string{"a"}}, "revision-a"))
	first := release.TextModels[0]
	require.Len(t, first.Reference(connection).ID, 49)
	require.Equal(t, connection, PlatformConnection(first.Reference(connection).ID))
	require.NoError(t, release.SetTextModel(PlatformTextModelInput{Model: "gpt-6.1-sol", PriceID: "second", Organizations: []string{"b"}}, "revision-b"))
	second := release.TextModels[1]
	require.NotEqual(t, first.Reference(connection), second.Reference(connection))
	require.Equal(t, first, release.TextModels[0])
	require.True(t, release.Allows("a", first.Reference(connection)))
	require.False(t, release.Allows("a", second.Reference(connection)))
	require.False(t, release.Allows("b", first.Reference(connection)))
	require.False(t, release.Allows("a", release.Reference()))
	require.NoError(t, release.SetTextModel(PlatformTextModelInput{Model: "gpt-6.1-sol", PriceID: "second"}, "revision-c"))
	require.Equal(t, first, release.TextModels[0])
	require.Equal(t, second.Reference(connection), release.TextModels[1].Reference(connection))
	require.NotEqual(t, second.PublicationVersion, release.TextModels[1].PublicationVersion)
	require.False(t, release.Allows("b", second.Reference(connection)))
	require.NoError(t, release.Validate(connection))
}

func TestPlatformTextModelReferenceRejectsShortDecodedUUID(t *testing.T) {
	const connection = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
	release := PlatformChannel{ConnectionID: connection}
	require.NoError(t, release.SetTextModel(PlatformTextModelInput{Model: "gpt-6.2-sol"}, "a"))
	actual := release.TextModels[0].Reference(connection)
	_, model, _ := strings.Cut(actual.ID, ".")
	require.Empty(t, PlatformConnection("pmt-"+strings.Repeat("\n", 22)+"."+model))
}
