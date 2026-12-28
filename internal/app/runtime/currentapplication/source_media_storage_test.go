package currentapplication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

func TestStandaloneSourceMediaUsesActualSignedImmutableS3PutAndReadback(t *testing.T) {
	testStandaloneSourceMediaStorage(t, false)
}

func TestStandaloneSourceMediaTrialUsesActualSignedImmutableS3PutAndReadback(t *testing.T) {
	testStandaloneSourceMediaStorage(t, true)
}

func testStandaloneSourceMediaStorage(t *testing.T, trial bool) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	puts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(403)
			return
		}
		data, exists := objects[r.URL.Path]
		switch r.Method {
		case http.MethodPut:
			var e error
			data, e = io.ReadAll(http.MaxBytesReader(w, r.Body, collection.MaxMediaBytes))
			if e != nil {
				w.WriteHeader(500)
				return
			}
			if r.Header.Get("If-None-Match") != "*" || exists {
				w.WriteHeader(412)
				return
			}
			objects[r.URL.Path] = data
			puts++
			w.Header().Set("ETag", "\"immutable\"")
			w.WriteHeader(200)
		case http.MethodHead, http.MethodGet:
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("ETag", "\"immutable\"")
			w.WriteHeader(200)
			if r.Method == http.MethodGet {
				_, _ = w.Write(data)
			}
		default:
			w.WriteHeader(405)
		}
	}))
	defer server.Close()
	// The failed precondition is a response to a complete PUT. With a
	// single-use connection the server cannot rely on a later body drain.
	upload := bytes.NewReader(bytes.Repeat([]byte("x"), 16<<10))
	missingPrecondition := httptest.NewRequest(http.MethodPut, "/source-products/probe", upload)
	missingPrecondition.Close = true
	missingPrecondition.Header.Set("Authorization", "synthetic")
	rec := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(rec, missingPrecondition)
	require.Equal(t, http.StatusPreconditionFailed, rec.Code)
	require.Zero(t, upload.Len())

	base := "https://files.example.org/images"
	if trial {
		base = "https://localhost:39744/source-media-assets/source-products"
	}
	storage, e := NewSourceMediaStorage(config.ImageAgentArtifactStoreConfig{Enabled: true, Provider: "s3", PublicBase: base, S3: config.ImageAgentArtifactStoreS3Config{Region: "us-east-1", Bucket: "source-products", Endpoint: server.URL, AccessKeyID: "synthetic", SecretAccessKey: "synthetic", UsePathStyle: true, ArtifactMode: "aws"}}, trial)
	require.NoError(t, e)
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	raw := b.Bytes()
	hash := sha256.Sum256(raw)
	id := collection.MediaIdentity{Hash: hex.EncodeToString(hash[:]), Bytes: int64(len(raw))}
	auth := &storageMediaAuth{scope: collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}}
	s := productsourcing.SourceMedia{Storage: storage, Authorization: auth}
	if trial {
		s.TrialURLs, e = productsourcing.NewIsolatedTrialSourceMediaURLPolicy(base, "source-products", server.URL)
		require.NoError(t, e)
	}
	v, e := s.Upload(context.Background(), id, raw)
	require.NoError(t, e)
	require.Equal(t, "image/png", v.MediaType)
	require.Contains(t, v.URL, "/product-source/")
	again, e := s.Upload(context.Background(), id, raw)
	require.NoError(t, e)
	require.Equal(t, v, again)
	require.Equal(t, 1, puts)
	auth.scope.ActorID = "other"
	_, e = s.Read(context.Background(), id)
	require.ErrorIs(t, e, collection.ErrNotFound)
}

type storageMediaAuth struct{ scope collection.Scope }

func (a *storageMediaAuth) Authorize(context.Context, string) (collection.Scope, error) {
	return a.scope, nil
}
