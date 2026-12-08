package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const stagedFixture = `{
 "url":"https://shopify-staged-uploads.storage.googleapis.com/",
 "resourceUrl":"https://shopify-staged-uploads.storage.googleapis.com/tmp/123/products/abc/image-1.png",
 "parameters":[
 {"name":"Content-Type","value":"image/png"},
 {"name":"success_action_status","value":"201"},
 {"name":"acl","value":"private"},
 {"name":"key","value":"tmp/123/products/abc/image-1.png"},
 {"name":"x-goog-date","value":"20261125T000000Z"},
 {"name":"x-goog-credential","value":"fixture"},
 {"name":"x-goog-algorithm","value":"GOOG4-RSA-SHA256"},
 {"name":"x-goog-signature","value":"fixture"},
 {"name":"policy","value":"fixture"}]}`

func TestExpandedStagingBindsReorderedTargetsToTheOriginalPositions(t *testing.T) {
	var inputs []stagedImageInput
	var targets []json.RawMessage
	for i := range 12 {
		filename := fmt.Sprintf("image-%d.png", i+1)
		inputs = append(inputs, stagedImageInput{Filename: filename, MIMEType: stagedPNGMIMEType})
		targets = append([]json.RawMessage{json.RawMessage(strings.ReplaceAll(stagedFixture, "image-1.png", filename))}, targets...)
	}
	client := NewAdminClient(&http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		body, err := json.Marshal(map[string]any{"data": map[string]any{"stagedUploadsCreate": map[string]any{
			"stagedTargets": targets, "userErrors": []string{},
		}}})
		require.NoError(t, err)
		return fixtureResponse(http.StatusOK, string(body)), nil
	})})
	ordered, err := client.prepareStagedImages(context.Background(), productInstallation(), "fixture-token", inputs, true)
	require.NoError(t, err)
	for i, input := range inputs {
		require.True(t, ordered[i].valid(input.Filename, input.MIMEType))
	}
	targets[0] = targets[1]
	_, err = client.prepareStagedImages(context.Background(), productInstallation(), "fixture-token", inputs, true)
	require.ErrorIs(t, err, errAdminResponse)
}

func TestStagedTargetBindsSignedObjectToApprovedFile(t *testing.T) {
	var target stagedImageTarget
	require.NoError(t, json.Unmarshal([]byte(stagedFixture), &target))
	require.True(t, target.valid("image-1.png", stagedPNGMIMEType))
	require.False(t, target.valid("other.png", stagedPNGMIMEType))
	for name, change := range map[string]func(*stagedImageTarget){
		"redirect destination": func(v *stagedImageTarget) { v.URL = "https://elsewhere.example/" },
		"arbitrary storage host": func(v *stagedImageTarget) {
			v.ResourceURL = strings.ReplaceAll(v.ResourceURL, stagedHost, "storage.googleapis.com")
		},
		"signed key mismatch":  func(v *stagedImageTarget) { v.ResourceURL = strings.ReplaceAll(v.ResourceURL, "/abc/", "/def/") },
		"duplicate form field": func(v *stagedImageTarget) { v.Parameters[2] = v.Parameters[3] },
	} {
		t.Run(name, func(t *testing.T) {
			var changed stagedImageTarget
			require.NoError(t, json.Unmarshal([]byte(stagedFixture), &changed))
			change(&changed)
			require.False(t, changed.valid("image-1.png", stagedPNGMIMEType))
		})
	}
}

func TestStagedUploadSendsOnlySignedFormAndImage(t *testing.T) {
	t.Run("PNG", func(t *testing.T) {
		assertStagedUploadSendsOnlySignedFormAndImage(t, "image-1.png", stagedPNGMIMEType, []byte("\x89PNG\r\n\x1a\nfixture"))
	})
	t.Run("JPEG", func(t *testing.T) {
		var contents bytes.Buffer
		require.NoError(t, jpeg.Encode(&contents, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
		assertStagedUploadSendsOnlySignedFormAndImage(t, "image-1.jpg", "image/jpeg", contents.Bytes())
	})
}

func assertStagedUploadSendsOnlySignedFormAndImage(t *testing.T, filename, mimeType string, contents []byte) {
	t.Helper()
	var target stagedImageTarget
	fixture := strings.NewReplacer("image-1.png", filename, stagedPNGMIMEType, mimeType).Replace(stagedFixture)
	require.NoError(t, json.Unmarshal([]byte(fixture), &target))
	require.True(t, target.valid(filename, mimeType))
	require.False(t, target.valid(filename, "application/octet-stream"))
	client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, stagedPostURL, req.URL.String())
		require.Equal(t, http.MethodPost, req.Method)
		require.Empty(t, req.Header.Get("X-Shopify-Access-Token"))
		require.Empty(t, req.Header.Get("Authorization"))
		require.Nil(t, req.GetBody)
		reader, err := req.MultipartReader()
		require.NoError(t, err)
		for _, expected := range target.Parameters {
			part, err := reader.NextPart()
			require.NoError(t, err)
			require.Equal(t, expected.Name, part.FormName())
			value, err := io.ReadAll(part)
			require.NoError(t, err)
			require.Equal(t, expected.Value, string(value))
		}
		file, err := reader.NextPart()
		require.NoError(t, err)
		require.Equal(t, "file", file.FormName())
		require.Equal(t, filename, file.FileName())
		require.Equal(t, mimeType, file.Header.Get("Content-Type"))
		require.Equal(t, fmt.Sprintf(`form-data; name="file"; filename=%q`, filename), file.Header.Get("Content-Disposition"))
		data, err := io.ReadAll(file)
		require.NoError(t, err)
		require.Equal(t, contents, data)
		_, err = reader.NextPart()
		require.ErrorIs(t, err, io.EOF)
		return fixtureResponse(http.StatusCreated, ""), nil
	})}
	require.NoError(t, target.upload(context.Background(), client, filename, mimeType, contents))

	draft := productDraft()
	draft.Images = []DraftImage{{URL: target.ResourceURL}}
	draft.Variants[0].ImageIndex = 1
	input, err := draft.input()
	require.NoError(t, err)
	require.Equal(t, []draftFile{{URL: target.ResourceURL, Filename: filename, ContentType: "IMAGE"}}, input.Files)
	require.Equal(t, &input.Files[0], input.Variants[0].File)
}

func TestStageRejectsNondevelopmentWriterAndOversizeBeforeRequest(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("an invalid staging request reached Shopify")
		return nil, nil
	})}
	w := &DraftWrite{client: NewAdminClient(client), expiresAt: time.Now().Add(time.Minute)}
	_, err := w.StageImages(context.Background(), [][]byte{[]byte("\x89PNG\r\n\x1a\nfixture")})
	require.ErrorIs(t, err, ErrInvalidRequest)
	w.client = NewDevelopmentAdminClient(client)
	_, err = w.StageImages(context.Background(), [][]byte{make([]byte, MaxStagedDraftImageBytes+1)})
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = w.StageImages(context.Background(), [][]byte{[]byte("not an approved image")})
	require.ErrorIs(t, err, ErrInvalidRequest)
}

func TestShopifyStagesOriginalJPEGWithMatchingRequestType(t *testing.T) {
	var calls int
	client := NewDevelopmentAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		var request struct {
			Variables struct{ Input []stagedImageInput }
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
		require.Len(t, request.Variables.Input, 1)
		input := request.Variables.Input[0]
		require.Equal(t, "image/jpeg", input.MIMEType)
		require.True(t, strings.HasSuffix(input.Filename, ".jpg"))
		require.Equal(t, "IMAGE", input.Resource)
		return fixtureResponse(http.StatusOK, `{"data":{"stagedUploadsCreate":{"stagedTargets":[],"userErrors":[{"message":"fixture stop"}]}}}`), nil
	})})
	writer := &DraftWrite{client: client, installation: productInstallation(), token: "fixture-token", expiresAt: time.Now().Add(time.Minute)}
	var raw bytes.Buffer
	require.NoError(t, jpeg.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	_, err := writer.StageImages(context.Background(), [][]byte{raw.Bytes()})
	require.Equal(t, 1, calls, "an approved JPEG must reach the signed upload request")
	require.ErrorIs(t, err, errAdminResponse)
}
