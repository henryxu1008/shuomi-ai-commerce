package einomodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAISolCountProjectionKeepsTheExactFormalInput(t *testing.T) {
	count, err := BuildOpenAISolCountWire()
	require.NoError(t, err)
	create, ok := NewOpenAITextProbeWire(OpenAISolCountModel, 32)
	require.True(t, ok)
	require.Equal(t, create.Digest(), count.CreateSHA)
	require.Equal(t, wireSHA(count.Body), count.CountSHA)
	require.NotEqual(t, count.CreateSHA, count.CountSHA)
	require.Equal(t, "https://api.openai.com/v1/responses/input_tokens", count.Endpoint)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(create.body, &raw))
	for _, key := range []string{"service_tier", "max_output_tokens", "store", "background"} {
		delete(raw, key)
	}
	expected, err := json.Marshal(raw)
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(count.Body))
	again, err := BuildOpenAISolCountWire()
	require.NoError(t, err)
	require.Equal(t, count, again)

	for _, bad := range []string{
		strings.Replace(string(create.body), `"background":false`, `"background":true`, 1),
		strings.Replace(string(create.body), `"default"`, `"priority"`, 1),
		strings.Replace(string(create.body), `"max_output_tokens":32`, `"max_output_tokens":33`, 1),
		`{"model":"gpt-6.2-sol",` + string(create.body[1:]),
		`{"reasoning":{"effort":"low"},` + string(create.body[1:]),
		`{"tools":[{"type":"web_search"}],` + string(create.body[1:]),
		`{"prompt_cache_options":{"ttl":"12h"},` + string(create.body[1:]),
		`{"previous_response_id":"foreign",` + string(create.body[1:]),
	} {
		require.NotEqual(t, string(create.body), bad)
		_, err = projectOpenAISolCountWire([]byte(bad), wireSHA([]byte(bad)))
		require.ErrorIs(t, err, ErrOpenAISolCountWire)
	}
	_, err = projectOpenAISolCountWire(create.body, wireSHA([]byte("misbound")))
	require.ErrorIs(t, err, ErrOpenAISolCountWire)
}

func TestReadOpenAISolCountIsStrictAndBounded(t *testing.T) {
	n, err := ReadOpenAISolCount([]byte(`{"object":"response.input_tokens","input_tokens":128}`))
	require.NoError(t, err)
	require.EqualValues(t, 128, n)
	n, err = ReadOpenAISolCount([]byte(`{"object":"response.input_tokens","input_tokens":129}`))
	require.ErrorIs(t, err, ErrOpenAISolCountLimit)
	require.Zero(t, n)
	for _, raw := range []string{
		"", `{"object":"response.input_tokens"}`, `{"object":"response","input_tokens":128}`,
		`{"object":"response.input_tokens","input_tokens":1,"input_tokens":2}`, `{"object":"response.input_tokens","input_tokens":-1}`,
		`{"object":"response.input_tokens","input_tokens":0}`, `{"object":"response.input_tokens","input_tokens":1.5}`,
		`{"object":"response.input_tokens","input_tokens":1,"approved":true}`, `{"object":"response.input_tokens","input_tokens":128} {}`,
	} {
		_, err := ReadOpenAISolCount([]byte(raw))
		require.ErrorIs(t, err, ErrOpenAISolCountWire, raw)
	}
}
