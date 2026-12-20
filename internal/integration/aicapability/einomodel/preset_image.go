package einomodel

import (
	"context"
	"errors"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/presetimage"
	"net/http"
	"time"
)

type presetImageWire struct {
	request presetimage.Request
	model   string
}

func NewPresetImageProbe(p ai.PresetImage, base string) (PlatformTestWire, bool) {
	profile, ok := providerpreset.PlatformTextService(p.Provider)
	if !ok || base != profile.BaseURL() {
		return PlatformTestWire{}, false
	}
	prompt, reference := "Draw a blue circle on a white background.", ""
	if p.Ability == "editing" {
		prompt, reference = "Change the red square to blue.", probeSquare()
	}
	request, ok := presetimage.Build(p, prompt, reference)
	if !ok {
		return PlatformTestWire{}, false
	}
	w := OpenAITextProbeWire{digest: request.Digest(), model: p.Model, ability: p.Ability, fixedVersion: ai.TextTestVersion}
	return PlatformTestWire{wire: w, image: &presetImageWire{request, p.Model}}, true
}
func (w presetImageWire) send(ctx context.Context, key string, expires time.Time, gate func(context.Context) bool, tr http.RoundTripper) OpenAITextProbeObservation {
	if gate == nil || tr == nil {
		return OpenAITextProbeObservation{}
	}
	allowed := func(ctx context.Context) bool {
		return time.Now().Before(expires) && gate(ctx) && time.Now().Before(expires)
	}
	res := presetimage.Send(ctx, w.request, key, allowed, GuardImageAddress(tr))
	out := OpenAITextProbeObservation{Sent: res.Sent, Status: res.Status, Passed: res.Valid, ResponseStatus: res.ResponseStatus}
	if out.Status == "probe_usage_unverified" && out.ResponseStatus == 0 {
		out.Status = "probe_unknown"
	}
	if res.ID != "" {
		out.RequestHash = wireSHA([]byte(res.ID))
	}
	if res.Valid {
		out.ResponseModel = w.model
	}
	if res.Usage.Complete {
		u := res.Usage
		in, output := u.TokenTotals()
		out.Usage = ObservedUsage{Known: true, PromptTokens: int(in), CompletionTokens: int(output), TotalTokens: int(in + output), BillableUsage: &u}
	}
	return out
}

// A rejected dial is the only transport error that proves no request was sent.
type imageAddressGuard struct{ inner http.RoundTripper }

func GuardImageAddress(tr http.RoundTripper) http.RoundTripper { return imageAddressGuard{tr} }
func (a imageAddressGuard) RoundTrip(r *http.Request) (*http.Response, error) {
	if a.inner == nil {
		return nil, presetimage.ErrUnsent
	}
	resp, err := a.inner.RoundTrip(r)
	if errors.Is(err, errRegisteredAddressBlocked) {
		return nil, presetimage.ErrUnsent
	}
	return resp, err
}

type ownedImageHTTP struct {
	inner  http.RoundTripper
	pinned bool
}

func NewOwnedImageTransport(pins map[string]string) http.RoundTripper {
	return ownedImageHTTP{NewPlatformPresetTransport(pins), ValidPlatformPresetPins(pins) && pins["grsaiapi.com"] != ""}
}
func (o ownedImageHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	if !o.pinned || r == nil || r.URL == nil || r.Method != "POST" || r.URL.String() != "https://grsaiapi.com/v1/api/generate" {
		return nil, errRegisteredAddressBlocked
	}
	return o.inner.RoundTrip(r)
}
