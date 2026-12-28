package routeconfiguration

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
)

func TestEnterpriseReferenceReadsOnlyItsRegisteredModel(t *testing.T) {
	const org, conn = "org", "uc-11111111-1111-8111-8111-111111111111"
	meta := cred.Metadata{OrganizationID: org, ConnectionID: conn, Revision: 5, Provider: "openai", Region: "global", Account: "default", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true}.WithIdentity()
	a := &scopedDirectoryAccount{meta: meta, reg: cred.Registration{OrganizationID: org, ConnectionID: conn, Template: cred.OfficialMiniTemplate, Name: "account", Revision: 2}}
	f := categoryAccounts{scopedDirectoryStore{org: a}}
	manager, err := cred.NewManagement(f, nil, nil)
	require.NoError(t, err)
	manager = manager.WithRegistrations(f, struct{ cred.RegistrationWriter }{})
	sc := d.OwnedTextDraftScope(org, conn, a.reg.Template)
	drafts := d.EnterpriseBailianModelDrafts{ConnectionID: conn}
	for i := 1; i <= 32; i++ {
		drafts.Models = append(drafts.Models, d.EnterpriseBailianModelDraft{Model: fmt.Sprintf("model-%02d", i), Version: fmt.Sprintf("v%d", i), CredentialRevision: 5})
	}
	drafts.Models[31].Version = "blue.v1" // the first model is v1
	require.True(t, drafts.Valid(conn, "blue.v1"))
	reader := &bailianVerificationFixture{heads: map[d.Scope]d.Revision{sc: {Scope: sc, ID: "blue.v1", SchemaVersion: 1, Payload: d.Payload{EnterpriseBailianCatalogDrafts: &d.EnterpriseBailianCatalogDraftRecord{Drafts: drafts, LastMemberID: "member"}}}}}
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	cat := &SharedCatalog{Catalog: &Catalog{}, Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}
	cfg := TextTestConfig{OwnedText: true, UnifiedText: true, OpenAIEnterpriseText: true, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Version: "policy", Operator: PlatformOpenAITextProbeOperator{Project: "project"}}
	cat.Platform = &PlatformChannels{FixedMiniPurposes: &FixedMiniPurposes{org, conn, 5, "price"}, Management: manager, Reader: reader, ProjectID: "project", Catalog: cat, TextTests: &TextTests{cfg: cfg, ownedCommerceProject: "project", ledger: store.NewGormInvocationRecorder(db)}}
	// Record the actual inputs to the existing evidence reader, including attempted
	// reads which sqlmock rejects. Unrelated rows must never be queried.
	var queries [][]any
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:evidence", func(tx *gorm.DB) {
		queries = append(queries, slices.Clone(tx.Statement.Vars))
	}))
	expectEmpty := func(count int) {
		queries = nil
		for range count {
			mock.ExpectQuery("SELECT .*FROM .*ai_invocations").WillReturnRows(sqlmock.NewRows([]string{"invocation_id"}))
		}
	}
	check := func(t *testing.T, model d.EnterpriseBailianModelDraft, count int) {
		t.Helper()
		require.NoError(t, mock.ExpectationsWereMet())
		require.Len(t, queries, count)
		for _, args := range queries {
			require.Contains(t, args, model.Model)
			require.Contains(t, args, model.Version)
			require.Contains(t, args, meta.Reference)
			require.Contains(t, args, org)
		}
	}
	commerce := func(owner string, m d.EnterpriseBailianModelDraft) d.ModelBindingReference {
		return d.CommerceActionReference(owner, conn, m.Model, m.Version, meta.Reference, m.Model)
	}
	for _, idx := range []int{1, 16, 32} {
		t.Run(fmt.Sprintf("position-%d", idx), func(t *testing.T) {
			model := drafts.Models[idx-1]
			ref := commerce(org, model)
			// No usable evidence. Only this model's current and prior ability apply.
			expectEmpty(2)
			q, err := cat.QualifyOwnedCommerceAction(t.Context(), org, ref)
			require.NoError(t, err)
			check(t, model, 2)
			require.Equal(t, ref, q.Reference)
			require.Equal(t, model.Model, q.Model)
			require.False(t, q.Ready)
		})
	}
	last := drafts.Models[31]
	t.Run("unrelated model evidence unavailable", func(t *testing.T) {
		expectEmpty(2)
		fail := errors.New("unrelated evidence unavailable")
		require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:unrelated", func(tx *gorm.DB) {
			if slices.Contains(tx.Statement.Vars, any(drafts.Models[0].Model)) {
				tx.Error = fail
			}
		}))
		defer db.Callback().Query().Remove("test:unrelated")
		q, err := cat.QualifyOwnedCommerceAction(t.Context(), org, commerce(org, last))
		require.NoError(t, err)
		check(t, last, 2)
		require.Equal(t, last.Model, q.Model)
	})
	t.Run("target evidence unavailable", func(t *testing.T) {
		queries = nil
		mock.ExpectQuery("SELECT .*FROM .*ai_invocations").WillReturnError(errors.New("evidence unavailable"))
		q, err := cat.QualifyOwnedCommerceAction(t.Context(), org, commerce(org, last))
		require.Error(t, err)
		require.False(t, q.Ready)
		check(t, last, 1)
	})
	t.Run("foreign identifier with matching version", func(t *testing.T) {
		expectEmpty(2)
		q, err := cat.QualifyOwnedCommerceAction(t.Context(), org, commerce("other", last))
		require.NoError(t, err)
		check(t, last, 2)
		require.Equal(t, "UNKNOWN", q.Model)
		require.False(t, q.Ready)
	})
	t.Run("missing registration", func(t *testing.T) {
		expectEmpty(0)
		removed := last
		removed.Version = "missing"
		q, err := cat.QualifyOwnedCommerceAction(t.Context(), org, commerce(org, removed))
		require.NoError(t, err)
		check(t, last, 0)
		require.Equal(t, "UNKNOWN", q.Model)
		require.False(t, q.Ready)
	})
	t.Run("ordinary text versions with a common suffix", func(t *testing.T) {
		expectEmpty(1)
		ref := d.OwnedTextReference(org, conn, last.Model, last.Version, "proof")
		q, err := cat.QualifyExplicitText(t.Context(), org, ref)
		require.NoError(t, err)
		check(t, last, 1)
		require.False(t, q.Ready)
	})
}
