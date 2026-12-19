package store

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
)

// PlatformChatLedgerInspection reflects the current catalog and role's
// privileges. The inspection does not lock rows, submit claims or prove a send.
type PlatformChatLedgerInspection struct {
	PrimaryVisible          bool `json:"primaryVisible"`
	SharedSchema            bool `json:"sharedSchema"`
	VerificationBillingMode bool `json:"verificationBillingMode"`
	RuntimeLedgerPrivileges bool `json:"runtimeLedgerPrivileges"`
	PriceHeadFencePrepared  bool `json:"priceHeadFencePrepared"`
}

func InspectPlatformChatLedger(ctx context.Context, db *gorm.DB) PlatformChatLedgerInspection {
	var v PlatformChatLedgerInspection
	if db == nil || db.Dialector.Name() != "postgres" || ctx.Err() != nil {
		return v
	}
	db = db.WithContext(ctx)
	v.PrimaryVisible = authoritativeInvocationPrimary(db) == nil
	if !v.PrimaryVisible {
		return v
	}
	var catalog struct{ RuntimeRole, LedgerPrivileges bool }
	if err := db.Raw(`SELECT current_user='product_agent_runtime' AND current_user=session_user
		AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
		AND NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE member=r.oid OR roleid=r.oid) AS runtime_role,
		has_table_privilege(current_user,'public.ai_invocations','INSERT')
		AND NOT has_column_privilege(current_user,'public.ai_invocations','billing_mode','UPDATE')
		AND NOT EXISTS (SELECT 1 FROM pg_attribute a
		 WHERE a.attrelid=to_regclass('public.ai_invocations') AND a.attnum>0 AND NOT a.attisdropped AND a.attname<>'billing_mode'
		 AND NOT has_column_privilege(current_user,a.attrelid,a.attname,'UPDATE')) AS ledger_privileges
		FROM pg_roles r WHERE r.rolname=current_user`).Scan(&catalog).Error; err == nil {
		v.PriceHeadFencePrepared = catalog.RuntimeRole && VerifyPlatformVerificationPriceFence(ctx, db) == nil
	}
	if recorder, err := NewStartupInvocationRecorder(ctx, db); err == nil {
		v.SharedSchema = recorder.sharedPlatformDispatch
		v.RuntimeLedgerPrivileges = catalog.RuntimeRole && catalog.LedgerPrivileges && recorder.SharedPlatformDispatchPrepared(ctx)
	}
	if mode, err := readInvocationBillingCheck(db); err == nil {
		v.VerificationBillingMode = mode == InvocationPlatformVerificationBillingModeCheck
	}
	return v
}

// InspectRecordedPlatformChatQueue only reports the current local queue under
// the supplied recorded scope. It doesn't infer true provider billing aliases.
func InspectRecordedPlatformChatQueue(ctx context.Context, db *gorm.DB, account string) string {
	if db == nil || ctx.Err() != nil || !credential.ValidID(account) {
		return "unchecked"
	}
	var pending bool
	err := db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM public.ai_invocations WHERE shared_dispatch_account=?
		AND (outcome=? OR settlement_due_at IS NOT NULL OR error_code='probe_usage_bound_exceeded'))`, account, aicapability.InvocationDispatched).Scan(&pending).Error
	switch {
	case err != nil:
		return "unchecked"
	case pending:
		return "pending_or_overrun"
	default:
		return "locally_clear"
	}
}
