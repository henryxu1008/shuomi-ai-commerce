package presetimage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	strict "sigs.k8s.io/json"
)

var ErrUnsent = errors.New("preset image preflight refused")

// Opaque request built from a verified plan. Callers cannot choose a URL,
// add headers, ask for streams or set a different output count.
type Request struct {
	plan     ai.PresetImage
	endpoint string
	body     []byte
}

func (r Request) Digest() string {
	s := sha256.New()
	s.Write([]byte(r.endpoint))
	s.Write([]byte{0})
	s.Write(r.body)
	return hex.EncodeToString(s.Sum(nil))
}

func Build(p ai.PresetImage, prompt, reference string) (Request, bool) {
	var empty Request
	profile, ok := providerpreset.PlatformTextService(p.Provider)
	if !ok || !p.Valid() || strings.TrimSpace(prompt) == "" || len(prompt) > 4096 || !utf8.ValidString(prompt) || !referenceOK(p.Ability, reference) {
		return empty, false
	}
	var path string
	var body []byte
	switch p.Provider {
	case "google":
		path, body, ok = buildGoogle(p, prompt, reference)
	case "openrouter":
		path, body, ok = buildRouter(p, prompt, reference)
	case "grsai":
		path, body, ok = buildGRSai(p, prompt, reference)
	default:
		path, body, ok = buildDomestic(p, prompt, reference)
	}
	if !ok || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#%") || len(body) == 0 || len(body) > 15<<20 {
		return empty, false
	}
	return Request{p, profile.Origin + path, body}, true
}

func referenceOK(kind, reference string) bool {
	if kind == "generation" {
		return reference == ""
	}
	media, encoded, ok := imageInlineParts(kind, reference)
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(10<<20) {
		return false
	}
	src, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(src) > 10<<20 {
		return false
	}
	content, w, h, err := httpimage.InspectGeneratedArtifact(src)
	if err != nil || content != media || w > 8192 || h > 8192 || w*h > 16<<20 {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(src))
	return err == nil
}

func Send(ctx context.Context, wire Request, key string, gate func(context.Context) bool, tr http.RoundTripper) Result {
	p := wire.plan
	if ctx == nil || key == "" || strings.ContainsAny(key, "\r\n") || gate == nil || tr == nil || !p.Valid() || wire.endpoint == "" {
		return Result{}
	}
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", wire.endpoint, bytes.NewReader(wire.body))
	if err != nil {
		return Result{}
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if p.Provider == "google" {
		req.Header.Set("X-Goog-Api-Key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if ctx.Err() != nil || !gate(ctx) || ctx.Err() != nil {
		return Result{}
	}
	out := Result{Sent: true, Status: "probe_unknown"}
	resp, err := tr.RoundTrip(req)
	if errors.Is(err, ErrUnsent) {
		return Result{}
	}
	if err != nil || resp == nil || resp.Body == nil {
		return out
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	switch status {
	case 401:
		out.Status = "probe_authentication"
	case 403:
		out.Status = "probe_permission"
	case 404:
		out.Status = "probe_model_not_accessible"
	case 400, 422:
		out.Status = "probe_invalid_request"
	case 429:
		out.Status = "probe_rate_limit"
	case 200:
		out.Status = "probe_usage_unverified"
	default:
		if status < 400 || status >= 600 {
			return out
		}
		out.Status = "probe_provider_error"
	}
	mt, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" || len(resp.Header.Values("Content-Type")) != 1 || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return out
	}
	const max = 24 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(raw) > max || !utf8.Valid(raw) {
		return out
	}
	var obj map[string]any
	violations, err := strict.UnmarshalStrict(raw, &obj, strict.DisallowDuplicateFields)
	if err != nil || len(violations) != 0 || obj == nil {
		return out
	}
	var obs Result
	switch p.Provider {
	case "google":
		obs = observeGoogle(p, raw, resp.Header, status == 200)
	case "openrouter":
		obs = observeRouter(p, raw, resp.Header, status == 200)
	case "grsai":
		obs = observeGRSai(p, raw, resp.Header, status == 200)
	default:
		obs = observeDomestic(p, raw, resp.Header, status == 200)
	}
	if _, ok := p.Cost(obs.Usage); !ok {
		return out
	}
	digest := sha256.Sum256(raw)
	out.Digest = hex.EncodeToString(digest[:])
	out.Usage, out.Status = obs.Usage, "probe_reply_unverified"
	if obs.ID != "" && len(obs.ID) <= 192 && !strings.Contains(obs.ID, key) {
		out.ID = obs.ID
	}
	if !obs.Valid || !p.Deliverable(obs.Usage) || status != 200 {
		return out
	}
	data := obs.Image
	if obs.URL != "" {
		if len(data) > 0 || !resultURL(p.Provider, obs.URL) || strings.Contains(obs.URL, key) {
			return out
		}
		client := httpimage.NewPublicImageHTTPClient()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client.Timeout = 25 * time.Second
		data, err = httpimage.Download(ctx, client, obs.URL, 16<<20)
		if err != nil {
			return out
		}
	}
	if len(data) == 0 || len(data) > 16<<20 {
		return out
	}
	mt, w, h, err := httpimage.InspectGeneratedArtifact(data)
	if err != nil || mt != "image/png" && mt != "image/jpeg" || w != 1024 || h != 1024 {
		return out
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return out
	}
	out.Image, out.Valid, out.Status = data, true, ""
	return out
}

func resultURL(provider, raw string) bool {
	if len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() != u.Host || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Path == "" || strings.Contains(u.Path, "..") {
		return false
	}
	switch provider {
	case "zhipu":
		return u.Host == "aigc-files.bigmodel.cn"
	case "grsai":
		return (u.Host == "file1.aitohumanize.com" || u.Host == "file4.aitohumanize.com") && strings.HasPrefix(u.Path, "/file/")
	case "siliconflow":
		return u.Host == "sf-maas-uat-prod.oss-cn-shanghai.aliyuncs.com" || strings.HasSuffix(u.Host, ".siliconflow.cn")
	}
	return false
}
