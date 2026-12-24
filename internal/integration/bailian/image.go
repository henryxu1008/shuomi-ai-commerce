// Package bailian implements the admitted synchronous Qwen image route only.
// Product prompts, downloads, accounting and recovery retain their existing owners.
package bailian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	strictjson "sigs.k8s.io/json"
)

const Model = "qwen-image-3.0"
const ModelPro = "qwen-image-3.0-pro"
const Protocol = "dashscope-image-sync-v1"
const imagePath = "/api/v1/services/aigc/multimodal-generation/generation"

var workspaceHost = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}\.cn-beijing\.maas\.aliyuncs\.com$`)

// Preserve a proven no-send through the product image capability boundary.
// A transport error never carries this marker.
type abilityPreflightError struct{}

func (abilityPreflightError) Error() string          { return "Bailian image grant changed before dispatch" }
func (abilityPreflightError) NoExternalEffect() bool { return true }

var ErrAbilityChanged = abilityPreflightError{}
var errInput = errors.New("Bailian image input or route unavailable")
var errUnknown = errors.New("Bailian image outcome unknown")

type Config struct {
	BaseURL, APIKey, CredentialReference, ConfigurationVersion, Model string
	Timeout                                                           time.Duration
	HTTPClient                                                        *http.Client // Explicit in-process test transports; production uses net/http.
	Diagnose                                                          func(Diagnostic)
}
type Observation struct {
	RequestID, ResultURL, ResultDigest string
	BillableUsage                      aicapability.BillableModelUsage
}
type Observer func(context.Context, Observation) error
type Client struct {
	cfg       Config
	endpoint  string
	http      *http.Client
	observe   Observer
	ability   string
	authorize func(context.Context) bool
}

// Endpoint validates a Beijing route; caller-controlled compatible URLs are not guessed.
func Endpoint(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u == nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" || (u.Port() != "" && u.Port() != "443") {
		return "", errInput
	}
	host := u.Hostname()
	if host != "dashscope.aliyuncs.com" && !workspaceHost.MatchString(host) {
		return "", errInput
	}
	switch u.Path {
	case "", "/", "/api/v1", "/api/v1/", imagePath:
	default:
		return "", errInput
	}
	u.Path = imagePath
	return u.String(), nil
}

func NewClient(cfg Config, observe Observer) (*Client, error) {
	if !SupportsModel(cfg.Model) {
		return nil, errInput
	}
	return newClient(cfg, observe)
}

// NewAbilityClient is restricted to a verified synchronous one-image route.
// It cannot substitute another operation or the original fixed-model protocol.
func NewAbilityClient(cfg Config, ability string, authorize func(context.Context) bool, observe Observer) (*Client, error) {
	if (ability != "generation" && ability != "editing") || authorize == nil || !aicapability.ValidRegisteredPlatformTextModel(cfg.Model) {
		return nil, errInput
	}
	c, err := newClient(cfg, observe)
	if err != nil {
		return nil, err
	}
	c.ability, c.authorize = ability, authorize
	return c, nil
}

func newClient(cfg Config, observe Observer) (*Client, error) {
	endpoint, err := Endpoint(cfg.BaseURL)
	if err != nil || observe == nil || strings.TrimSpace(cfg.APIKey) == "" || cfg.Timeout <= 0 || cfg.Timeout > 5*time.Minute || !canonical(cfg.CredentialReference) || !canonical(cfg.ConfigurationVersion) {
		return nil, errInput
	}
	h := http.Client{}
	if cfg.HTTPClient != nil {
		h = *cfg.HTTPClient
	}
	h.Timeout = cfg.Timeout
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return errUnknown }
	return &Client{cfg: cfg, endpoint: endpoint, http: &h, observe: observe}, nil
}
func canonical(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && len(s) <= 192 && !strings.ContainsAny(s, "\r\n\x00")
}
func SupportsModel(model string) bool { return model == Model || model == ModelPro }

func (c *Client) matches(route imagecontract.ImageRouteSelection) bool {
	return c != nil && route.CredentialReference == c.cfg.CredentialReference && route.ConfigurationVersion == c.cfg.ConfigurationVersion
}
func (c *Client) GenerateImageWithRoute(ctx context.Context, r *imagecontract.ImageGenerateRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if c == nil || c.ability == "editing" {
		return nil, errInput
	}
	if !c.matches(route) || r == nil || r.Model != c.cfg.Model || r.N != 0 && r.N != 1 || r.Size != "" && r.Size != "auto" && r.Size != "1024x1024" || r.Quality != "" && r.Quality != "auto" {
		return nil, errInput
	}
	return c.submit(ctx, r.Prompt, nil)
}
func (c *Client) EditImageWithRoute(ctx context.Context, r *imagecontract.ImageEditRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if c == nil || c.ability == "generation" || c.ability == "editing" && (r == nil || len(r.ReferenceImages) != 0) {
		return nil, errInput
	}
	if !c.matches(route) || r == nil || r.Model != c.cfg.Model || r.ImageURL != "" || len(r.ImageURLs) > 0 || len(r.Mask) > 0 || r.N != 0 && r.N != 1 || r.Size != "" && r.Size != "auto" && r.Size != "1024x1024" || r.Quality != "" && r.Quality != "auto" || len(r.ReferenceImages) > 2 {
		return nil, errInput
	}
	refs := append([]imagecontract.ImageInlineReference{{Bytes: r.Image, MediaType: r.ImageContentType}}, r.ReferenceImages...)
	images := make([]string, 0, len(refs))
	total := 0
	for _, ref := range refs {
		total += len(ref.Bytes)
		if len(ref.Bytes) == 0 || len(ref.Bytes) > 10<<20 || total > 16<<20 || ref.MediaType != "image/png" && ref.MediaType != "image/jpeg" {
			return nil, errInput
		}
		i, format, err := image.DecodeConfig(bytes.NewReader(ref.Bytes))
		if err != nil || format == "png" && ref.MediaType != "image/png" || format == "jpeg" && ref.MediaType != "image/jpeg" || i.Width < 1 || i.Height < 1 || i.Width > 8000 || i.Height > 8000 || i.Width > 10*i.Height || i.Height > 10*i.Width {
			return nil, errInput
		}
		images = append(images, "data:"+ref.MediaType+";base64,"+base64.StdEncoding.EncodeToString(ref.Bytes))
	}
	return c.submit(ctx, r.Prompt, images)
}

// SingleImageBody is the shared, synchronous one-output protocol. The
// business route and the fixed diagnostic each bind their own trusted inputs.
func SingleImageBody(model, prompt string, images []string) ([]byte, error) {
	content := make([]map[string]string, 0, len(images)+1)
	for _, source := range images {
		content = append(content, map[string]string{"image": source})
	}
	content = append(content, map[string]string{"text": prompt})
	return json.Marshal(map[string]any{"model": model, "input": map[string]any{"messages": []any{map[string]any{"role": "user", "content": content}}}, "parameters": map[string]any{"n": 1, "size": "1024*1024", "watermark": false, "prompt_extend": false, "enable_thinking": false}})
}
func (c *Client) submit(ctx context.Context, prompt string, images []string) (*imagecontract.ImageResponse, error) {
	if ctx == nil || ctx.Err() != nil || !utf8.ValidString(prompt) || strings.TrimSpace(prompt) == "" || len(prompt) > 16<<10 {
		return nil, errInput
	}
	payload, err := SingleImageBody(c.cfg.Model, prompt, images)
	if err != nil {
		return nil, errInput
	}
	defer clear(payload)
	requestCtx, cancelRequest := context.WithCancel(ctx)
	defer cancelRequest()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errInput
	}
	req.GetBody = nil // Neither redirects nor transport replay may resubmit an image POST.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	if c.authorize != nil && !c.authorize(ctx) {
		return nil, ErrAbilityChanged
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.unknown("transport", 0, nil, "", transportReason(err))
	}
	defer resp.Body.Close()
	limit := 1 << 20
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Optional failure metadata must not wait for the image-generation
		// deadline. Cancel this request only; it grants no replay permission.
		limit = 64 << 10
		stopRead := time.AfterFunc(time.Second, cancelRequest)
		defer stopRead.Stop()
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	defer clear(data)
	if err != nil || len(data) > limit {
		return nil, c.unknown("response_read", resp.StatusCode, nil, resp.Header.Get("X-Request-Id"), "")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if rejection, ok := ParseQuotaRejection(resp.StatusCode, data, resp.Header.Get("X-Request-Id")); ok && rejection.RequestID != c.cfg.APIKey {
			if c.cfg.Diagnose != nil {
				c.cfg.Diagnose(Diagnostic{Stage: "request_rejected", HTTPStatus: resp.StatusCode, ProviderCode: "AllocationQuota.FreeTierOnly", RequestID: rejection.RequestID})
			}
			return nil, rejection
		}
		return nil, c.unknown("http_status", resp.StatusCode, data, resp.Header.Get("X-Request-Id"), "")
	}
	var result SingleImageResponse
	strict, err := strictjson.UnmarshalStrict(data, &result, strictjson.DisallowDuplicateFields)
	if err != nil || len(strict) > 0 || c.ability != "" && !utf8.Valid(data) {
		return nil, c.unknown("response_json", resp.StatusCode, nil, resp.Header.Get("X-Request-Id"), "")
	}
	if !result.Complete() || result.RequestID == c.cfg.APIKey || !c.validUsage(result.Usage, len(images)) {
		return nil, c.unknown("response_contract", resp.StatusCode, data, resp.Header.Get("X-Request-Id"), "")
	}
	choice := result.Output.Choices[0]
	if choice.Finish != "stop" || choice.Message.Role != "assistant" || len(choice.Message.Content) != 1 {
		return nil, c.unknown("response_choice", resp.StatusCode, data, resp.Header.Get("X-Request-Id"), "")
	}
	// Preserve observed per-image usage even when its locator cannot be used.
	locator, valid := result.ImageURL(c.ability != "")
	if !valid && c.ability == "" {
		return nil, c.unknown("response_locator", resp.StatusCode, data, resp.Header.Get("X-Request-Id"), "")
	}
	digest := sha256.Sum256(data)
	final, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if c.observe(final, Observation{BillableUsage: aicapability.BillableModelUsage{MappingVersion: aicapability.QwenImageCountV1, Complete: true, OutputImageItems: 1}, RequestID: result.RequestID, ResultURL: locator, ResultDigest: hex.EncodeToString(digest[:])}) != nil {
		return nil, c.unknown("observation", resp.StatusCode, data, resp.Header.Get("X-Request-Id"), "")
	}
	if !valid {
		return nil, errUnknown
	}
	return &imagecontract.ImageResponse{RequestID: result.RequestID, UpstreamJobID: result.RequestID, Data: []imagecontract.ImageData{{URL: locator}}, UsageKnown: false}, nil
}

type SingleImageResponse struct {
	RequestID string `json:"request_id"`
	Code      string `json:"code"`
	Output    struct {
		Finished   *bool  `json:"finished"`
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
		Choices    []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Role    string `json:"role"`
				Content []struct {
					Image string `json:"image"`
					Text  string `json:"text"`
					Type  string `json:"type"`
				} `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	} `json:"output"`
	Usage json.RawMessage `json:"usage"`
}

// Complete is shared by the synthetic probe and the synchronous business call.
func (r SingleImageResponse) Complete() bool {
	return canonical(r.RequestID) && r.Code == "" && (r.Output.Finished == nil || *r.Output.Finished) &&
		r.Output.TaskID == "" && r.Output.TaskStatus == "" && len(r.Output.Choices) == 1
}
func (r SingleImageResponse) ImageURL(ability bool) (string, bool) {
	if !r.Complete() {
		return "", false
	}
	c := r.Output.Choices[0]
	if c.Finish != "stop" || c.Message.Role != "assistant" || len(c.Message.Content) != 1 {
		return "", false
	}
	item := c.Message.Content[0]
	_, publicErr := httpimage.ValidatePublicHTTPSURL(item.Image)
	u, err := url.Parse(item.Image)
	if err != nil || publicErr != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(item.Image) > 4096 || item.Text != "" || item.Type != "" && item.Type != "image" {
		return "", false
	}
	if ability && (u.Host != u.Hostname() || !strings.HasPrefix(u.Host, "dashscope-result-") || !strings.HasSuffix(u.Host, ".aliyuncs.com") || u.Path == "") {
		return "", false
	}
	return item.Image, true
}
func (c *Client) validUsage(data []byte, inputs int) bool {
	if c.ability != "" {
		var usage struct {
			Count  int `json:"image_count"`
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		// The admitted price covers exactly one image and no other units.
		rejected, err := strictjson.UnmarshalStrict(data, &usage, strictjson.DisallowDuplicateFields, strictjson.DisallowUnknownFields)
		return err == nil && len(rejected) == 0 && usage.Count == 1 && usage.Width == 1024 && usage.Height == 1024
	}
	var usage struct {
		Input  *int `json:"input_image_count"`
		Count  int  `json:"output_image_count"`
		Width  int  `json:"output_width"`
		Height int  `json:"output_height"`
	}
	rejected, err := strictjson.UnmarshalStrict(data, &usage, strictjson.DisallowDuplicateFields)
	return err == nil && len(rejected) == 0 && usage.Input != nil && *usage.Input == inputs && usage.Count == 1 && usage.Width == 1024 && usage.Height == 1024
}
