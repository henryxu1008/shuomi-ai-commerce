package channelcredentialstore

import (
	"context"
	"encoding/json"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
)

const platformAccountNameVersion = "platform-channel-name-v1"

type platformAccountNameReceipt struct {
	Binding      credential.PlatformAccountNameBinding `json:"binding"`
	Registration credential.Registration               `json:"registration"`
}

func platformAccountNameKey(b credential.PlatformAccountNameBinding) credential.Command {
	return credential.Command{OrganizationID: b.OwnerID, ActorID: b.ActorID, Key: b.RequestKey, ConnectionID: b.ConnectionID}
}

func platformAccountNameFence(authorize func(context.Context) bool) func(context.Context) error {
	return func(ctx context.Context) error {
		if authorize == nil || ctx.Err() != nil || !authorize(ctx) || ctx.Err() != nil {
			return credential.ErrPlatformAccountWriteForbidden
		}
		return nil
	}
}

func (s *Store) RenamePlatformAccount(ctx context.Context, b credential.PlatformAccountNameBinding, input credential.RenameRegistrationInput, authorize func(context.Context) bool) (credential.Registration, error) {
	if !b.Valid() || !validRenameInput(input) {
		return credential.Registration{}, credential.ErrInvalid
	}
	if s == nil || s.protection == nil || ctx == nil || ctx.Err() != nil {
		return credential.Registration{}, credential.ErrUnavailable
	}
	fence := platformAccountNameFence(authorize)
	hash, err := s.protection.fingerprint(platformAccountNameVersion, struct {
		Binding credential.PlatformAccountNameBinding
		Input   credential.RenameRegistrationInput
	}{b, input}, "")
	if err != nil {
		return credential.Registration{}, err
	}
	var result credential.Registration
	err = s.commandTransactionWithFence(ctx, platformAccountNameKey(b), hash, platformAccountNameVersion+":", fence,
		func(tx *gorm.DB) (any, error) {
			var err error
			result, err = renameRegistrationInTransaction(tx, b.OwnerID, b.ConnectionID, input, fence)
			if err != nil {
				return nil, err
			}
			return platformAccountNameReceipt{Binding: b, Registration: result}, nil
		}, func(row ReceiptRow) error {
			var err error
			result, err = decodePlatformAccountNameReceipt(row, b)
			if err == nil && (result.Name != input.Name || result.Revision != input.ExpectedRevision+1) {
				return credential.ErrUnavailable
			}
			return err
		})
	if err != nil {
		return credential.Registration{}, err
	}
	return result, nil
}

func (s *Store) PlatformAccountNameReceipt(ctx context.Context, b credential.PlatformAccountNameBinding, authorize func(context.Context) bool) (credential.Registration, error) {
	if !b.Valid() {
		return credential.Registration{}, credential.ErrInvalid
	}
	if s == nil || ctx == nil || ctx.Err() != nil {
		return credential.Registration{}, credential.ErrUnavailable
	}
	fence := platformAccountNameFence(authorize)
	var result credential.Registration
	err := s.withLockedCommand(ctx, platformAccountNameKey(b), func(tx *gorm.DB) error {
		if err := fence(tx.Statement.Context); err != nil {
			return err
		}
		row, err := commandReceipt(tx, b.OwnerID, b.ActorID, b.RequestKey, "", platformAccountNameVersion+":")
		if err != nil {
			return err
		}
		result, err = decodePlatformAccountNameReceipt(row, b)
		if err != nil {
			return err
		}
		return fence(tx.Statement.Context)
	})
	if err != nil {
		return credential.Registration{}, err
	}
	return result, nil
}

func decodePlatformAccountNameReceipt(row ReceiptRow, b credential.PlatformAccountNameBinding) (credential.Registration, error) {
	var receipt platformAccountNameReceipt
	if len(row.Payload) > 16384 || json.Unmarshal(row.Payload, &receipt) != nil ||
		row.OrganizationID != b.OwnerID || row.ActorID != b.ActorID || row.RequestKey != b.RequestKey ||
		receipt.Binding != b || receipt.Registration.OrganizationID != b.OwnerID || receipt.Registration.ConnectionID != b.ConnectionID {
		return credential.Registration{}, credential.ErrNotFound
	}
	if !credential.ValidID(receipt.Registration.Name) || !credential.ValidID(receipt.Registration.Template) || receipt.Registration.Revision < 2 {
		return credential.Registration{}, credential.ErrUnavailable
	}
	return receipt.Registration, nil
}
