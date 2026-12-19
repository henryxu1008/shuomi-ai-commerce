package channelcredentialstore

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"gorm.io/gorm"
)

const createRegistrationVersion = "create-channel-v1"
const renameRegistrationVersion = "rename-channel-v1"

func (s *Store) Registration(ctx context.Context, org, id string) (credential.Registration, error) {
	var result credential.Registration
	if s == nil || ctx == nil || ctx.Err() != nil || !credential.ValidID(org) || !credential.IsRegisteredConnection(id) {
		return result, credential.ErrInvalid
	}
	err := s.db.WithContext(ctx).Table("public.ai_channel_registrations").
		Where("organization_id=? AND connection_id=?", org, id).Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return result, credential.ErrNotFound
	}
	if err != nil || result.OrganizationID != org || result.ConnectionID != id {
		return credential.Registration{}, credential.ErrUnavailable
	}
	return result, nil
}

func (s *Store) Registrations(ctx context.Context, org string) ([]credential.Registration, error) {
	if s == nil || ctx == nil || ctx.Err() != nil || !credential.ValidID(org) {
		return nil, credential.ErrInvalid
	}
	result := []credential.Registration{}
	err := s.db.WithContext(ctx).Table("public.ai_channel_registrations").
		Where("organization_id=?", org).Order("connection_id").Limit(129).Find(&result).Error
	if err != nil || len(result) > 128 {
		return nil, credential.ErrUnavailable
	}
	return result, nil
}

// InstallRegistrations is an explicit additive Run DB owner operation.
func InstallRegistrations(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || ctx.Err() != nil || db == nil || db.Dialector.Name() != "postgres" {
		return credential.ErrUnavailable
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner bool
		err := tx.Raw(`SELECT current_user='product_agent_owner' AND current_schema()='public'
 AND EXISTS(SELECT 1 FROM pg_class WHERE oid=to_regclass('public.ai_channel_connections')
 AND relkind='r' AND relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user))`).Scan(&owner).Error
		if err != nil || !owner {
			return credential.ErrUnavailable
		}
		return tx.Exec(`CREATE TABLE public.ai_channel_registrations (
 organization_id varchar(128) NOT NULL,
 connection_id varchar(128) NOT NULL,
 template varchar(128) NOT NULL CHECK (template IN ('openai-mini-v1','openai-compatible-mini-v1','grsai-product-image-v1')),
 name varchar(128) NOT NULL CHECK (length(name)>0),
 revision bigint NOT NULL CHECK (revision>0),
 PRIMARY KEY (organization_id, connection_id),
 FOREIGN KEY (organization_id, connection_id) REFERENCES public.ai_channel_connections(organization_id, connection_id)
)`).Error
	})
}

func EnableGRSaiImageRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateGRSaiImage)
}

func EnableToAPIsImageRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateGRSaiImage|templateToAPIsImage)
}

func EnablePlatformGRSaiImageRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templatePlatformGRSaiImage)
}

func EnableGRSaiResponsesRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateGRSaiResponses)
}

func EnableOpenAIResponsesRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateOpenAIResponses)
}

func EnableBailianResponsesRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateBailianResponses)
}

// EnableProviderPresetRegistration expands storage only. A caller must still
// provide the trusted, exact set of scopes to the existing credential manager.
func EnableProviderPresetRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateProviderPresets)
}

func ProviderPresetRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateProviderPresets != 0
}

func EnablePlatformTextSetupRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templatePlatformTextSetup)
}

func PlatformTextSetupRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templatePlatformTextSetup != 0
}

func EnableEnterpriseBailianCatalogRegistration(ctx context.Context, db *gorm.DB) (bool, error) {
	return enableRegistrationTemplates(ctx, db, templateEnterpriseBailianCatalog)
}

func EnterpriseBailianCatalogRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateEnterpriseBailianCatalog != 0
}

const (
	templateGRSaiImage = 1 << iota
	templateToAPIsImage
	templateGRSaiResponses
	templateOpenAIResponses
	templateBailianResponses
	templatePlatformGRSaiImage
	templateProviderPresets
	templatePlatformTextSetup
	templateEnterpriseBailianCatalog
)

func registrationTemplateList(mask int) string {
	templates := []string{"'openai-mini-v1'", "'openai-compatible-mini-v1'"}
	if mask&templateGRSaiImage != 0 {
		templates = append(templates, "'grsai-product-image-v1'")
	}
	if mask&templateToAPIsImage != 0 {
		templates = append(templates, "'toapis-product-image-v1'")
	}
	if mask&templateGRSaiResponses != 0 {
		templates = append(templates, "'grsai-responses-v1'")
	}
	if mask&templateOpenAIResponses != 0 {
		templates = append(templates, "'openai-responses-v1'")
	}
	if mask&templateBailianResponses != 0 {
		templates = append(templates, "'bailian-responses-v1'")
	}
	if mask&templatePlatformGRSaiImage != 0 {
		templates = append(templates, "'"+credential.PlatformGRSaiImageTemplate+"'")
	}
	if mask&templateProviderPresets != 0 {
		for _, template := range providerpreset.Templates() {
			templates = append(templates, "'"+template+"'")
		}
	}
	if mask&templatePlatformTextSetup != 0 {
		for _, template := range providerpreset.PlatformTextSetupTemplates() {
			templates = append(templates, "'"+template+"'")
		}
	}
	if mask&templateEnterpriseBailianCatalog != 0 {
		templates = append(templates, "'"+credential.EnterpriseBailianCatalog+"'")
	}
	return strings.Join(templates, ",")
}

func installedRegistrationTemplates(ctx context.Context, db *gorm.DB) (int, error) {
	definition, err := registrationTemplateConstraint(ctx, db)
	if err != nil {
		return 0, err
	}
	for mask := 0; mask < templateEnterpriseBailianCatalog<<1; mask++ {
		if mask&templateToAPIsImage != 0 && mask&templateGRSaiImage == 0 {
			continue
		}
		if definition == "CHECKtemplate=ANYARRAY["+registrationTemplateList(mask)+"]" {
			return mask, nil
		}
	}
	return 0, credential.ErrUnavailable
}

// Only the explicit schema owner can widen the known template constraint.
func enableRegistrationTemplates(ctx context.Context, db *gorm.DB, extra int) (bool, error) {
	if ctx == nil || ctx.Err() != nil || db == nil || db.Dialector.Name() != "postgres" {
		return false, credential.ErrUnavailable
	}
	updated := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owner bool
		if err := tx.Raw(`SELECT current_user='product_agent_owner' AND current_schema()='public'`).Scan(&owner).Error; err != nil || !owner {
			return credential.ErrUnavailable
		}
		if err := tx.Exec(`LOCK TABLE public.ai_channel_registrations IN ACCESS EXCLUSIVE MODE`).Error; err != nil {
			return err
		}
		existing, err := installedRegistrationTemplates(ctx, tx)
		if err != nil || existing&extra == extra {
			return err
		}
		err = tx.Exec(`ALTER TABLE public.ai_channel_registrations
DROP CONSTRAINT ai_channel_registrations_template_check,
ADD CONSTRAINT ai_channel_registrations_template_check CHECK (template IN (` + registrationTemplateList(existing|extra) + `))`).Error
		updated = err == nil
		return err
	})
	return updated && err == nil, err
}

func GRSaiImageRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateGRSaiImage != 0
}

func ToAPIsImageRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateToAPIsImage != 0
}

func PlatformGRSaiImageRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templatePlatformGRSaiImage != 0
}

func GRSaiResponsesRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateGRSaiResponses != 0
}
func OpenAIResponsesRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateOpenAIResponses != 0
}

func BailianResponsesRegistrationEnabled(ctx context.Context, db *gorm.DB) bool {
	state, err := installedRegistrationTemplates(ctx, db)
	return err == nil && state&templateBailianResponses != 0
}

var registrationQuotedLiteral = regexp.MustCompile("'[^']*'")
var registrationTemplateLiteral = regexp.MustCompile("^'[a-z0-9-]+'$")

func registrationTemplateConstraint(ctx context.Context, db *gorm.DB) (string, error) {
	if ctx == nil || ctx.Err() != nil || db == nil || db.Dialector.Name() != "postgres" {
		return "", credential.ErrUnavailable
	}
	var definition string
	q := db.WithContext(ctx).Raw(`SELECT pg_get_constraintdef(c.oid) FROM pg_constraint c
JOIN pg_class t ON t.oid=c.conrelid
WHERE t.oid=to_regclass('public.ai_channel_registrations') AND t.relkind='r' AND t.relpersistence='p'
AND pg_get_userbyid(t.relowner)='product_agent_owner'
AND c.conname='ai_channel_registrations_template_check' AND c.contype='c' AND c.convalidated AND NOT c.connoinherit
AND c.conkey=ARRAY[(SELECT attnum FROM pg_attribute WHERE attrelid=t.oid AND attname='template' AND NOT attisdropped)]`).Scan(&definition)
	if q.Error != nil || q.RowsAffected != 1 {
		return "", credential.ErrUnavailable
	}
	// Do not turn noncanonical literal spellings into an approved template
	// during normalization of PostgreSQL CHECK formatting.
	for _, literal := range registrationQuotedLiteral.FindAllString(definition, -1) {
		if !registrationTemplateLiteral.MatchString(literal) {
			return "", credential.ErrUnavailable
		}
	}
	return strings.NewReplacer("::character varying", "", "::text[]", "", "::text", "", "(", "", ")", "", " ", "").Replace(definition), nil
}

func (s *Store) CreateRegistration(ctx context.Context, command credential.RegistrationCommand) (credential.RegistrationResult, error) {
	var result credential.RegistrationResult
	if command.Validate() != nil {
		return result, credential.ErrInvalid
	}
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil {
		return result, credential.ErrUnavailable
	}
	// Keep the representation explicit. Embedded identity fields must not
	// shadow each other in the serialized HMAC envelope.
	c := command.Command
	fingerprint, err := s.protection.fingerprint(createRegistrationVersion, struct {
		Connection   credential.Command
		Registration credential.Registration
	}{c, command.Registration}, c.Secret)
	if err != nil {
		return result, err
	}
	err = s.commandTransaction(ctx, c, fingerprint, createRegistrationVersion+":", func(tx *gorm.DB) (any, error) {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "channel-registration-org:"+c.OrganizationID).Error != nil {
			return nil, credential.ErrUnavailable
		}
		var count int64
		if tx.Table("public.ai_channel_registrations").Where("organization_id=?", c.OrganizationID).Count(&count).Error != nil {
			return nil, credential.ErrUnavailable
		}
		if count >= 128 {
			return nil, credential.ErrRegistrationLimit
		}
		m, err := s.writeConnection(tx, c)
		if err != nil {
			return nil, err
		}
		if err := tx.Table("public.ai_channel_registrations").Create(&command.Registration).Error; err != nil {
			return nil, credential.ErrUnavailable
		}
		result = credential.NewRegistrationResult(command.Registration, m)
		if !result.PresetIdentityValid() {
			return nil, credential.ErrUnavailable
		}
		return result, nil
	}, func(row ReceiptRow) error {
		var err error
		result, err = decodeRegistrationReceipt(row, c.OrganizationID)
		if err == nil {
			if _, preset := providerpreset.Lookup(command.Registration.Template); preset && result.Registration != command.Registration {
				return credential.ErrUnavailable
			}
		}
		return err
	})
	if err != nil {
		return credential.RegistrationResult{}, err
	}
	return result, nil
}

func (s *Store) RegistrationReceipt(ctx context.Context, org, actor, key string) (credential.RegistrationResult, error) {
	if s == nil || ctx == nil || ctx.Err() != nil || !credential.ValidID(org) || !credential.ValidID(actor) || !credential.ValidID(key) {
		return credential.RegistrationResult{}, credential.ErrUnavailable
	}
	row, err := commandReceipt(s.db.WithContext(ctx), org, actor, key, "", createRegistrationVersion+":")
	if err != nil {
		return credential.RegistrationResult{}, err
	}
	return decodeRegistrationReceipt(row, org)
}

func decodeRegistrationReceipt(row ReceiptRow, org string) (credential.RegistrationResult, error) {
	var result credential.RegistrationResult
	if len(row.Payload) > 16384 || json.Unmarshal(row.Payload, &result) != nil ||
		result.Registration.OrganizationID != org || result.Connection.OrganizationID != org ||
		!credential.IsRegisteredConnection(result.Registration.ConnectionID) ||
		result.Registration.ConnectionID != result.Connection.ConnectionID ||
		result.Registration.Revision != 1 || result.Connection.Revision != 1 ||
		!result.Connection.KeyPresent || !result.Connection.Enabled || !result.PresetIdentityValid() {
		return credential.RegistrationResult{}, credential.ErrUnavailable
	}
	return result, nil
}

func (s *Store) RenameRegistration(ctx context.Context, cmd credential.RenameRegistrationCommand) (credential.Registration, error) {
	var result credential.Registration
	if cmd.OrganizationID == credential.PlatformOwner || !credential.ValidID(cmd.OrganizationID) || !credential.ValidID(cmd.ActorID) || !credential.ValidID(cmd.RequestKey) ||
		!credential.IsRegisteredConnection(cmd.ConnectionID) || !validRenameInput(cmd.Input) {
		return result, credential.ErrInvalid
	}
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil {
		return result, credential.ErrUnavailable
	}
	fingerprint, err := s.protection.fingerprint(renameRegistrationVersion, cmd, "")
	if err != nil {
		return result, err
	}
	key := credential.Command{OrganizationID: cmd.OrganizationID, ActorID: cmd.ActorID, Key: cmd.RequestKey, ConnectionID: cmd.ConnectionID}
	err = s.commandTransaction(ctx, key, fingerprint, renameRegistrationVersion+":", func(tx *gorm.DB) (any, error) {
		var err error
		result, err = renameRegistrationInTransaction(tx, cmd.OrganizationID, cmd.ConnectionID, cmd.Input, nil)
		return result, err
	}, func(row ReceiptRow) error {
		var err error
		result, err = decodeRenameReceipt(row, cmd.OrganizationID)
		return err
	})
	if err != nil {
		return credential.Registration{}, err
	}
	return result, nil
}

func validRenameInput(input credential.RenameRegistrationInput) bool {
	return credential.ValidID(input.Name) && input.ExpectedRevision >= 1 && input.ExpectedRevision < 1<<62
}

func renameRegistrationInTransaction(tx *gorm.DB, org, connection string, input credential.RenameRegistrationInput, fence func(context.Context) error) (credential.Registration, error) {
	local := &Store{db: tx}
	ctx := tx.Statement.Context
	result, err := local.Registration(ctx, org, connection)
	if err != nil {
		return credential.Registration{}, err
	}
	if result.Revision != input.ExpectedRevision {
		return credential.Registration{}, credential.ErrConflict
	}
	if fence != nil {
		if err := fence(ctx); err != nil {
			return credential.Registration{}, err
		}
	}
	result.Name, result.Revision = input.Name, result.Revision+1
	write := tx.Table("public.ai_channel_registrations").Where("organization_id=? AND connection_id=? AND revision=?",
		org, connection, input.ExpectedRevision).Updates(map[string]any{"name": result.Name, "revision": result.Revision})
	if write.Error != nil || write.RowsAffected != 1 {
		return credential.Registration{}, credential.ErrUnavailable
	}
	return result, nil
}

func (s *Store) RenameReceipt(ctx context.Context, org, actor, key string) (credential.Registration, error) {
	if s == nil || ctx == nil || ctx.Err() != nil || org == credential.PlatformOwner || !credential.ValidID(org) || !credential.ValidID(actor) || !credential.ValidID(key) {
		return credential.Registration{}, credential.ErrUnavailable
	}
	row, err := commandReceipt(s.db.WithContext(ctx), org, actor, key, "", renameRegistrationVersion+":")
	if err != nil {
		return credential.Registration{}, err
	}
	return decodeRenameReceipt(row, org)
}

func decodeRenameReceipt(row ReceiptRow, org string) (credential.Registration, error) {
	var result credential.Registration
	if len(row.Payload) > 16384 || json.Unmarshal(row.Payload, &result) != nil ||
		result.OrganizationID != org || !credential.IsRegisteredConnection(result.ConnectionID) ||
		!credential.ValidID(result.Name) || result.Revision < 2 {
		return credential.Registration{}, credential.ErrUnavailable
	}
	return result, nil
}
