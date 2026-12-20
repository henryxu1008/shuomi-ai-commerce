package einomodel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlainStreamPreviewDoesNotExposeStructureOrHalfUnicode(t *testing.T) {
	for _, x := range []struct{ raw, text string }{
		{`{"answer":"早\uD83D`, "早"},
		{`{"answer":"早\uD83D\uDE03\n好","listingRequest":true`, "早😃\n好"},
		{`{"answer":"literal \"x\"`, `literal "x"`},
		{`{"listingRequest":true,"answer":"later"`, ""},
		{`{"answer":"safe\u0000`, "safe"},
	} {
		require.Equal(t, x.text, plainStreamAnswerPrefix([]byte(x.raw)))
	}
}

func TestPlainProviderStreamShowsEarlyAndUsesTerminalUsage(t *testing.T) {
	model := "stream-fixture"
	first := plainTestChunk(model, `[{"index":0,"delta":{"role":"assistant","content":"{\"answer\":\"早"},"finish_reason":null}]`, "null")
	second := plainTestChunk(model, `[{"index":0,"delta":{"content":"安\",\"listingRequest\":false,\"revisionHint\":\"none\"}"},"finish_reason":null}]`, "null")
	finish := plainTestChunk(model, `[{"index":0,"delta":{},"finish_reason":"stop"}]`, "null")
	usage := plainTestChunk(model, "[]", `{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17,"prompt_tokens_details":{"cached_tokens":1}}`)
	reader, writer := io.Pipe()
	defer reader.Close()
	seen := make(chan string, 2)
	done := make(chan []byte, 1)
	fail := make(chan error, 1)
	go func() {
		result, err := readPlainProviderStream(t.Context(), reader, model, 4096, func(_ context.Context, part string) { seen <- part })
		done <- result
		fail <- err
	}()
	_, err := io.WriteString(writer, first)
	require.NoError(t, err)
	require.Equal(t, "早", <-seen)
	select {
	case <-done:
		t.Fatal("final returned before terminal frame")
	default:
	}
	_, err = io.WriteString(writer, second+finish+usage+"data: [DONE]\n\n")
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	raw := <-done
	require.NoError(t, <-fail)
	require.Equal(t, "安", <-seen)
	require.Contains(t, string(raw), "listingRequest")
	tokens, err := ObserveOfficialOpenAITextUsage(raw)
	require.NoError(t, err)
	require.EqualValues(t, 17, tokens.InputText+tokens.OutputText)
	require.EqualValues(t, 1, tokens.CachedInputText)
}

func TestPlainStreamPreviewLimitDoesNotTruncateFinalAnswer(t *testing.T) {
	const model = "stream-fixture"
	answer := strings.Repeat("字", plainBrowserPreviewBytes/3+50)
	content := `{"answer":"` + answer + `","listingRequest":false,"revisionHint":"none"}`
	wire := plainTestChunk(model, fmt.Sprintf(`[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":"stop"}]`, content), "null") +
		plainTestChunk(model, "[]", `{"prompt_tokens":10,"completion_tokens":2800,"total_tokens":2810,"prompt_tokens_details":{"cached_tokens":0}}`) + "data: [DONE]\n\n"
	var preview strings.Builder
	raw, err := readPlainProviderStream(t.Context(), strings.NewReader(wire), model, 16384, func(_ context.Context, part string) { preview.WriteString(part) })
	require.NoError(t, err)
	var result struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct{ Content string }
		}
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	require.Len(t, result.Choices, 1)
	require.Equal(t, "stop", result.Choices[0].Finish)
	require.Equal(t, content, result.Choices[0].Message.Content)
	require.Positive(t, preview.Len())
	require.LessOrEqual(t, preview.Len(), plainBrowserPreviewBytes)
	require.True(t, strings.HasPrefix(answer, preview.String()))
	_, err = readPlainProviderStream(t.Context(), strings.NewReader(wire), model, int64(len(raw)-1), nil)
	require.ErrorIs(t, err, ErrOutcomeUnknown)
}

func TestPlainStreamWithoutCorrelatedFinalUsageIsNotComplete(t *testing.T) {
	valid := plainTestChunk("stream-fixture", `[{"index":0,"delta":{"role":"assistant","content":"{\"answer\":\"片段"},"finish_reason":null}]`, "null")
	for _, input := range []string{valid, valid + "data: [DONE]\n\n", valid + plainTestChunk("different-model", "[]", `{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17}`)} {
		_, err := readPlainProviderStream(t.Context(), strings.NewReader(input), "stream-fixture", 4096, nil)
		require.ErrorIs(t, err, ErrOutcomeUnknown)
	}
}

func plainTestChunk(model, choices, usage string) string {
	return fmt.Sprintf("data: {\"id\":\"chatcmpl-fixture\",\"object\":\"chat.completion.chunk\",\"model\":%q,\"created\":1,\"choices\":%s,\"usage\":%s}\n\n", model, choices, usage)
}
