//go:build integration

package assetpersistence

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type isolatedGalleryProof struct {
	basis asset.GalleryBasis
	raw   []byte
}

func (s isolatedGalleryProof) ResolveGallerySources(_ context.Context, scope asset.GalleryScope) (asset.GalleryBasis, error) {
	if scope != s.basis.Source.Scope {
		return asset.GalleryBasis{}, asset.ErrGalleryNotFound
	}
	return s.basis, nil
}
func (s isolatedGalleryProof) AuthorizeGalleryHistory(_ context.Context, src asset.GallerySource) error {
	if src != s.basis.Source {
		return asset.ErrGalleryNotFound
	}
	return nil
}
func (p isolatedGalleryProof) AuthorizeGalleryRecovery(ctx context.Context, s asset.GallerySource) error {
	return p.AuthorizeGalleryHistory(ctx, s)
}

func (s isolatedGalleryProof) ReadGalleryMaterial(_ context.Context, src asset.GallerySource, _ asset.GalleryInput) ([]byte, error) {
	if src != s.basis.Source {
		return nil, asset.ErrGalleryNotFound
	}
	return s.raw, nil
}

type isolatedGalleryObjects struct {
	mu                      sync.Mutex
	reserves, puts, settles int
	files                   map[string][]byte
}

func (s *isolatedGalleryObjects) ReadGalleryArchive(_ context.Context, g asset.GalleryRecord) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.files[g.ObjectKey()]
	if !ok {
		return nil, asset.ErrDeliveryObjectMissing
	}
	return bytes.Clone(raw), nil
}
func (s *isolatedGalleryObjects) ReserveGalleryArchive(_ context.Context, g asset.GalleryRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !g.Claimed {
		return asset.ErrGalleryInput
	}
	s.reserves++
	return nil
}
func (s *isolatedGalleryObjects) PublishGalleryArchive(_ context.Context, g asset.GalleryRecord, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.files[g.ObjectKey()]; ok {
		return asset.ErrGalleryChanged
	}
	s.files[g.ObjectKey()] = bytes.Clone(b)
	s.puts++
	return nil
}
func (s *isolatedGalleryObjects) ConfirmGalleryArchive(context.Context, asset.GalleryRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settles++
	return nil
}
func (s *isolatedGalleryObjects) CloseUnstartedGalleryArchive(context.Context, asset.GalleryRecord) error {
	return nil
}
func TestChatGalleryRuntimeUsesExactScopedCASAndImmutablePayload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	owner, _ := openApprovedAssetPostgres(t, ctx)
	require.NoError(t, InstallSourceApprovalSchema(owner))
	require.NoError(t, InstallChatGallerySchema(ctx, owner))
	require.NoError(t, owner.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated_asset' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, GrantSourceRuntimePermissions(ctx, owner))
	dsn, err := url.Parse(owner.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	dsn.User = url.UserPassword(SourceRuntimeRole, "isolated_asset")
	db, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, VerifySourceRuntimePermissions(ctx, db))
	repo, err := NewChatGalleryRepository(ctx, db)
	require.NoError(t, err)
	scope := asset.GalleryScope{TenantID: "isolated-tenant", ActorID: "seller-a", MemberID: "member-a", ConversationID: uuid.NewString(), MessageID: uuid.NewString()}
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			img.SetNRGBA(x, y, color.NRGBA{156, 105, 70, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	sum := sha256.Sum256(buf.Bytes())
	basis := asset.GalleryBasis{Source: asset.GallerySource{Scope: scope, ProductKey: "selected-product", ItemID: uuid.NewString(), ContextID: uuid.NewString(), ContextKind: asset.ImageDeliverySupplySource, PublicationID: uuid.NewString(), Version: 1}}
	for _, role := range asset.GalleryRoles() {
		basis.Slots = append(basis.Slots, asset.GalleryBasisSlot{Role: role, Input: &asset.GalleryInput{OriginalID: uuid.NewString(), SHA256: hex.EncodeToString(sum[:])}})
	}
	basis.Slots[4].Facts = []asset.GalleryFact{{Label: "Color", Value: "Camel"}}
	mem := &isolatedGalleryObjects{files: map[string][]byte{}}
	svc := asset.GalleryDelivery{Proofs: isolatedGalleryProof{basis, buf.Bytes()}, Records: repo, Objects: mem}
	body := asset.GalleryConfirmRequest{ActionID: uuid.NewString(), BasisDigest: basis.Digest()}
	for _, role := range asset.GalleryRoles() {
		edit := asset.GallerySlotEdit{Role: role}
		if role == asset.GalleryBenefit {
			edit.Copy.Title = "Comfort in the details"
		}
		p, err := svc.Preview(ctx, scope, asset.GalleryPreviewRequest{BasisDigest: body.BasisDigest, Edit: edit})
		require.NoError(t, err)
		body.Slots = append(body.Slots, asset.GalleryReviewSlot{GallerySlotEdit: edit, Digest: p.Digest})
	}
	other := body
	other.ActionID = uuid.NewString()
	var wg sync.WaitGroup
	wg.Add(2)
	in := []asset.GalleryConfirmRequest{body, other}
	result := make([]asset.GalleryRecord, 2)
	fail := make([]error, 2)
	for i := range in {
		go func(i int) { defer wg.Done(); result[i], fail[i] = svc.Confirm(ctx, scope, in[i]) }(i)
	}
	wg.Wait()
	winner := 0
	if fail[0] != nil {
		winner = 1
	}
	require.NoError(t, fail[winner])
	require.ErrorIs(t, fail[1-winner], asset.ErrGalleryChanged)
	first := result[winner]
	require.Equal(t, asset.GalleryReady, first.State)
	require.Equal(t, 1, mem.reserves)
	require.Equal(t, 1, mem.puts)
	require.Equal(t, 1, mem.settles)
	two, _, err := svc.Download(ctx, scope, first.ActionID, []asset.GalleryRole{asset.GalleryMain, asset.GalleryBenefit}, false)
	require.NoError(t, err)
	z, err := zip.NewReader(bytes.NewReader(two), int64(len(two)))
	require.NoError(t, err)
	require.Len(t, z.File, 2)
	require.Equal(t, "01-main.png", z.File[0].Name)
	require.Equal(t, "03-benefits.png", z.File[1].Name)
	foreign := scope
	foreign.MessageID = uuid.NewString()
	_, err = repo.ReadGalleryAction(ctx, foreign, first.ActionID)
	require.ErrorIs(t, err, asset.ErrGalleryNotFound)
	foreign = scope
	foreign.MemberID = "member-b"
	_, err = repo.ReadGalleryAction(ctx, foreign, first.ActionID)
	require.ErrorIs(t, err, asset.ErrGalleryNotFound)
	require.Error(t, db.Exec(`UPDATE product_chat_gallery_deliveries SET payload_json='{}'`).Error)
	require.Error(t, db.Exec(`UPDATE product_chat_gallery_deliveries SET actor_id='another'`).Error)
	require.Error(t, db.Exec(`DELETE FROM product_chat_gallery_deliveries`).Error)
	require.NoError(t, owner.Exec(`GRANT UPDATE (payload_json) ON product_chat_gallery_deliveries TO supply_asset_runtime`).Error)
	require.Error(t, VerifySourceRuntimePermissions(ctx, db))
	require.NoError(t, owner.Exec(`ALTER TABLE product_chat_gallery_deliveries DROP CONSTRAINT chat_gallery_state_valid`).Error)
	require.NoError(t, owner.Exec(`ALTER TABLE product_chat_gallery_deliveries ADD CONSTRAINT chat_gallery_state_valid CHECK (true)`).Error)
	require.Error(t, VerifyChatGallerySchema(ctx, owner), "a same-name check cannot authorize the schema")
}
