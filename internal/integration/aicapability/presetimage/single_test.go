package presetimage

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

type singleTransport func(*http.Request) (*http.Response, error)

func (f singleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSingleDispatchImage(t *testing.T) {
	p := ai.PresetImage{Provider: "zhipu", Model: "glm-image", Ability: "generation", Variant: "bigmodel-image-v1", Rates: ai.OfficialModelRates{OutputImagePerItem: 100000}, Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}}
	if _, ok := Build(p, "draw", "https://localhost:1234/a"); ok {
		t.Fatal("server fetch")
	}
	req, ok := Build(p, "draw", "")
	if !ok {
		t.Fatal("no request")
	}
	n := 0
	tr := singleTransport(func(r *http.Request) (*http.Response, error) {
		n++
		if r.URL.String() != "https://open.bigmodel.cn/api/paas/v4/images/generations" || r.Header.Get("Authorization") != "Bearer placeholder" || r.GetBody != nil {
			t.Fatal("wire")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://localhost:8888/x"}]}`)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})
	out := Send(context.Background(), req, "placeholder", func(context.Context) bool { return false }, tr)
	if n != 0 || out.Sent {
		t.Fatal("revoked")
	}
	out = Send(context.Background(), req, "placeholder", func(context.Context) bool { return true }, tr)
	if n != 1 || out.Valid || !out.Sent || out.URL != "" || out.Usage.OutputImageItems != 1 {
		t.Fatal("invalid delivery must retain billable usage", out)
	}
}
