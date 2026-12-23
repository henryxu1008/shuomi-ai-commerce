package aiworkbenchpersistence

import (
	"regexp"
	"strings"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

var roleName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Any membership in either direction can grant inherited access or SET ROLE
// access across the Workbench and another persistence owner.
func hasRoleMembership(db *gorm.DB, role string) (bool, error) {
	var member bool
	err := db.Raw(`SELECT EXISTS (
		SELECT 1 FROM pg_auth_members memberships
		JOIN pg_roles target ON target.oid = memberships.member OR target.oid = memberships.roleid
		WHERE target.rolname = ?)`, role).Scan(&member).Error
	return member, err
}

// Check effective relation privileges, including direct, PUBLIC, and column
// grants. Membership checks alone cannot detect a standalone cross-owner grant.
func hasCrossOwnerRelationPrivilege(db *gorm.DB, role string) (bool, error) {
	var granted bool
	err := db.Raw(`SELECT EXISTS (
		SELECT 1 FROM pg_class relation
		JOIN pg_namespace namespace ON namespace.oid = relation.relnamespace
		WHERE namespace.nspname <> 'ai_workbench'
		  AND namespace.nspname <> 'information_schema'
		  AND namespace.nspname NOT LIKE 'pg\_%' ESCAPE '\'
		  AND (
		    (relation.relkind IN ('r','p','v','m','f') AND (
		      has_table_privilege(?, relation.oid, 'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
		      OR has_any_column_privilege(?, relation.oid, 'SELECT,INSERT,UPDATE,REFERENCES')
		    ))
		    OR (relation.relkind = 'S' AND has_sequence_privilege(?, relation.oid, 'USAGE,SELECT,UPDATE'))
		  )
	)`, role, role, role).Scan(&granted).Error
	return granted, err
}

func validateRuntimeRoleIdentity(db *gorm.DB, role string) error {
	var unsafe bool
	if err := db.Raw(`SELECT rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls FROM pg_roles WHERE rolname=?`, role).Scan(&unsafe).Error; err != nil || unsafe {
		return aiworkbench.ErrInvalid
	}
	if err := db.Raw(`SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='ai_workbench' AND pg_get_userbyid(nspowner)=?) OR EXISTS(SELECT 1 FROM pg_class WHERE relnamespace='ai_workbench'::regnamespace AND pg_get_userbyid(relowner)=?)`, role, role).Scan(&unsafe).Error; err != nil || unsafe {
		return aiworkbench.ErrInvalid
	}
	return nil
}

// The initializer and serving startup use the same bounds. A later grant must
// not silently turn the runtime login into a schema owner or mutation authority.
func validateBoundedWorkbenchPrivileges(db *gorm.DB, role string) error {
	return validateWorkbenchPrivilegesForEdit(db, role, true)
}

func validateWorkbenchPrivilegesForEdit(db *gorm.DB, role string, enable bool) error {
	columns := map[string][]string{
		"conversations":         {"title", "favorite", "lifecycle", "metadata_revision", "next_sequence", "updated_at"},
		"commands":              {"state", "assistant_message_id", "proposal_id", "terminal_digest", "mode", "committed_at", "route_result"},
		"task_action_receipts":  {"state", "error_code", "finished_at"},
		"scheduled_plans":       {"deleted", "state", "revision", "consumed_occurrences", "active_occurrence_id", "updated_at", "registration_state", "rule_start_at", "frequency", "time_zone", "once_at_utc", "local_hour", "local_minute", "local_weekday", "until_utc"},
		"scheduled_occurrences": {"state", "business_task_id", "updated_at", "reason", "reconciliation_digest"},
	}
	if db.Migrator().HasColumn("ai_workbench.conversations", "listing_reference") {
		columns["conversations"] = append(columns["conversations"], "listing_reference")
	}
	turnLayout, err := chatTurnLayout(db)
	if err != nil {
		return err
	}
	if turnLayout == 1 {
		columns["commands"] = append(columns["commands"], "tool_state", "tool_key")
	}
	if enable {
		editable, err := scheduledEditColumnsFor(db)
		if err != nil {
			return err
		}
		columns["scheduled_plans"] = append(columns["scheduled_plans"], editable...)
	}
	tables := []string{"conversations", "metadata_audit", "messages", "commands", "execution_proposals", "business_tasks", "task_action_receipts", "scheduled_plans", "scheduled_occurrences", "scheduled_plan_commands"}
	for _, table := range []string{"project_step_conversations", "project_step_proposal_seals", "message_listing_bindings", "message_listing_stages", "message_own_product_intakes", "own_product_intake_draft_revisions"} {
		if db.Migrator().HasTable("ai_workbench." + table) {
			tables = append(tables, table)
		}
	}
	if db.Migrator().HasTable("ai_workbench.project_plan_drafts") {
		tables = append(tables, "project_plan_drafts")
		columns["project_plan_drafts"] = []string{"state", "generated"}
	}
	if db.Migrator().HasTable("ai_workbench.skill_authoring_drafts") {
		layout, err := authoringLayout(db)
		if err != nil {
			return err
		}
		tables = append(tables, "skill_authoring_drafts")
		columns["skill_authoring_drafts"] = []string{"state", "deadline", "generated", "save_key", "save_digest", "save_content", "saved_skill_id"}
		if layout == 2 {
			columns["skill_authoring_drafts"] = append(columns["skill_authoring_drafts"], "current_revision", "save_format")
		}
	}
	return validateWorkbenchPrivilegeBounds(db, role, tables, columns)
}

func validateWorkbenchPrivilegeBounds(db *gorm.DB, role string, tables []string, mutable map[string][]string) error {
	var unsafe bool
	if err := db.Raw("SELECT has_schema_privilege(?,'ai_workbench','CREATE')", role).Scan(&unsafe).Error; err != nil || unsafe {
		return aiworkbench.ErrInvalid
	}
	var required bool
	if err := db.Raw("SELECT has_schema_privilege(?,'ai_workbench','USAGE')", role).Scan(&required).Error; err != nil || !required {
		return aiworkbench.ErrInvalid
	}
	for _, table := range tables {
		name := "ai_workbench." + table
		for _, privilege := range []string{"SELECT", "INSERT"} {
			if err := db.Raw("SELECT has_table_privilege(?,?,?)", role, name, privilege).Scan(&required).Error; err != nil || !required {
				return aiworkbench.ErrInvalid
			}
		}
		if err := db.Raw("SELECT has_table_privilege(?,?,'DELETE,TRUNCATE,REFERENCES,TRIGGER')", role, name).Scan(&unsafe).Error; err != nil || unsafe {
			return aiworkbench.ErrInvalid
		}
		if _, ok := mutable[table]; !ok {
			if err := db.Raw("SELECT has_any_column_privilege(?,?,'UPDATE')", role, name).Scan(&unsafe).Error; err != nil || unsafe {
				return aiworkbench.ErrInvalid
			}
		}
	}
	for table, columns := range mutable {
		allowed := "'" + strings.Join(columns, "','") + "'"
		query := `SELECT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='ai_workbench.` + table + `'::regclass AND attnum>0 AND NOT attisdropped AND attname NOT IN (` + allowed + `) AND has_column_privilege(?,attrelid,attname,'UPDATE'))`
		if err := db.Raw(query, role).Scan(&unsafe).Error; err != nil || unsafe {
			return aiworkbench.ErrInvalid
		}
		for _, column := range columns {
			if err := db.Raw("SELECT has_column_privilege(?,?,?,'UPDATE')", role, "ai_workbench."+table, column).Scan(&required).Error; err != nil || !required {
				return aiworkbench.ErrInvalid
			}
		}
	}
	return nil
}

// GrantRuntime is initializer-only. The caller creates the restricted role
// separately and uses a privileged, private schema connection for this step.
func GrantRuntime(db *gorm.DB, role string) error {
	if db == nil || db.Dialector.Name() != "postgres" || !roleName.MatchString(role) {
		return aiworkbench.ErrInvalid
	}
	var exists bool
	if err := db.Raw("SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=?)", role).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return aiworkbench.ErrNotFound
	}
	member, err := hasRoleMembership(db, role)
	if err != nil || member {
		return aiworkbench.ErrInvalid
	}
	if err := validateRuntimeRoleIdentity(db, role); err != nil {
		return err
	}
	unsafe, err := hasCrossOwnerRelationPrivilege(db, role)
	if err != nil || unsafe {
		return aiworkbench.ErrInvalid
	}
	quoted := `"` + role + `"`
	editable, err := scheduledEditColumnsFor(db)
	if err != nil {
		return err
	}
	statements := []string{
		"REVOKE ALL ON SCHEMA ai_workbench FROM PUBLIC",
		"REVOKE ALL ON SCHEMA ai_workbench FROM " + quoted,
		"REVOKE ALL ON ALL TABLES IN SCHEMA ai_workbench FROM PUBLIC",
		"REVOKE ALL ON ALL TABLES IN SCHEMA ai_workbench FROM " + quoted,
		"GRANT USAGE ON SCHEMA ai_workbench TO " + quoted,
		"GRANT SELECT, INSERT ON ai_workbench.conversations, ai_workbench.metadata_audit, ai_workbench.messages, ai_workbench.commands, ai_workbench.execution_proposals, ai_workbench.business_tasks, ai_workbench.task_action_receipts, ai_workbench.scheduled_plans, ai_workbench.scheduled_occurrences, ai_workbench.scheduled_plan_commands TO " + quoted,
		"GRANT UPDATE (title, favorite, lifecycle, metadata_revision, next_sequence, updated_at) ON ai_workbench.conversations TO " + quoted,
		"GRANT UPDATE (state, assistant_message_id, proposal_id, terminal_digest, mode, committed_at, route_result) ON ai_workbench.commands TO " + quoted,
		"GRANT UPDATE (state, error_code, finished_at) ON ai_workbench.task_action_receipts TO " + quoted,
		"GRANT UPDATE (task_selection, goal_summary, execution_spec, max_occurrences, per_run_upper_bound_micros, total_upper_bound_micros, deleted, state, revision, consumed_occurrences, active_occurrence_id, updated_at, registration_state, rule_start_at, frequency, time_zone, once_at_utc, local_hour, local_minute, local_weekday, until_utc) ON ai_workbench.scheduled_plans TO " + quoted,
		"GRANT UPDATE (state, business_task_id, updated_at, reason, reconciliation_digest) ON ai_workbench.scheduled_occurrences TO " + quoted,
	}
	if db.Migrator().HasColumn("ai_workbench.conversations", "listing_reference") {
		statements = append(statements, "GRANT UPDATE (listing_reference) ON ai_workbench.conversations TO "+quoted)
	}
	turnLayout, err := chatTurnLayout(db)
	if err != nil {
		return err
	}
	if turnLayout == 1 {
		statements = append(statements, "GRANT UPDATE (tool_state,tool_key) ON ai_workbench.commands TO "+quoted)
	}
	if len(editable) > len(scheduledEditColumns) {
		statements = append(statements, "GRANT UPDATE(report_spec) ON ai_workbench.scheduled_plans TO "+quoted)
	}
	for _, table := range []string{"project_step_conversations", "project_step_proposal_seals", "message_listing_bindings", "message_listing_stages", "message_own_product_intakes", "own_product_intake_draft_revisions"} {
		if db.Migrator().HasTable("ai_workbench." + table) {
			statements = append(statements, "GRANT SELECT, INSERT ON ai_workbench."+table+" TO "+quoted)
		}
	}
	if role == "ai_workbench_runtime" {
		for _, table := range []string{goalSelectionName, goalImageActionName} {
			if db.Migrator().HasTable("ai_workbench." + table) {
				statements = append(statements, "GRANT SELECT, INSERT ON ai_workbench."+table+" TO "+quoted)
			}
		}
	}
	if db.Migrator().HasTable("ai_workbench.project_plan_drafts") {
		statements = append(statements,
			"GRANT SELECT, INSERT ON ai_workbench.project_plan_drafts TO "+quoted,
			"GRANT UPDATE (state, generated) ON ai_workbench.project_plan_drafts TO "+quoted)
	}
	if db.Migrator().HasTable("ai_workbench.skill_authoring_drafts") {
		statements = append(statements,
			"GRANT SELECT, INSERT ON ai_workbench.skill_authoring_drafts TO "+quoted,
			"GRANT UPDATE (state, deadline, generated, current_revision, save_format, save_key, save_digest, save_content, saved_skill_id) ON ai_workbench.skill_authoring_drafts TO "+quoted)
	}
	for _, sql := range statements {
		if err := db.Exec(sql).Error; err != nil {
			return err
		}
	}
	return validateBoundedWorkbenchPrivileges(db, role)
}
