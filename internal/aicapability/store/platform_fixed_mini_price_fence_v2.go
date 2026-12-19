package store

import (
	"context"
	"database/sql"
	_ "embed"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

// This fence belongs only to an explicitly admitted fixed Mini Responses
// service. There is no normal startup installer, key access, or paid toggle.
//
//go:embed platform_fixed_mini_price_fence_v2_catalog.sql
var fixedMiniPriceFenceV2Catalog string

const fixedMiniPriceFenceV2Function = "public.lock_platform_fixed_mini_price_head_v2()"

func fixedMiniPriceFenceV2Statement(seal aicapability.FixedMiniPriceFenceV2Seal) string {
	number := func(x uint32) string { return strconv.FormatUint(uint64(x), 10) }
	return strings.NewReplacer("__HEAD_OID__", number(seal.CurrentOID), "__REV_OID__", number(seal.RevisionsOID),
		"__SCHEMA_OID__", number(seal.NamespaceOID), "__VIEW_OID__", number(seal.ViewOID),
		"__SCHEMA_OWNER_OID__", number(seal.SchemaOwnerOID), "__DEFINER_OID__", number(seal.FunctionOwnerOID),
		"__PRICE_OWNER_OID__", number(seal.PriceOwnerOID), "__RUNTIME_OID__", number(seal.RuntimeOID)).
		Replace(strings.TrimSpace(fixedMiniPriceFenceV2Catalog))
}

func fixedMiniPriceFenceV2Body(seal aicapability.FixedMiniPriceFenceV2Seal) string {
	return "DECLARE\n" +
		"  observed pg_catalog.text;\n  accepted pg_catalog.bool;\n" +
		"BEGIN\n" +
		"  IF current_user <> 'fixed_mini_fence_definer' OR session_user <> 'product_agent_runtime' THEN\n" +
		"    RAISE EXCEPTION 'fixed Mini price fence unavailable';\n  END IF;\n" +
		"  LOCK TABLE mini_price_fence_v2.price_head_lock_cell IN ACCESS SHARE MODE;\n" +
		"  SELECT candidate.valid INTO STRICT accepted FROM (\n" + fixedMiniPriceFenceV2Statement(seal) + "\n  ) AS candidate;\n" +
		"  IF accepted IS DISTINCT FROM true THEN RAISE EXCEPTION 'fixed Mini price fence unavailable'; END IF;\n" +
		"  BEGIN\n" +
		"    SELECT revision_id::pg_catalog.text INTO STRICT observed FROM mini_price_fence_v2.price_head_lock_cell FOR SHARE;\n" +
		"    RETURN observed;\n  EXCEPTION WHEN no_data_found THEN RETURN NULL;\n  END;\nEND"
}

// FixedMiniPriceFenceV2Definition returns only the reviewed immutable body and
// exact declaration. The installer must set the dedicated owner and deny PUBLIC
// EXECUTE before commit; obtaining those credentials is outside application startup.
func FixedMiniPriceFenceV2Definition(seal aicapability.FixedMiniPriceFenceV2Seal) (string, error) {
	if !seal.DefinitionReady() {
		return "", errPlatformPriceHeadFence
	}
	return "CREATE FUNCTION " + fixedMiniPriceFenceV2Function + " RETURNS pg_catalog.text " +
		"LANGUAGE plpgsql VOLATILE PARALLEL UNSAFE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $fixed_mini_v2$" +
		fixedMiniPriceFenceV2Body(seal) + "$fixed_mini_v2$", nil
}

func verifyFixedMiniPriceFenceV2Catalog(ctx context.Context, tx *gorm.DB, seal aicapability.FixedMiniPriceFenceV2Seal) error {
	if ctx == nil || tx == nil || tx.Dialector.Name() != "postgres" || !seal.Valid() {
		return errPlatformPriceHeadFence
	}
	var observed struct {
		Valid       bool
		FunctionOID uint32
		Body        string
	}
	// Check the pinned OID, signature, complete source and runtime privileges
	// from the PostgreSQL catalogs, before ever invoking the definer function.
	// A replaced function cannot attest to its own integrity.
	if e := tx.WithContext(ctx).Raw(fixedMiniPriceFenceV2Statement(seal)).Row().
		Scan(&observed.Valid, &observed.FunctionOID, &observed.Body); e != nil ||
		!observed.Valid || observed.FunctionOID != seal.FunctionOID || observed.Body != fixedMiniPriceFenceV2Body(seal) {
		return errPlatformPriceHeadFence
	}
	return nil
}

// VerifyFixedMiniPriceFenceV2Metadata inspects the sealed catalog only. It
// neither executes the price lock function nor adopts the paid runtime role.
// Used when explicitly preparing the existing platform database.
func VerifyFixedMiniPriceFenceV2Metadata(ctx context.Context, tx *gorm.DB, seal aicapability.FixedMiniPriceFenceV2Seal) error {
	if ctx == nil || tx == nil || tx.Dialector.Name() != "postgres" {
		return errPlatformPriceHeadFence
	}
	var primary bool
	if err := tx.WithContext(ctx).Raw("SELECT NOT pg_catalog.pg_is_in_recovery()").Scan(&primary).Error; err != nil || !primary {
		return errPlatformPriceHeadFence
	}
	return verifyFixedMiniPriceFenceV2Catalog(ctx, tx, seal)
}

func (r *GormInvocationRecorder) VerifyFixedMiniPriceFenceV2(ctx context.Context, seal aicapability.FixedMiniPriceFenceV2Seal) error {
	if ctx == nil || r == nil || r.db == nil || !r.sharedPlatformDispatch {
		return errPlatformPriceHeadFence
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if authoritativeInvocationPrimary(tx) != nil || !fixedMiniPriceFenceV2Runtime(tx) {
			return errPlatformPriceHeadFence
		}
		return verifyFixedMiniPriceFenceV2Catalog(ctx, tx, seal)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
}

func fixedMiniPriceFenceV2Runtime(tx *gorm.DB) bool {
	var roleOK bool
	return tx.Raw("SELECT current_user='product_agent_runtime' AND current_user=session_user").Scan(&roleOK).Error == nil && roleOK
}

// requireFixedMiniPriceFenceV2 is called in the payer-then-channel transaction
// before claiming the original invocation slot. The definer's actual row lock
// serializes native price publication; no row lock extends to provider I/O.
func requireFixedMiniPriceFenceV2(ctx context.Context, tx *gorm.DB, expected string, seal aicapability.FixedMiniPriceFenceV2Seal) error {
	if ctx == nil || tx == nil || expected == "" || !fixedMiniPriceFenceV2Runtime(tx) || verifyFixedMiniPriceFenceV2Catalog(ctx, tx, seal) != nil {
		return aicapability.ErrSharedPlatformSendStopped
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return aicapability.ErrSharedPlatformSendStopped
	}
	var observed sql.NullString
	if e := tx.WithContext(ctx).Raw("SELECT " + fixedMiniPriceFenceV2Function).Row().Scan(&observed); e != nil || !observed.Valid || observed.String != expected {
		return aicapability.ErrSharedPlatformSendStopped
	}
	return nil
}

func fixedMiniPriceFenceReceiptValid(fenceVersion, promptVersion string) bool {
	return fenceVersion == "" || (fenceVersion == aicapability.OpenAIFixedMiniPriceFenceV2 &&
		promptVersion == aicapability.OpenAIFixedMiniResponsesVersion)
}

func fixedMiniPriceFencePolicy(fact aicapability.InvocationRecord, policy aicapability.OpenAITextProbeBudgetPolicy) bool {
	q := fact.PlatformVerification.OpenAI
	if q.Mini == nil || q.Mini.PriceFenceVersion == "" {
		return policy.FixedMiniPriceFenceV2 == nil
	}
	return q.Purpose == aicapability.OpenAIFixedMiniDiagnosticPurpose &&
		q.Mini.PriceFenceVersion == aicapability.OpenAIFixedMiniPriceFenceV2 &&
		fact.PromptVersion == aicapability.OpenAIFixedMiniResponsesVersion &&
		!policy.RequireResponsesConfirmation && policy.LimitUSD <= aicapability.OpenAIFixedMiniPriceFenceV2LimitUSDMicros &&
		policy.FixedMiniPriceFenceV2 != nil && policy.FixedMiniPriceFenceV2.Valid()
}

func claimOpenAIProbePriceHead(ctx context.Context, tx *gorm.DB, expected string, policy aicapability.OpenAITextProbeBudgetPolicy) error {
	if policy.FixedMiniPriceFenceV2 != nil {
		return requireFixedMiniPriceFenceV2(ctx, tx, expected, *policy.FixedMiniPriceFenceV2)
	}
	return requirePlatformPriceHead(ctx, tx, expected)
}
