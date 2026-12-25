package podpersistence

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const SupplierBindingTable = "product_pod_supplier_connections"
const supplierMetadataColumns = "organization_id,provider,account_id,revision,configured,updated_at,config_operation_id,config_action,config_actor,config_member,config_expected_revision,test_operation_id,test_actor,test_member,test_state,test_revision,test_generation,test_started_at,verified_revision,verified_at,evidence_sha256"

// Explicit Product schema preparation only. Serving code never installs or
// migrates this independently bounded connection table.
func InstallSupplierBindingSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return pod.ErrUnavailable
	}
	return db.Exec(`
 CREATE TABLE IF NOT EXISTS public.product_pod_supplier_connections (
  organization_id varchar(128) NOT NULL,
  provider varchar(16) NOT NULL CHECK(provider IN ('printify','printkk')),
  account_id uuid NOT NULL UNIQUE,
  revision bigint NOT NULL CHECK(revision>0),
  configured boolean NOT NULL,
  key_id varchar(128) NOT NULL,
  ciphertext varchar(16384) NOT NULL,
  updated_at timestamptz NOT NULL,
  config_operation_id uuid NOT NULL,
  config_action varchar(16) NOT NULL CHECK(config_action IN ('save','disconnect')),
  config_actor varchar(128) NOT NULL,
  config_member varchar(128) NOT NULL,
  config_expected_revision bigint NOT NULL CHECK(config_expected_revision=revision-1),
  test_operation_id varchar(36) NOT NULL,
  test_actor varchar(128) NOT NULL,
  test_member varchar(128) NOT NULL,
  test_state varchar(16) NOT NULL CHECK(test_state IN ('','checking','failed','verified')),
  test_revision bigint NOT NULL, test_generation bigint NOT NULL,
  test_started_at timestamptz NOT NULL,
  verified_revision bigint NOT NULL, verified_at timestamptz NOT NULL,
  evidence_sha256 varchar(64) NOT NULL,
  PRIMARY KEY(organization_id,provider),
  CONSTRAINT pod_supplier_sealed CHECK((configured AND config_action='save' AND key_id<>'' AND ciphertext<>'') OR (NOT configured AND config_action='disconnect' AND key_id='' AND ciphertext='')),
  CONSTRAINT pod_supplier_test CHECK((test_state='' AND test_operation_id='' AND test_actor='' AND test_member='' AND test_revision=0 AND test_generation=0 AND verified_revision=0) OR (configured AND test_state<>'' AND test_operation_id<>'' AND test_actor<>'' AND test_member<>'' AND test_revision=revision AND test_generation>0)),
  CONSTRAINT pod_supplier_proof CHECK((verified_revision=0 AND evidence_sha256='' AND test_state<>'verified') OR (configured AND verified_revision=revision AND test_state='verified' AND evidence_sha256 ~ '^[0-9a-f]{64}$'))
 );`).Error
}
func VerifySupplierBindingSchema(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return pod.ErrUnavailable
	}
	if db.WithContext(ctx).Exec("SELECT "+supplierMetadataColumns+",key_id,ciphertext FROM public."+SupplierBindingTable+" LIMIT 0").Error != nil {
		return pod.ErrUnavailable
	}
	columns := map[string]string{
		"organization_id":          "character varying(128)",
		"provider":                 "character varying(16)",
		"account_id":               "uuid",
		"revision":                 "bigint",
		"configured":               "boolean",
		"key_id":                   "character varying(128)",
		"ciphertext":               "character varying(16384)",
		"updated_at":               "timestamp with time zone",
		"config_operation_id":      "uuid",
		"config_action":            "character varying(16)",
		"config_actor":             "character varying(128)",
		"config_member":            "character varying(128)",
		"config_expected_revision": "bigint",
		"test_operation_id":        "character varying(36)",
		"test_actor":               "character varying(128)",
		"test_member":              "character varying(128)",
		"test_state":               "character varying(16)",
		"test_revision":            "bigint",
		"test_generation":          "bigint",
		"test_started_at":          "timestamp with time zone",
		"verified_revision":        "bigint",
		"verified_at":              "timestamp with time zone",
		"evidence_sha256":          "character varying(64)",
	}
	var actual []struct {
		Name, Type           string
		Required, HasDefault bool
	}
	if db.WithContext(ctx).Raw(`SELECT attname AS name,format_type(atttypid,atttypmod) AS type,attnotnull AS required,atthasdef AS has_default FROM pg_attribute WHERE attrelid=to_regclass('public.product_pod_supplier_connections') AND attnum>0 AND NOT attisdropped`).Scan(&actual).Error != nil || len(actual) != len(columns) {
		return pod.ErrUnavailable
	}
	for _, a := range actual {
		if columns[a.Name] != a.Type || !a.Required || a.HasDefault {
			return pod.ErrUnavailable
		}
		delete(columns, a.Name)
	}
	expected := map[string]string{
		"pod_supplier_proof":                                   `CHECK ((((verified_revision = 0) AND ((evidence_sha256)::text = ''::text) AND ((test_state)::text <> 'verified'::text)) OR (configured AND (verified_revision = revision) AND ((test_state)::text = 'verified'::text) AND ((evidence_sha256)::text ~ '^[0-9a-f]{64}$'::text))))`,
		"pod_supplier_sealed":                                  `CHECK (((configured AND ((config_action)::text = 'save'::text) AND ((key_id)::text <> ''::text) AND ((ciphertext)::text <> ''::text)) OR ((NOT configured) AND ((config_action)::text = 'disconnect'::text) AND ((key_id)::text = ''::text) AND ((ciphertext)::text = ''::text))))`,
		"pod_supplier_test":                                    `CHECK (((((test_state)::text = ''::text) AND ((test_operation_id)::text = ''::text) AND ((test_actor)::text = ''::text) AND ((test_member)::text = ''::text) AND (test_revision = 0) AND (test_generation = 0) AND (verified_revision = 0)) OR (configured AND ((test_state)::text <> ''::text) AND ((test_operation_id)::text <> ''::text) AND ((test_actor)::text <> ''::text) AND ((test_member)::text <> ''::text) AND (test_revision = revision) AND (test_generation > 0))))`,
		"product_pod_supplier_connections_account_id_key":      `UNIQUE (account_id)`,
		"product_pod_supplier_connections_check":               `CHECK ((config_expected_revision = (revision - 1)))`,
		"product_pod_supplier_connections_config_action_check": `CHECK (((config_action)::text = ANY ((ARRAY['save'::character varying, 'disconnect'::character varying])::text[])))`,
		"product_pod_supplier_connections_pkey":                `PRIMARY KEY (organization_id, provider)`,
		"product_pod_supplier_connections_provider_check":      `CHECK (((provider)::text = ANY ((ARRAY['printify'::character varying, 'printkk'::character varying])::text[])))`,
		"product_pod_supplier_connections_revision_check":      `CHECK ((revision > 0))`,
		"product_pod_supplier_connections_test_state_check":    `CHECK (((test_state)::text = ANY ((ARRAY[''::character varying, 'checking'::character varying, 'failed'::character varying, 'verified'::character varying])::text[])))`,
	}
	var constraints []struct {
		Name, Definition  string
		Valid, Deferrable bool
	}
	if db.WithContext(ctx).Raw(`SELECT conname AS name,pg_get_constraintdef(oid) AS definition,convalidated AS valid,condeferrable AS deferrable FROM pg_constraint WHERE conrelid=to_regclass('public.product_pod_supplier_connections')`).Scan(&constraints).Error != nil || len(constraints) != len(expected) {
		return pod.ErrUnavailable
	}
	for _, c := range constraints {
		want, ok := expected[c.Name]
		if !ok || !c.Valid || c.Deferrable || !pgschema.SchemaConstraintEqual(c.Definition, want) {
			return pod.ErrUnavailable
		}
		delete(expected, c.Name)
	}
	return nil
}

type SupplierBindingRepository struct{ db *gorm.DB }

func NewSupplierBindingRepository(ctx context.Context, db *gorm.DB) (*SupplierBindingRepository, error) {
	if VerifySupplierBindingSchema(ctx, db) != nil {
		return nil, pod.ErrUnavailable
	}
	// Never include credentials, sealed payloads or SQL request parameters in
	// database logging for this owner; failures are returned as domain codes.
	return &SupplierBindingRepository{db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})}, nil
}
func validBindingScope(org, provider string) bool {
	return authidentity.IsBoundedIdentifier(org) && pod.ValidCatalogProvider(provider)
}
func readSupplierBinding(db *gorm.DB, org, provider string, sealed bool) (pod.SupplierBinding, error) {
	var row pod.SupplierBinding
	columns := supplierMetadataColumns
	if sealed {
		columns += ",key_id,ciphertext"
	}
	result := db.Table("public."+SupplierBindingTable).Select(columns).Where("organization_id=? AND provider=?", org, provider).Take(&row)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return pod.SupplierBinding{}, pod.ErrNotFound
	}
	if result.Error != nil || row.OrganizationID != org || row.Provider != provider || row.ValidateMetadata() != nil || sealed && row.ValidateSealed() != nil {
		return pod.SupplierBinding{}, pod.ErrUnavailable
	}
	return row, nil
}
func (r *SupplierBindingRepository) ReadBinding(ctx context.Context, org, provider string, sealed bool) (pod.SupplierBinding, error) {
	if r == nil || ctx == nil || !validBindingScope(org, provider) {
		return pod.SupplierBinding{}, pod.ErrInvalid
	}
	return readSupplierBinding(r.db.WithContext(ctx), org, provider, sealed)
}
func (r *SupplierBindingRepository) ChangeBinding(ctx context.Context, org, provider string, change func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error) {
	return r.changeBinding(ctx, org, provider, true, change)
}
func (r *SupplierBindingRepository) ChangeBindingTest(ctx context.Context, org, provider string, change func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error) {
	return r.changeBinding(ctx, org, provider, false, change)
}
func (r *SupplierBindingRepository) changeBinding(ctx context.Context, org, provider string, sealed bool, change func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error) {
	var zero pod.SupplierBinding
	if r == nil || ctx == nil || !validBindingScope(org, provider) || change == nil {
		return zero, pod.ErrInvalid
	}
	tx := r.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return zero, pod.ErrUnavailable
	}
	defer tx.Rollback()
	// Serialize creation as well as updates for only this enterprise/provider;
	// one row and a revision fence, with no new credential operation table.
	if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "pod-supplier-binding:"+org+":"+provider).Error != nil {
		return zero, pod.ErrUnavailable
	}
	old, e := readSupplierBinding(tx, org, provider, sealed)
	if e != nil && !errors.Is(e, pod.ErrNotFound) {
		return zero, e
	}
	next, mutate, e := change(old)
	if e != nil {
		return zero, e
	}
	if next.OrganizationID != org || next.Provider != provider || next.ValidateMetadata() != nil || sealed && next.ValidateSealed() != nil {
		return zero, pod.ErrUnavailable
	}
	if mutate {
		var result *gorm.DB
		if !sealed {
			if old.AccountID == "" || next.AccountID != old.AccountID || next.Revision != old.Revision {
				return zero, pod.ErrConflict
			}
			result = tx.Table("public."+SupplierBindingTable).Where("organization_id=? AND provider=? AND revision=?", org, provider, old.Revision).Select("test_operation_id", "test_actor", "test_member", "test_state", "test_revision", "test_generation", "test_started_at", "verified_revision", "verified_at", "evidence_sha256").UpdateColumns(&next)
		} else if old.AccountID == "" {
			result = tx.Table("public." + SupplierBindingTable).Create(&next)
		} else {
			if next.AccountID != old.AccountID || next.Revision-old.Revision != 1 {
				return zero, pod.ErrConflict
			}
			result = tx.Table("public."+SupplierBindingTable).Where("organization_id=? AND provider=? AND revision=?", org, provider, old.Revision).Select("*").UpdateColumns(&next)
		}
		if result.Error != nil || result.RowsAffected != 1 {
			return zero, pod.ErrUnavailable
		}
	}
	if tx.Commit().Error != nil {
		return zero, pod.ErrUnknown
	}
	return next, nil
}
