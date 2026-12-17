//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type galleryBridgeProofs struct {
	mu                  *sync.RWMutex
	products            map[asset.GalleryScope]galleryBridgeProduct
	removeImageWrite    *atomic.Bool
	removeOriginWitness *atomic.Bool
}
type galleryBridgeProduct struct {
	basis asset.GalleryBasis
	raw   map[string][]byte
	scene []byte
}

func (g galleryBridgeProofs) ResolveGallerySources(_ context.Context, s asset.GalleryScope) (asset.GalleryBasis, error) {
	if g.removeImageWrite.Load() {
		return asset.GalleryBasis{}, asset.ErrGalleryNotFound
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if p, ok := g.products[s]; ok {
		return p.basis, nil
	}
	return asset.GalleryBasis{}, asset.ErrGalleryNotFound
}
func (g galleryBridgeProofs) VerifyGalleryOriginCandidate(_ context.Context, src asset.GallerySource, role asset.GalleryRole, in asset.GalleryInput) bool {
	if g.removeOriginWitness.Load() || role != asset.GalleryScene || in.Candidate == nil {
		return false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	p, ok := g.products[src.Scope]
	if !ok || p.basis.Source != src {
		return false
	}
	for _, slot := range p.basis.Slots {
		if slot.Role == role {
			return matchesGalleryOrigin(in, slot.Input)
		}
	}
	return false
}

func (g galleryBridgeProofs) AuthorizeGalleryHistory(_ context.Context, s asset.GallerySource) error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if p, ok := g.products[s.Scope]; ok && p.basis.Source == s {
		return nil
	}
	return asset.ErrGalleryNotFound
}
func (p galleryBridgeProofs) AuthorizeGalleryRecovery(ctx context.Context, s asset.GallerySource) error {
	verified, err := galleryRecoveryContext(ctx, s.Scope, func(ctx context.Context, _ aiworkbench.Scope, perm string) (context.Context, error) {
		if p.removeImageWrite.Load() && perm == authz.PermissionImageAgentWrite {
			return nil, asset.ErrGalleryNotFound
		}
		return ctx, nil
	})
	if err != nil {
		return err
	}
	return p.AuthorizeGalleryHistory(verified, s)
}

func (g galleryBridgeProofs) ReadGalleryMaterial(_ context.Context, s asset.GallerySource, in asset.GalleryInput) ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	p, ok := g.products[s.Scope]
	if !ok || p.basis.Source != s {
		return nil, asset.ErrGalleryNotFound
	}
	if in.Candidate != nil && len(p.scene) != 0 && in.Candidate.SlotID == "usage_scene" {
		return bytes.Clone(p.scene), nil
	}
	data, ok := p.raw[in.OriginalID]
	if !ok {
		return nil, asset.ErrGalleryNotFound
	}
	return bytes.Clone(data), nil
}

type galleryBridgeObjects struct {
	mu       sync.Mutex
	publish  map[string][]byte
	loseNext bool
}

func (s *galleryBridgeObjects) ReadGalleryArchive(_ context.Context, g asset.GalleryRecord) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.publish[g.ObjectKey()]
	if data == nil {
		return nil, asset.ErrDeliveryObjectMissing
	}
	return bytes.Clone(data), nil
}
func (s *galleryBridgeObjects) ReserveGalleryArchive(context.Context, asset.GalleryRecord) error {
	return nil
}
func (s *galleryBridgeObjects) PublishGalleryArchive(_ context.Context, g asset.GalleryRecord, body []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.publish[g.ObjectKey()]; exists {
		return asset.ErrGalleryChanged
	}
	s.publish[g.ObjectKey()] = bytes.Clone(body)
	if s.loseNext {
		s.loseNext = false
		return asset.ErrGalleryPending
	}
	return nil
}
func (s *galleryBridgeObjects) ConfirmGalleryArchive(context.Context, asset.GalleryRecord) error {
	return nil
}
func (s *galleryBridgeObjects) CloseUnstartedGalleryArchive(context.Context, asset.GalleryRecord) error {
	return nil
}

func galleryBridgeRaw(t *testing.T, role asset.GalleryRole) []byte {
	t.Helper()
	dir := os.Getenv("CHAT_GALLERY_FIXTURE_IMAGES")
	if dir != "" {
		names := map[asset.GalleryRole]string{asset.GalleryMain: "01-hero", asset.GalleryScene: "02-home", asset.GalleryBenefit: "01-hero", asset.GalleryDetail: "04-texture", asset.GallerySpecs: "01-hero"}
		b, err := os.ReadFile(filepath.Join(dir, "final-"+names[role]+".jpg"))
		require.NoError(t, err)
		return b
	}
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(166 + x), uint8(91 + y), uint8(len(role) + 97), 255})
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

// Build the new fixture through the real normal-Chat planner and basis assembler.
// The stored originals, accepted common-photo decisions, and already-approved
// scene bytes are synthetic; no provider is invoked by this fixture.
func galleryBridgeExplicitDetail(t *testing.T, src asset.GallerySource, scenario string, runID string) galleryBridgeProduct {
	t.Helper()
	const mainURL = "https://gallery-origin.invalid/1.jpg"
	const extraURL = "https://gallery-origin.invalid/2.jpg"
	var photos []collection.OwnIntakeImage
	proposal := intake.Proposal{}
	g := savedGallery{Originals: []string{}}
	product := catalog.ProductSnapshot{CategoryPath: []string{"slippers"}, Attributes: []catalog.Attribute{{Name: "Color", Value: "Camel"}}}
	owner := collection.Source{ProductKey: src.ProductKey, PublicationID: src.PublicationID, Version: src.Version}
	p := galleryBridgeProduct{raw: map[string][]byte{}}
	own := map[string]*asset.GalleryInput{}
	add := func(url, role string, raw []byte) {
		sum := sha256.Sum256(raw)
		digest := hex.EncodeToString(sum[:])
		originalID := collection.StableID(src.Scope.TenantID, src.PublicationID, "source-image", url)
		own[url] = &asset.GalleryInput{OriginalID: originalID, SHA256: digest}
		p.raw[originalID] = raw
		photos = append(photos, collection.OwnIntakeImage{Hash: digest, Bytes: int64(len(raw)), URL: url})
		product.Images = append(product.Images, catalog.Image{URL: url, Role: role})
		g.Originals = append(g.Originals, url)
		if !slices.ContainsFunc(proposal.Photos, func(c intake.PhotoChoice) bool { return c.ID == digest }) {
			proposal.Photos = append(proposal.Photos, intake.PhotoChoice{ID: digest, Use: "common"})
		}
	}
	main := galleryBridgeRaw(t, asset.GalleryMain)
	add(mainURL, "main", main)
	advisory := mainURL
	switch scenario {
	case "alias":
		add(extraURL, "additional", main)
		advisory = extraURL
	case "distinct":
		closePhoto := galleryBridgeRaw(t, asset.GalleryDetail)
		require.NotEqual(t, sha256.Sum256(main), sha256.Sum256(closePhoto))
		add(extraURL, "additional", closePhoto)
		advisory = extraURL
	}
	g.Shots = []savedShot{
		{Purpose: "product_identity", Decision: "covered", Image: mainURL},
		{Purpose: "usage_scene", Decision: "recommend", Image: mainURL},
		{Purpose: "key_benefits", Decision: "covered", Image: mainURL},
		{Purpose: "detail_closeup", Decision: "covered", Image: advisory},
	}
	c := workstore.OwnDraftCard{Scope: aiworkbench.Scope{OrganizationID: src.Scope.TenantID, ActorID: src.Scope.ActorID},
		Member: src.Scope.MemberID, Conversation: src.Scope.ConversationID, Message: src.Scope.MessageID}
	plan, err := buildSavedStoryboard(c, owner, product, mainURL, &g, photos, proposal)
	require.NoError(t, err)
	p.scene = galleryBridgeRaw(t, asset.GalleryScene)
	sceneSHA := sha256.Sum256(p.scene)
	candidates := map[string]*asset.GalleryInput{
		"usage_scene": {OriginalID: own[mainURL].OriginalID, SHA256: hex.EncodeToString(sceneSHA[:]),
			Candidate: &asset.GalleryCandidate{RunID: runID, PlanRevision: 1, SlotID: "usage_scene",
				Attempt: 1, AssetID: "synthetic-candidate", ResultDigest: strings.Repeat("6", 64)}},
	}
	p.basis = galleryStoryboardBasis(src, plan, own, candidates)
	require.Nil(t, p.basis.Slots[3].Input, "Normal Chat must not infer a close-up from the advisory shot")
	if scenario == "distinct" {
		require.Len(t, p.basis.DetailChoices(), 1)
	} else {
		require.Empty(t, p.basis.DetailChoices())
	}
	return p
}

// Opt-in local bridge: actual Gin handler, normal BFF, Go layouts/ZIP and
// PostgreSQL record state. Only identity/upstream own candidates and storage
// transport are substituted. No credentials, payment, model or deployed service.
func TestChatGalleryBrowserBridge(t *testing.T) {
	if os.Getenv("SHUOMI_CHAT_GALLERY_HTTP_FIXTURE") != "1" {
		t.Skip("isolated browser bridge is opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("gallerye2e"), tcpostgres.WithUsername("glass"),
		tcpostgres.WithPassword("isolated_gallery_fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	owner, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	pool, err := owner.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, assetstore.InstallSourceApprovalSchema(owner))
	require.NoError(t, assetstore.InstallChatGallerySchema(ctx, owner))
	require.NoError(t, owner.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated_gateway' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, assetstore.GrantSourceRuntimePermissions(ctx, owner))
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	parsed.User = url.UserPassword(assetstore.SourceRuntimeRole, "isolated_gateway")
	writer, err := gorm.Open(postgres.Open(parsed.String()))
	require.NoError(t, err)
	sql, err := writer.DB()
	require.NoError(t, err)
	sql.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = sql.Close() })
	require.NoError(t, assetstore.VerifySourceRuntimePermissions(ctx, writer))
	repo, err := assetstore.NewChatGalleryRepository(ctx, writer)
	require.NoError(t, err)
	wireScope := aiworkbench.Scope{OrganizationID: "org", ActorID: "user"}
	wireIdentity := authidentity.AuthenticatedIdentity{UserID: "user", EffectiveOrganizationID: "org", EffectiveMemberID: "member"}
	id := func(r string) string {
		return fmt.Sprintf("%s-%s-4%s-8%s-%s", strings.Repeat(r, 8), strings.Repeat(r, 4), strings.Repeat(r, 3), strings.Repeat(r, 3), strings.Repeat(r, 12))
	}
	proofs := galleryBridgeProofs{mu: &sync.RWMutex{}, products: map[asset.GalleryScope]galleryBridgeProduct{}, removeImageWrite: &atomic.Bool{}, removeOriginWitness: &atomic.Bool{}}
	for _, pair := range [][2]string{{"2", "3"}, {"6", "7"}, {"a", "b"}, {"c", "d"}} {
		scope := asset.GalleryScope{TenantID: "org", ActorID: "user", MemberID: "member", ConversationID: id(pair[0]), MessageID: id(pair[1])}
		src := asset.GallerySource{Scope: scope, ProductKey: "synthetic-camel-slippers", ItemID: id("1"), ContextKind: asset.ImageDeliveryCollectionSource,
			ContextID: id("1"), PublicationID: id("8"), Version: 1}
		p := galleryBridgeProduct{basis: asset.GalleryBasis{Source: src}, raw: map[string][]byte{}}
		story := pair[0] == "a" || pair[0] == "c"
		if story {
			p.basis.Source.ContextKind, p.basis.Source.ContextID = asset.ImageDeliverySupplySource, id("5")
			p.basis.StoryboardIdentity = strings.Repeat("e", 64)
			p.basis.StoryboardDigest = strings.Repeat("f", 64)
		}
		for _, role := range asset.GalleryRoles() {
			raw := galleryBridgeRaw(t, role)
			name := string(role)
			sum := sha256.Sum256(raw)
			p.raw[name] = raw
			slot := asset.GalleryBasisSlot{Role: role, Input: &asset.GalleryInput{OriginalID: name, SHA256: hex.EncodeToString(sum[:])}}
			if story && role == asset.GalleryScene {
				slot.Input.Candidate = &asset.GalleryCandidate{RunID: id("9"), PlanRevision: 1, SlotID: "usage_scene",
					Attempt: 1, AssetID: "synthetic-candidate", ResultDigest: strings.Repeat("6", 64)}
			}
			if role == asset.GallerySpecs {
				slot.Facts = []asset.GalleryFact{{Label: "Color", Value: "Camel"}, {Label: "Material", Value: "Textile"}}
			}
			if story && (role == asset.GalleryDetail || role == asset.GallerySpecs) {
				slot.Input, slot.Facts = nil, nil
			}
			p.basis.Slots = append(p.basis.Slots, slot)
		}
		proofs.products[scope] = p
	}
	for _, fixture := range []struct{ key, scenario string }{
		{"0", "missing"}, {"1", "alias"}, {"4", "distinct"}, {"5", "missing"}, {"8", "alias"}, {"9", "distinct"},
	} {
		scope := asset.GalleryScope{TenantID: "org", ActorID: "user", MemberID: "member", ConversationID: id(fixture.key), MessageID: id(fixture.key)}
		src := asset.GallerySource{Scope: scope, ProductKey: "synthetic-camel-slippers", ItemID: id("1"), ContextKind: asset.ImageDeliveryCollectionSource,
			ContextID: id("1"), PublicationID: id("8"), Version: 1}
		proofs.products[scope] = galleryBridgeExplicitDetail(t, src, fixture.scenario, id("9"))
	}
	objects := &galleryBridgeObjects{publish: map[string][]byte{}}
	service := asset.GalleryDelivery{Proofs: proofs, Records: repo, Objects: objects}
	app := &aiWorkbenchApplication{chatGallery: &service, galleryStoryboardEnabled: true, chatGalleryCapacity: func(context.Context, int64) (func(), error) { return func() {}, nil }}
	appReadOnly := &aiWorkbenchApplication{chatGallery: &service, chatGalleryCapacity: app.chatGalleryCapacity}
	var storyboardOff atomic.Bool
	router := gin.New()
	router.POST("/__storyboard-mode/:mode", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		switch c.Param("mode") {
		case "off":
			storyboardOff.Store(true)
		case "on":
			storyboardOff.Store(false)
		default:
			c.Status(400)
			return
		}
		c.Status(204)
	})
	stop := make(chan struct{})
	var stopOnce sync.Once
	router.GET("/health", func(c *gin.Context) { c.String(200, "isolated-gallery") })
	router.POST("/__image-write/:permission", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		switch c.Param("permission") {
		case "revoke":
			proofs.removeImageWrite.Store(true)
		case "restore":
			proofs.removeImageWrite.Store(false)
		default:
			c.Status(400)
			return
		}
		c.Status(204)
	})
	router.POST("/__gallery-origin/:state", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		switch c.Param("state") {
		case "unavailable":
			proofs.removeOriginWitness.Store(true)
		case "restore":
			proofs.removeOriginWitness.Store(false)
		default:
			c.Status(400)
			return
		}
		c.Status(204)
	})
	router.POST("/__storage-ack-loss", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		objects.mu.Lock()
		objects.loseNext = true
		objects.mu.Unlock()
		c.Status(204)
	})
	router.POST("/__storyboard-ready/:conversation", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		proofs.mu.Lock()
		defer proofs.mu.Unlock()
		for scope, p := range proofs.products {
			if scope.ConversationID != c.Param("conversation") || p.basis.StoryboardIdentity == "" {
				continue
			}
			p.basis.Slots = slices.Clone(p.basis.Slots)
			raw := p.raw[string(asset.GalleryDetail)]
			sum := sha256.Sum256(raw)
			p.basis.Slots[3].Input = &asset.GalleryInput{OriginalID: string(asset.GalleryDetail), SHA256: hex.EncodeToString(sum[:])}
			proofs.products[scope] = p
			c.Status(204)
			return
		}
		c.Status(404)
	})
	router.POST("/__done", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" {
			c.Status(403)
			return
		}
		c.Status(204)
		stopOnce.Do(func() { close(stop) })
	})
	for _, route := range []struct{ method, path, action string }{
		{"GET", "", "overview"},
		{"GET", "/actions/:action_id", "status"},
		{"POST", "/preview", "preview"},
		{"POST", "/confirm", "confirm"},
		{"POST", "/storyboard-confirm", "storyboard-confirm"},
		{"POST", "/actions/:action_id/recover", "recover"},
		{"GET", "/actions/:action_id/image/:slot", "image"},
		{"GET", "/actions/:action_id/origin/:slot", "origin"},
		{"GET", "/actions/:action_id/zip", "zip"},
	} {
		router.Handle(route.method, chatProductGalleryRoute+route.path, func(c *gin.Context) {
			if c.GetHeader("Authorization") != "Bearer synthetic-offline-only" || !slices.Equal(c.Request.Header.Values("X-Requested-Organization-ID"), []string{"org"}) {
				c.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN"})
				return
			}
			handler := app
			if storyboardOff.Load() {
				handler = appReadOnly
			}
			handler.productGallery(c, authidentity.WithAuthenticatedIdentity(c.Request.Context(), wireIdentity), wireScope, "chat-gallery-"+route.action)
		})
	}
	port := os.Getenv("SHUOMI_CHAT_GALLERY_HTTP_PORT")
	if port == "" {
		port = "32762"
	}
	require.Contains(t, []string{"32762", "32763"}, port)
	address := "127.0.0.1:" + port
	socket, err := net.Listen("tcp", address)
	require.NoError(t, err)
	server := &http.Server{Handler: router, ReadHeaderTimeout: 5 * time.Second}
	failure := make(chan error, 1)
	go func() { failure <- server.Serve(socket) }()
	t.Log("isolated gallery fixture listening on " + address)
	select {
	case <-ctx.Done():
	case <-stop:
	case err := <-failure:
		require.True(t, errors.Is(err, http.ErrServerClosed), "fixture ended unexpectedly: %v", err)
	}
	shutdown, release := context.WithTimeout(context.Background(), 5*time.Second)
	defer release()
	_ = server.Shutdown(shutdown)
}
