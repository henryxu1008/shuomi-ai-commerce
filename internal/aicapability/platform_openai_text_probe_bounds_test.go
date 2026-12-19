package aicapability

import (
	"testing"
	"time"
)

func TestFixedMiniPriceSourceAppliesToOnlyTheReviewedSnapshot(t *testing.T) {
	const source = "https://developers.openai.com/api/docs/models/gpt-5.4-mini"
	start := time.Unix(1_700_000_000, 0).UTC()
	p := OpenAITextProbePrice{Reference: "fixture-price", Version: "v1", Model: "gpt-5.4-mini-2026-03-17",
		ServiceTier: "default", Source: source, ValidFrom: start, ValidUntil: start.Add(time.Hour),
		InputUSDMicros: 750_000, OutputUSDMicros: 4_500_000}
	if !p.Valid() {
		t.Fatal("official page listing this exact fixed Mini snapshot was rejected")
	}
	for _, url := range []string{source + "?tier=default", source + "#mini", source + "/", source + "?", source + "#",
		"https://developers.openai.com/api/docs/models/gpt-5.4-%6dini",
		"https://developers.openai.com.invalid/api/docs/models/gpt-5.4-mini"} {
		other := p
		other.Source = url
		if other.Valid() {
			t.Errorf("accepted noncanonical Mini source %q", url)
		}
	}
	for _, model := range []string{"gpt-5.4-mini-2026-03-18", "gpt-5.4-nano-2026-03-17"} {
		other := p
		other.Model = model
		if other.Valid() {
			t.Errorf("wrong snapshot %q accepted", model)
		}
	}
	other := p
	other.Source = "https://developers.openai.com/api/docs/pricing"
	if !other.Valid() || p.MatchesReviewed(other) || other.MatchesReviewed(p) {
		t.Fatal("a source change must not carry over independent approval")
	}
}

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
