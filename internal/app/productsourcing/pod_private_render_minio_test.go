package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/stretchr/testify/require"
)

type isolatedPODReceipt struct {
	value         PODApprovedRenderReceipt
	replaceOnRead bool
	reads         int
}

func (r *isolatedPODReceipt) ReadApprovedFinishedRender(_ context.Context, owner collection.Scope, id string, slot int) (PODApprovedRenderReceipt, error) {
	if r.value.Owner != owner || r.value.OperationID != id || r.value.Slot != slot {
		return PODApprovedRenderReceipt{}, collection.ErrNotFound
	}
	r.reads++
	out := r.value
	if r.replaceOnRead && r.reads >= 2 {
		out.ApprovalID = uuid.NewString()
	}
	return out, nil
}

type privatePODFixtureAuth collection.Scope

func (a privatePODFixtureAuth) Authorize(context.Context, string) (collection.Scope, error) {
	return collection.Scope(a), nil
}

func TestPODApprovedPrivateRenderUsesRealMinIOAndRejectsAnonymousReads(t *testing.T) {
	endpoint := os.Getenv("POD_RENDER_TEST_MINIO_ENDPOINT")
	if endpoint == "" {
		t.Skip("requires disposable loopback MinIO via POD_RENDER_TEST_MINIO_ENDPOINT")
	}
	remote, err := url.Parse(endpoint)
	require.NoError(t, err)
	require.True(t, remote.Scheme == "http" && remote.Hostname() == "127.0.0.1" && remote.Port() != "" && remote.Path == "" && remote.RawQuery == "" && remote.User == nil, "refusing non-fixture endpoint")
	user, secret := os.Getenv("POD_RENDER_TEST_MINIO_USER"), os.Getenv("POD_RENDER_TEST_MINIO_SECRET")
	require.Equal(t, "pod-render-fixture", user)
	require.NotEmpty(t, secret)
	hc := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx := context.Background()
	client, err := s3integration.NewClient(s3integration.ClientConfig{Region: "us-east-1", Endpoint: endpoint, AccessKeyID: user, SecretAccessKey: secret, UsePathStyle: true, HTTPClient: hc})
	require.NoError(t, err)
	const bucket = "pod-render-private-fixture"
	_, err = client.CreateBucket(ctx, &sdk.CreateBucketInput{Bucket: aws.String(bucket)})
	require.NoError(t, err)
	storage, err := s3integration.NewUploaderWithOptions(client, s3integration.UploaderOptions{Bucket: bucket, ArtifactCapabilities: s3integration.ArtifactStorageCapabilities{Mode: s3integration.ArtifactStorageModeAWS}})
	require.NoError(t, err)
	owner := collection.Scope{OrganizationID: "fixture-org", ActorID: "fixture-actor", MemberID: "fixture-member"}
	sourceRef := func() pod.InputReference {
		return pod.InputReference{ItemID: uuid.NewString(), Revision: 1, Source: collection.Source{ProductKey: "fixture-key", PublicationID: uuid.NewString(), Version: 1, Kind: "own"}}
	}
	p := pod.Plan{OperationID: uuid.NewString(), Scope: owner, Binding: pod.AccountBinding{ID: "fixture-binding", Revision: "fixture-revision", MerchantID: "36811", ProtocolRevision: pod.ProtocolRevision},
		Template:     pod.TemplateManifest{ParentID: "95146", VariantID: "95147", PrototypeID: "730897612975054849", GroupID: "15261", Type: "FREE", Layers: []pod.EditableLayer{{ID: "730897620537384960", Width: 567, Height: 850, PrintWidth: 1334, PrintHeight: 2000}}, RenderFiles: []pod.RenderFile{{ID: "753068348962332672", Thumbnail: "http://e.sdspod.com/builds?content=test"}}},
		TemplateItem: sourceRef(), Artwork: pod.ArtworkReference{Input: sourceRef(), Version: 1, ActionID: uuid.NewString(), AssetID: "approved-fixture", Hash: collection.Digest("original-artwork"), Bytes: 1200, Width: 100, Height: 150, MediaType: "image/png"}, Transforms: []pod.Transform{{LayerID: "730897620537384960", X: 0.5, Y: 0.5, Scale: 1}}, Name: "Synthetic T-shirt"}
	p.TemplateItem.Source.Kind = "sds_template"
	material := pod.MaterialReceipt{ID: "480953643", FileCode: "pattern.png", URL: "https://cdn.sdspod.com/images1000Thumbs/account/pattern.png?material_id=480953643", Width: 1200, Height: 1799, Hash: p.Artwork.Hash, Name: pod.MaterialName(p.OperationID)}
	intent, _, err := pod.BuildSync(p, material)
	require.NoError(t, err)
	const unused = "https://cdn.sdspod.com/out/123/test/expired.jpg"
	record := pod.FinishedRecord{ID: "70", KeyID: "fixture-finished", MerchantID: intent.MerchantID, TaskID: "80", DesignTaskID: "80", ParentID: intent.ParentID, VariantID: intent.VariantID, PrototypeID: intent.PrototypeID, BuildFinish: true, Status: 2, RenderURLs: []string{unused}}
	qualified, err := pod.QualifyFinished(intent, []pod.Observation{{Finished: record, Design: pod.SavedDesign{FinishedID: record.ID, ParentID: intent.ParentID, VariantID: intent.VariantID, PrototypeID: intent.PrototypeID, GroupID: intent.GroupID, Layers: intent.Layers, RenderFileIDs: intent.RenderFileIDs}, Task: pod.TaskRecord{ID: record.TaskID, Status: 5, Complete: 1, Success: 1, RenderURLs: []string{unused}}}})
	require.NoError(t, err)
	f := qualified.Reference()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	proof := &isolatedPODReceipt{value: PODApprovedRenderReceipt{Owner: owner, OperationID: f.OperationID, MerchantID: f.MerchantID, FinishedID: f.ID, FinishedDigest: f.EvidenceDigest, Slot: 0, ApprovalID: uuid.NewString(), ArtifactID: uuid.NewString(), SHA256: fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), MIME: "image/png", Bytes: int64(b.Len())}}
	adapter, err := NewPODPrivateRenderReader(privatePODFixtureAuth(owner), proof, storage)
	require.NoError(t, err)
	_, err = adapter.ReadVerifiedRender(ctx, owner, qualified, 0)
	require.ErrorIs(t, err, collection.ErrNotFound)
	key := podPrivateRenderKey(proof.value)
	require.NoError(t, storage.PutImmutable(ctx, s3integration.ImmutableObjectPut{Key: key, Data: b.Bytes(), ContentType: proof.value.MIME, SHA256: proof.value.SHA256, SizeBytes: proof.value.Bytes}))
	raw, err := adapter.ReadVerifiedRender(ctx, owner, qualified, 0)
	require.NoError(t, err)
	require.Equal(t, b.Bytes(), raw.Bytes)
	require.Equal(t, proof.value.SHA256, raw.SHA256)
	require.False(t, raw.PublicProductMediaApproved, "private approval is not a license to publish the image")
	receiver := PODShopifyDraftReceiver{Render: adapter}
	_, _, err = receiver.render(ctx, owner, qualified)
	require.ErrorIs(t, err, collection.ErrForbidden, "private asset cannot enter the existing public SourceMedia flow")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/"+bucket+"/"+key, nil)
	require.NoError(t, err)
	resp, err := hc.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	wrong := owner
	wrong.MemberID = "other-member"
	_, err = adapter.ReadVerifiedRender(ctx, wrong, qualified, 0)
	require.ErrorIs(t, err, collection.ErrForbidden)
	_, err = adapter.ReadVerifiedRender(ctx, owner, qualified, 1)
	require.ErrorIs(t, err, collection.ErrConflict)
	proof.value.FinishedDigest = collection.Digest("different finished")
	_, err = adapter.ReadVerifiedRender(ctx, owner, qualified, 0)
	require.ErrorIs(t, err, collection.ErrConflict)
	proof.value.FinishedDigest = f.EvidenceDigest
	proof.replaceOnRead = true
	proof.reads = 0
	_, err = adapter.ReadVerifiedRender(ctx, owner, qualified, 0)
	require.ErrorIs(t, err, collection.ErrConflict)
	proof.replaceOnRead = false
	// Even a privileged fixture replacement at the same path must be rejected
	// by the immutable receipt digest; it cannot become the approved picture.
	changed := bytes.Clone(b.Bytes())
	changed[len(changed)-1] ^= 1
	_, err = client.PutObject(ctx, &sdk.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(changed), ContentType: aws.String(proof.value.MIME)})
	require.NoError(t, err)
	_, err = adapter.ReadVerifiedRender(ctx, owner, qualified, 0)
	require.ErrorIs(t, err, collection.ErrConflict)
}
