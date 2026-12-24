package grsai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imagecontract"
)

const (
	ProductImageMaximumReferences = 3
	ProductImageBaseURL           = "https://grsaiapi.com"
	ProductImageChinaBaseURL      = "https://grsai.dakka.com.cn"
	ProductImageMaxSourceBytes    = 3 << 20

	maxProductImageReplyBytes = 1 << 20
)

type ProductImageState string

const (
	ProductImageRunning   ProductImageState = "running"
	ProductImageSucceeded ProductImageState = "succeeded"
	ProductImageFailed    ProductImageState = "failed"
	ProductImageViolation ProductImageState = "violation"
)

// ProductImageResult is an observation of the exact supplier task. The API
// does not return billing credits on this read. ResultURL is worker-only.
type ProductImageResult struct {
	TaskID       string
	State        ProductImageState
	ResultURL    string
	ResultDigest string
}

var errProductImageOutcome = errors.New("grsai product image outcome is unconfirmed")
var ErrProductImagePreflight = errors.New("grsai product image request did not start")
var productImageTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var productImageRequestID = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

// ProductImageDispatchDiagnostic contains observations for operator logs.
// It carries no response body or evidence of rejection or nonbilling.
type ProductImageDispatchDiagnostic struct {
	Stage      string
	Reason     string
	HTTPStatus int
	RequestID  string
}

func (*ProductImageDispatchDiagnostic) Error() string { return errProductImageOutcome.Error() }
func (*ProductImageDispatchDiagnostic) Unwrap() error { return errProductImageOutcome }

// StartProductImage sends a single POST. The caller must persist the original
// dispatch claim first and durably record the returned ID before any lookup.
func (c *Client) StartProductImage(ctx context.Context, prompt string, sources ...[]byte) (string, error) {
	return c.StartAuthorizedProductImage(ctx, nil, prompt, sources...)
}

// StartAuthorizedProductImage checks the original send authority after all
// local preparation and before the single POST. A rejection cannot have sent.
func (c *Client) StartAuthorizedProductImage(ctx context.Context, authorize func(context.Context) error, prompt string, sources ...[]byte) (string, error) {
	if !c.productImageConfigured() || ctx == nil || strings.TrimSpace(prompt) == "" || len(prompt) > 16<<10 || !utf8.ValidString(prompt) ||
		len(sources) == 0 || len(sources) > c.cfg.MaximumProductImageReferences {
		return "", ErrProductImagePreflight
	}
	mediaTypes := make([]string, len(sources))
	var encodedSize int
	for i, source := range sources {
		if len(source) == 0 || len(source) > ProductImageMaxSourceBytes {
			return "", ErrProductImagePreflight
		}
		media := http.DetectContentType(source)
		if media != "image/jpeg" && media != "image/png" {
			return "", ErrProductImagePreflight
		}
		mediaTypes[i] = media
		encodedSize += base64EncodedSize(len(source))
	}
	release, err := c.referenceMaterialization.acquire(ctx, int64(encodedSize))
	if err != nil {
		return "", ErrProductImagePreflight
	}
	defer release()
	images := make([]string, len(sources))
	for i, source := range sources {
		images[i], err = exactImageInput(&imagecontract.ImageEditRequest{Image: source, ImageContentType: mediaTypes[i]})
		if err != nil {
			return "", ErrProductImagePreflight
		}
	}
	body, err := json.Marshal(submitRequest{
		Model: c.cfg.Model, Prompt: prompt, Images: images,
		AspectRatio: "1024x1024", Quality: "auto", ReplyType: "async",
	})
	if err != nil {
		return "", ErrProductImagePreflight
	}
	ctx, cancel := context.WithTimeout(ctx, min(c.cfg.Timeout, 5*time.Minute))
	defer cancel()
	if ctx.Err() != nil {
		return "", ErrProductImagePreflight
	}
	if authorize != nil {
		if err := authorize(ctx); err != nil {
			return "", err
		}
		if ctx.Err() != nil {
			return "", ErrProductImagePreflight
		}
	}
	response, diagnostic := c.readProductImageResponse(ctx, http.MethodPost, c.cfg.SubmitURL+"/v1/api/generate", bytes.NewReader(body))
	if diagnostic.Stage != "" {
		return "", &diagnostic
	}
	if !productImageTaskID.MatchString(response.ID) || response.Status != string(ProductImageRunning) || len(response.Results) != 0 || response.Error != "" {
		diagnostic.Stage = "acceptance_receipt"
		return "", &diagnostic
	}
	return response.ID, nil
}

// ReadProductImageResult only reads the known supplier ID. The application
// supplies the original still-valid credential and owns all polling limits.
func (c *Client) ReadProductImageResult(ctx context.Context, taskID string) (ProductImageResult, error) {
	if !c.productImageConfigured() || ctx == nil || !productImageTaskID.MatchString(taskID) {
		return ProductImageResult{}, errors.New("grsai product image lookup is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, min(c.cfg.Timeout, 5*time.Second))
	defer cancel()
	query := url.Values{"id": {taskID}}
	response, diagnostic := c.readProductImageResponse(ctx, http.MethodGet, c.cfg.SubmitURL+"/v1/api/result?"+query.Encode(), nil)
	if diagnostic.Stage != "" || response.ID != taskID {
		return ProductImageResult{}, errProductImageOutcome
	}
	result := ProductImageResult{TaskID: taskID, State: ProductImageState(response.Status)}
	switch result.State {
	case ProductImageRunning, ProductImageFailed, ProductImageViolation:
		if len(response.Results) != 0 {
			return ProductImageResult{}, errProductImageOutcome
		}
	case ProductImageSucceeded:
		if response.Error != "" || len(response.Results) != 1 {
			return ProductImageResult{}, errProductImageOutcome
		}
		result.ResultURL = response.Results[0].URL
	default:
		return ProductImageResult{}, errProductImageOutcome
	}
	evidence, err := json.Marshal(result)
	if err != nil {
		return ProductImageResult{}, errProductImageOutcome
	}
	digest := sha256.Sum256(evidence)
	result.ResultDigest = hex.EncodeToString(digest[:])
	return result, nil
}

func (c *Client) productImageConfigured() bool {
	return c != nil && (c.cfg.SubmitURL == ProductImageBaseURL || c.cfg.SubmitURL == ProductImageChinaBaseURL) &&
		c.cfg.MaximumProductImageReferences > 0 && c.cfg.MaximumProductImageReferences <= ProductImageMaximumReferences &&
		strings.TrimSpace(c.cfg.Model) != "" && strings.TrimSpace(c.cfg.APIKey) != ""
}

func (c *Client) readProductImageResponse(ctx context.Context, method, endpoint string, body io.Reader) (submitResponse, ProductImageDispatchDiagnostic) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return submitResponse{}, ProductImageDispatchDiagnostic{Stage: "request_setup"}
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return submitResponse{}, ProductImageDispatchDiagnostic{Stage: "transport", Reason: productImageTransportReason(err)}
	}
	defer response.Body.Close()
	diagnostic := ProductImageDispatchDiagnostic{HTTPStatus: response.StatusCode}
	if requestID := response.Header.Get("X-Request-ID"); productImageRequestID.MatchString(requestID) {
		diagnostic.RequestID = requestID
	}
	if response.StatusCode != http.StatusOK {
		diagnostic.Stage = "http_response"
		return submitResponse{}, diagnostic
	}
	encoded, err := io.ReadAll(io.LimitReader(response.Body, maxProductImageReplyBytes+1))
	var result submitResponse
	if err != nil || len(encoded) > maxProductImageReplyBytes || json.Unmarshal(encoded, &result) != nil {
		diagnostic.Stage = "response_decode"
		return submitResponse{}, diagnostic
	}
	return result, diagnostic
}

func productImageTransportReason(err error) string {
	var dnsError *net.DNSError
	var certificateError *tls.CertificateVerificationError
	var operationError *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &dnsError):
		return "dns"
	case errors.As(err, &certificateError):
		return "tls_certificate"
	case errors.As(err, &operationError) && operationError.Op == "dial":
		return "connect"
	default:
		return "unknown"
	}
}
