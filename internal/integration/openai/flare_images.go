package openai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"

	strict "sigs.k8s.io/json"
)

var ErrFlareImageOutcomeUnknown = errors.New("Flare image outcome unknown")

type FlareImagePreflightError struct{ Digest string }

func (*FlareImagePreflightError) Error() string          { return "Flare image rejected before dispatch" }
func (*FlareImagePreflightError) NoExternalEffect() bool { return true }

type FlareImageConfig struct {
	APIKey, Model, BaseURL, CredentialReference, ConfigurationVersion string
	Timeout                                                           time.Duration
	Estimate                                                          FlareImageInputLimits
	HTTPClient                                                        *http.Client
}

type FlareImageObservation struct {
	Usage                                                  FlareImageUsage
	ResponseID, RequestID, ResultDigest, ResultUnavailable string
	ImageBytes                                             []byte
}

type FlareImageClient struct {
	cfg     FlareImageConfig
	base    string
	http    http.Client
	observe func(context.Context, FlareImageObservation) error
	// Only set by NewLowImageClient. The registered model stays in cfg.Model,
	// while the independently verified snapshot is used on the wire.
	lowSnapshot string
	beforeSend  func(context.Context) bool
}

// FlareImageEndpoint admits only the approved official origin. A test may inject
// an in-process transport; it cannot turn a different URL into an admitted route.
func FlareImageEndpoint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "api.openai.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" {
		return "", &FlareImagePreflightError{}
	}
	if u.Path != "" && u.Path != "/" && u.Path != "/v1" && u.Path != "/v1/" {
		return "", &FlareImagePreflightError{}
	}
	return "https://api.openai.com/v1", nil
}

func NewFlareImageClient(cfg FlareImageConfig, observe func(context.Context, FlareImageObservation) error) (*FlareImageClient, error) {
	if cfg.Model != FlareImageModel || cfg.Estimate.Validate() != nil {
		return nil, &FlareImagePreflightError{}
	}
	return newInlineImageClient(cfg, observe)
}

func NewLowImageClient(cfg FlareImageConfig, snapshot string, gate func(context.Context) bool, observe func(context.Context, FlareImageObservation) error) (*FlareImageClient, error) {
	if cfg.BaseURL != "https://api.openai.com/v1" || !canonicalProductImageString(cfg.Model) || !canonicalProductImageString(snapshot) ||
		len(snapshot) > 128 || gate == nil || cfg.HTTPClient == nil || cfg.HTTPClient.Transport == nil {
		return nil, &FlareImagePreflightError{}
	}
	cfg.Estimate = FlareImageInputLimits{Size: "1024x1024", Quality: "low", MaximumPromptBytes: 4096, MaximumReferenceImages: 1, MaximumReferenceBytes: 10 << 20, MaximumReferencePixels: 16 << 20}
	c, err := newInlineImageClient(cfg, observe)
	if err != nil {
		return nil, err
	}
	c.lowSnapshot, c.beforeSend = snapshot, gate
	return c, nil
}

func newInlineImageClient(cfg FlareImageConfig, observe func(context.Context, FlareImageObservation) error) (*FlareImageClient, error) {
	base, err := FlareImageEndpoint(cfg.BaseURL)
	if err != nil || strings.TrimSpace(cfg.APIKey) == "" || !canonicalProductImageString(cfg.CredentialReference) || !canonicalProductImageString(cfg.ConfigurationVersion) || cfg.Timeout <= 0 || cfg.Timeout > 5*time.Minute || observe == nil {
		return nil, &FlareImagePreflightError{}
	}
	h := http.Client{}
	if cfg.HTTPClient != nil {
		h = *cfg.HTTPClient
	}
	h.Timeout = cfg.Timeout
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return ErrFlareImageOutcomeUnknown }
	return &FlareImageClient{cfg: cfg, base: base, http: h, observe: observe}, nil
}

func (c *FlareImageClient) matches(route imagecontract.ImageRouteSelection) bool {
	return c != nil && route.CredentialReference == c.cfg.CredentialReference && route.ConfigurationVersion == c.cfg.ConfigurationVersion
}

type flareImageRequest struct {
	Model        string            `json:"model"`
	Prompt       string            `json:"prompt"`
	N            int               `json:"n"`
	Size         string            `json:"size"`
	Quality      string            `json:"quality"`
	OutputFormat string            `json:"output_format"`
	Images       []flareImageInput `json:"images,omitempty"`
}
type flareImageInput struct {
	ImageURL string `json:"image_url"`
}

func flarePreflight(value any) error {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return &FlareImagePreflightError{Digest: hex.EncodeToString(sum[:])}
}

func (c *FlareImageClient) request(prompt, model, size, quality, format string, n int, route imagecontract.ImageRouteSelection) (flareImageRequest, error) {
	r := flareImageRequest{Model: model, Prompt: prompt, N: 1, Size: size, Quality: quality, OutputFormat: "png"}
	if !c.matches(route) || model != c.cfg.Model || n != 0 && n != 1 || format != "" || strings.TrimSpace(prompt) == "" || !utf8.ValidString(prompt) || len(prompt) > c.cfg.Estimate.MaximumPromptBytes || utf8.RuneCountInString(prompt) > 32000 {
		return r, flarePreflight(r)
	}
	if r.Size == "" {
		r.Size = c.cfg.Estimate.Size
	}
	if r.Quality == "" {
		r.Quality = c.cfg.Estimate.Quality
	}
	if (r.Size != c.cfg.Estimate.Size && (r.Size != "auto" || !c.cfg.Estimate.AllowAutoSize)) || r.Quality != c.cfg.Estimate.Quality {
		return r, flarePreflight(r)
	}
	return r, nil
}

func (c *FlareImageClient) GenerateImageWithRoute(ctx context.Context, input *imagecontract.ImageGenerateRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if input == nil {
		return nil, flarePreflight(nil)
	}
	r, err := c.request(input.Prompt, input.Model, input.Size, input.Quality, input.ResponseFormat, input.N, route)
	if err != nil {
		return nil, err
	}
	return c.send(ctx, "/images/generations", r)
}

func (c *FlareImageClient) EditImageWithRoute(ctx context.Context, input *imagecontract.ImageEditRequest, route imagecontract.ImageRouteSelection) (*imagecontract.ImageResponse, error) {
	if input == nil {
		return nil, flarePreflight(nil)
	}
	r, err := c.request(input.Prompt, input.Model, input.Size, input.Quality, input.ResponseFormat, input.N, route)
	if err != nil {
		return nil, err
	}
	if input.ImageURL != "" || len(input.ImageURLs) != 0 || len(input.Mask) != 0 || input.MaxRetries != nil && *input.MaxRetries != 0 {
		return nil, flarePreflight(r)
	}
	refs := append([]imagecontract.ImageInlineReference{{Bytes: input.Image, MediaType: input.ImageContentType}}, input.ReferenceImages...)
	if len(refs) > c.cfg.Estimate.MaximumReferenceImages {
		return nil, flarePreflight(r)
	}
	var totalBytes, pixels int64
	for _, ref := range refs {
		totalBytes += int64(len(ref.Bytes))
		if len(ref.Bytes) == 0 || totalBytes > c.cfg.Estimate.MaximumReferenceBytes {
			return nil, flarePreflight(r)
		}
		mime, width, height, err := httpimage.InspectGeneratedArtifact(ref.Bytes)
		pixels += int64(width) * int64(height)
		if err != nil || len(ref.Bytes) == 0 || ref.MediaType != "" && mime != ref.MediaType || totalBytes > c.cfg.Estimate.MaximumReferenceBytes || pixels > c.cfg.Estimate.MaximumReferencePixels {
			return nil, flarePreflight(r)
		}
		r.Images = append(r.Images, flareImageInput{ImageURL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(ref.Bytes)})
	}
	return c.send(ctx, "/images/edits", r)
}

func (c *FlareImageClient) send(ctx context.Context, path string, input flareImageRequest) (*imagecontract.ImageResponse, error) {
	var data []byte
	var err error
	if c.lowSnapshot != "" {
		var reference string
		if len(input.Images) == 1 {
			reference = input.Images[0].ImageURL
		}
		if (path == "/images/edits") != (reference != "") {
			return nil, flarePreflight(input)
		}
		data, err = LowImageBody(c.lowSnapshot, input.Prompt, reference)
	} else {
		data, err = json.Marshal(input)
	}
	maxRequest := base64.StdEncoding.EncodedLen(int(c.cfg.Estimate.MaximumReferenceBytes)) + 6*c.cfg.Estimate.MaximumPromptBytes + (64 << 10)
	if ctx == nil || err != nil || len(data) > maxRequest {
		return nil, flarePreflight(input)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, flarePreflight(input)
	}
	// GetBody must not give net/http a replay opportunity for this side effect.
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	if c.beforeSend != nil && !c.beforeSend(ctx) {
		return nil, flarePreflight(input)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrFlareImageOutcomeUnknown
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (48<<20)+1))
	if err != nil || len(raw) > 48<<20 || resp.StatusCode != http.StatusOK && c.lowSnapshot == "" {
		return nil, ErrFlareImageOutcomeUnknown
	}
	requestID := resp.Header.Get("X-Request-Id")
	if !safeFlareID(requestID) {
		requestID = ""
	}
	if c.lowSnapshot != "" {
		media, _, parseErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if parseErr != nil || media != "application/json" || resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return nil, ErrFlareImageOutcomeUnknown
		}
		o, err := ObserveLowImage(raw, c.lowSnapshot, resp.StatusCode == http.StatusOK)
		if err != nil {
			return nil, ErrFlareImageOutcomeUnknown
		}
		if requestID != "" {
			o.ResponseID, o.RequestID = requestID, requestID
		}
		return c.finish(ctx, o, 0, base64.StdEncoding.EncodeToString(o.ImageBytes))
	}
	u, err := ObserveFlareImageUsage(raw)
	if err != nil {
		return nil, ErrFlareImageOutcomeUnknown
	}
	var body struct {
		Model   *string                   `json:"model"`
		Created int64                     `json:"created"`
		Data    []imagecontract.ImageData `json:"data"`
	}
	violations, err := strict.UnmarshalStrict(raw, &body, strict.DisallowDuplicateFields)
	if err != nil || len(violations) != 0 || body.Model != nil && *body.Model != c.cfg.Model {
		return nil, ErrFlareImageOutcomeUnknown
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	receipt := requestID
	if receipt == "" {
		receipt = "sha256:" + digest
	}
	observation := FlareImageObservation{Usage: u, ResponseID: receipt, RequestID: requestID, ResultDigest: digest}
	if len(body.Data) == 1 && len(body.Data[0].B64JSON) > 0 && len(body.Data[0].B64JSON) <= base64.StdEncoding.EncodedLen(32<<20) {
		observation.ImageBytes, err = base64.StdEncoding.DecodeString(body.Data[0].B64JSON)
		if err == nil {
			_, _, _, err = httpimage.InspectGeneratedArtifact(observation.ImageBytes)
		}
	} else {
		err = errors.New("invalid image result")
	}
	if err != nil {
		observation.ImageBytes = nil
		observation.ResultUnavailable = "invalid_result"
	}
	var encoded string
	if len(body.Data) == 1 {
		encoded = body.Data[0].B64JSON
	}
	return c.finish(ctx, observation, body.Created, encoded)
}

func (c *FlareImageClient) finish(ctx context.Context, observation FlareImageObservation, created int64, encoded string) (*imagecontract.ImageResponse, error) {
	final, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if c.observe(final, observation) != nil {
		return nil, ErrFlareImageOutcomeUnknown
	}
	if observation.ResultUnavailable != "" || len(observation.ImageBytes) == 0 {
		return nil, ErrFlareImageOutcomeUnknown
	}
	// The original artifact port permits only a bounded key identifier. Keep
	// vendor identity in the generation proof; use its existing response digest
	// as opaque artifact provenance, never a fabricated vendor request ID.
	u := observation.Usage
	return &imagecontract.ImageResponse{Created: created, RequestID: observation.RequestID, UpstreamJobID: observation.ResultDigest, UsageKnown: true,
		Usage: imagecontract.Usage{PromptTokens: int(u.InputTokens), CompletionTokens: int(u.OutputTokens), TotalTokens: int(u.TotalTokens)}, Data: []imagecontract.ImageData{{B64JSON: encoded}}}, nil
}

func safeFlareID(s string) bool {
	if s == "" || len(s) > 192 {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}
