package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

const (
	stagedHost                  = "shopify-staged-uploads.storage.googleapis.com"
	stagedPostURL               = "https://" + stagedHost + "/"
	stagedPNGMIMEType           = "image/png"
	MaxStagedDraftImageBytes    = 3 << 20
	maxExistingDraftMediaAppend = 10
	stagedUploadsQuery          = `mutation StageShopifyDraftImages($input: [StagedUploadInput!]!) {
  stagedUploadsCreate(input: $input) {
    stagedTargets { url resourceUrl parameters { name value } }
    userErrors { field message }
  }
}`
)

type stagedImageInput struct {
	Filename string `json:"filename"`
	MIMEType string `json:"mimeType"`
	Method   string `json:"httpMethod"`
	Resource string `json:"resource"`
}

type stagedImageTarget struct {
	URL         string `json:"url"`
	ResourceURL string `json:"resourceUrl"`
	Parameters  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"parameters"`
}

// StageImages uploads approved JPEG or PNG bytes to temporary storage for development
// stores. It cannot create products or media entries, and it does not grant
// authorization to send a draft after staging.
func (w *DraftWrite) StageImages(ctx context.Context, contents [][]byte) ([]string, error) {
	if ctx == nil || ctx.Err() != nil || w == nil || w.client == nil || !w.client.developmentStoresOnly ||
		!time.Now().Before(w.expiresAt) || len(contents) == 0 || len(contents) > maxDraftImages {
		return nil, ErrInvalidRequest
	}
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()

	prefix := uuid.NewString()
	inputs := make([]stagedImageInput, len(contents))
	for i, content := range contents {
		if len(content) > MaxStagedDraftImageBytes {
			return nil, ErrInvalidRequest
		}
		mimeType := http.DetectContentType(content)
		var extension string
		switch mimeType {
		case stagedPNGMIMEType:
			extension = ".png"
		case "image/jpeg":
			extension = ".jpg"
		default:
			return nil, ErrInvalidRequest
		}
		inputs[i] = stagedImageInput{Filename: fmt.Sprintf("%s-%d%s", prefix, i+1, extension), MIMEType: mimeType, Method: "POST", Resource: "IMAGE"}
	}
	expanded := len(contents) >= expandedDraftImages
	targets, err := w.client.prepareStagedImages(ctx, w.installation, w.token, inputs, expanded)
	if err != nil {
		return nil, err
	}
	resources := make([]string, len(targets))
	for i, target := range targets {
		resources[i] = target.ResourceURL
	}
	client := newStagedUploadClient()
	defer client.CloseIdleConnections()
	group, uploadContext := errgroup.WithContext(ctx)
	parallel := 3
	if expanded {
		parallel = 4
	}
	group.SetLimit(parallel)
	for i, target := range targets {
		group.Go(func() error {
			return target.upload(uploadContext, client, inputs[i].Filename, inputs[i].MIMEType, contents[i])
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return resources, nil
}

func (c *AdminClient) prepareStagedImages(ctx context.Context, installation Installation, token string, inputs []stagedImageInput, matchByFilename bool) ([]stagedImageTarget, error) {
	var data struct {
		Result *struct {
			Targets    []stagedImageTarget `json:"stagedTargets"`
			UserErrors []json.RawMessage   `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	if c.query(ctx, installation.Domain, token, stagedUploadsQuery, map[string][]stagedImageInput{"input": inputs}, &data) != nil ||
		data.Result == nil || data.Result.UserErrors == nil || len(data.Result.UserErrors) != 0 || len(data.Result.Targets) != len(inputs) {
		return nil, fmt.Errorf("prepare Shopify staged images: %w", errAdminResponse)
	}
	targets := data.Result.Targets
	if matchByFilename {
		positions := make(map[string]int, len(inputs))
		for i, input := range inputs {
			positions[input.Filename] = i
		}
		targets = make([]stagedImageTarget, len(inputs))
		for _, target := range data.Result.Targets {
			u, valid := stagedResource(target.ResourceURL)
			if !valid {
				return nil, errAdminResponse
			}
			name := path.Base(u.Path)
			i, found := positions[name]
			if !found {
				return nil, errAdminResponse
			}
			targets[i] = target
			delete(positions, name)
		}
	}
	for i, target := range targets {
		if !target.valid(inputs[i].Filename, inputs[i].MIMEType) {
			return nil, fmt.Errorf("validate Shopify staged image target %d: %w", i+1, errAdminResponse)
		}
	}
	return targets, nil
}

func newStagedUploadClient() *http.Client {
	client := httpimage.NewPublicImageHTTPClient()
	client.Timeout = 10 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func stagedResource(value string) (*url.URL, bool) {
	u, err := url.Parse(value)
	if err != nil || len(value) > 2048 || u.Scheme != "https" || u.Host != stagedHost || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.EscapedPath() != u.Path ||
		!strings.HasPrefix(u.Path, "/tmp/") || path.Clean(u.Path) != u.Path {
		return nil, false
	}
	return u, true
}

func (t stagedImageTarget) valid(filename, mimeType string) bool {
	resource, ok := stagedResource(t.ResourceURL)
	if !ok || (t.URL != stagedPostURL && t.URL != "https://"+stagedHost) ||
		path.Base(resource.Path) != filename || len(t.Parameters) < 7 || len(t.Parameters) > 9 {
		return false
	}
	seen := make(map[string]string, len(t.Parameters))
	for _, parameter := range t.Parameters {
		switch parameter.Name {
		case "Content-Type", "success_action_status", "acl", "key", "x-goog-date", "x-goog-credential", "x-goog-algorithm", "x-goog-signature", "policy":
		default:
			return false
		}
		if seen[parameter.Name] != "" || parameter.Value == "" || len(parameter.Value) > 8192 || strings.ContainsAny(parameter.Value, "\x00\r\n") {
			return false
		}
		seen[parameter.Name] = parameter.Value
	}
	return seen["Content-Type"] == mimeType &&
		seen["key"] == strings.TrimPrefix(resource.Path, "/") &&
		seen["x-goog-algorithm"] == "GOOG4-RSA-SHA256" &&
		seen["x-goog-date"] != "" && seen["x-goog-credential"] != "" && seen["x-goog-signature"] != "" && seen["policy"] != "" &&
		(seen["acl"] == "" || seen["acl"] == "private" || seen["acl"] == "public-read") &&
		(seen["success_action_status"] == "" || seen["success_action_status"] == "200" ||
			seen["success_action_status"] == "201" || seen["success_action_status"] == "204")
}

func (t stagedImageTarget) upload(ctx context.Context, client *http.Client, filename, mimeType string, contents []byte) error {
	response, err := t.post(ctx, client, filename, mimeType, contents)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	default:
		return fmt.Errorf("send Shopify staged image returned status %d: %w", response.StatusCode, errAdminResponse)
	}
}

func (t stagedImageTarget) post(ctx context.Context, client *http.Client, filename, mimeType string, contents []byte) (*http.Response, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, parameter := range t.Parameters {
		if form.WriteField(parameter.Name, parameter.Value) != nil {
			return nil, errAdminResponse
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", multipart.FileContentDisposition("file", filename))
	header.Set("Content-Type", mimeType)
	file, err := form.CreatePart(header)
	if err != nil {
		return nil, errAdminResponse
	}
	if _, err := file.Write(contents); err != nil || form.Close() != nil {
		return nil, errAdminResponse
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, stagedPostURL, &body)
	if err != nil {
		return nil, errAdminResponse
	}
	request.GetBody = nil
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Shopify staged image: %w", err)
	}
	return response, nil
}

// ValidStagedDraftImageResource accepts only the existing Shopify staging resource.
func ValidStagedDraftImageResource(value string) bool { _, ok := stagedResource(value); return ok }
