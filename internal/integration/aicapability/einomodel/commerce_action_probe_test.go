package einomodel

import (
	"encoding/json"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCommerceProtocolProbeExactVersions(t *testing.T) {
	old, ok := NewOwnedCommerceActionTestWire(credential.OfficialOpenAIBaseURL, "fixture-model", "fixture-model-2026-01-01")
	require.True(t, ok)
	current, ok := NewOwnedCommerceProtocolTestWire(credential.OfficialOpenAIBaseURL, "fixture-model", "fixture-model-2026-01-01", ai.CommerceActionTestAbilityV2)
	require.True(t, ok)
	require.NotEqual(t, old.Digest(), current.Digest())
	for _, w := range []PlatformTestWire{old, current} {
		protocol, _ := ai.CommerceProtocolForAbility(w.wire.ability)
		var count, create map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(w.wire.countBody, &count))
		require.NoError(t, json.Unmarshal(w.wire.body, &create))
		require.JSONEq(t, protocol.Format, string(count["text"]))
		for k, v := range count {
			require.JSONEq(t, string(v), string(create[k]))
		}
	}
	require.True(t, exactCommerceActionTestReply(commerceActionTestExpected, ai.CommerceActionTestAbility))
	require.True(t, exactCommerceActionTestReply(commercePrepareTestExpected, ai.CommerceActionTestAbilityV2))
	const unpublishedSingle = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture bin","description":"","brand":null,"attributes":[],"variant":null,"questions":[]}}}`
	require.False(t, exactCommerceActionTestReply(unpublishedSingle, ai.CommerceActionTestAbilityV2))
	require.LessOrEqual(t, len(current.wire.body), 8192)
	require.EqualValues(t, ai.CommerceActionTestOutput, current.wire.output)

	require.False(t, exactCommerceActionTestReply(commerceActionTestExpected, ai.CommerceActionTestAbilityV2))
	require.False(t, exactCommerceActionTestReply(commercePrepareTestExpected, ai.CommerceActionTestAbility))
}
