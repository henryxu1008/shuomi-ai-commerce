package channelcredential

import (
	"context"
	"errors"
)

// Platform account names have a separate operation domain from enterprise
// registration names, even though both write the same registration columns.
var ErrPlatformAccountWriteForbidden = errors.New("platform account write forbidden")

type PlatformAccountNameBinding struct {
	OwnerID                  string `json:"ownerId"`
	MaintainerOrganizationID string `json:"maintainerOrganizationId"`
	ActorID                  string `json:"actorId"`
	MemberID                 string `json:"memberId"`
	ConnectionID             string `json:"connectionId"`
	RequestKey               string `json:"requestKey"`
}

func (b PlatformAccountNameBinding) Valid() bool {
	return b.OwnerID == PlatformOwner && b.MaintainerOrganizationID != PlatformOwner &&
		ValidID(b.MaintainerOrganizationID) && ValidID(b.ActorID) && ValidID(b.MemberID) &&
		IsRegisteredConnection(b.ConnectionID) && ValidID(b.RequestKey)
}

type platformAccountNameWriter interface {
	RenamePlatformAccount(context.Context, PlatformAccountNameBinding, RenameRegistrationInput, func(context.Context) bool) (Registration, error)
	PlatformAccountNameReceipt(context.Context, PlatformAccountNameBinding, func(context.Context) bool) (Registration, error)
}

func (m *Management) CanRenamePlatformAccount() bool {
	if !m.CanRegister() {
		return false
	}
	_, ok := m.registrationWriter.(platformAccountNameWriter)
	return ok
}

func (m *Management) RenamePlatformAccount(ctx context.Context, binding PlatformAccountNameBinding, input RenameRegistrationInput, authorize func(context.Context) bool) (Registration, error) {
	if !m.CanRenamePlatformAccount() {
		return Registration{}, ErrUnavailable
	}
	return m.registrationWriter.(platformAccountNameWriter).RenamePlatformAccount(ctx, binding, input, authorize)
}

func (m *Management) PlatformAccountNameReceipt(ctx context.Context, binding PlatformAccountNameBinding, authorize func(context.Context) bool) (Registration, error) {
	if !m.CanRenamePlatformAccount() {
		return Registration{}, ErrUnavailable
	}
	return m.registrationWriter.(platformAccountNameWriter).PlatformAccountNameReceipt(ctx, binding, authorize)
}
