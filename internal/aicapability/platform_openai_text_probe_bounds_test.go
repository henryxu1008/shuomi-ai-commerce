package aicapability

import (
	"testing"
	"time"
)

func TestOpenAIProbePriceCanOnlyNarrowReviewedWindow(t *testing.T) {
	start := time.Unix(1_700_000_000, 0).UTC()
	reviewed := OpenAITextProbePrice{
		Reference: "synthetic-proof", Version: "v1", Model: "fixture-probe-output-A", ServiceTier: "default",
		Source: "https://developers.openai.com/api/docs/pricing", ValidFrom: start, ValidUntil: start.Add(24 * time.Hour),
		InputUSDMicros: 1_000_000, OutputUSDMicros: 2_000_000,
	}
	p := reviewed
	p.ValidFrom, p.ValidUntil = start.Add(time.Hour), start.Add(2*time.Hour)
	if !reviewed.MatchesReviewed(reviewed) || !p.MatchesReviewed(reviewed) || reviewed.MatchesReviewed(p) {
		t.Fatal("only a non-empty subwindow may be selected")
	}
	for name, edit := range map[string]func(*OpenAITextProbePrice){
		"input":    func(p *OpenAITextProbePrice) { p.InputUSDMicros = 1 },
		"output":   func(p *OpenAITextProbePrice) { p.OutputUSDMicros = 1 },
		"source":   func(p *OpenAITextProbePrice) { p.Source = "https://developers.openai.com/api/docs/models/" + p.Model },
		"evidence": func(p *OpenAITextProbePrice) { p.Reference = "another-proof" },
		"version":  func(p *OpenAITextProbePrice) { p.Version = "v2" },
		"model":    func(p *OpenAITextProbePrice) { p.Model = "other-model" },
	} {
		altered := p
		edit(&altered)
		if !altered.Valid() || altered.MatchesReviewed(reviewed) {
			t.Errorf("structurally valid changed %s must not inherit approval", name)
		}
	}
}
