//go:build integration

package httpapi

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestRegisteredPlatformTextKeptOnExistingOfficialAccount(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	actor := "fixture-platform-admin"
	allow := func(context.Context) bool { return true }
	deny := func(context.Context) bool { return false }
	create, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, actor, uuid.NewString(),
		credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "same official account fixture", APIKey: "synthetic-not-a-real-key"})
	require.NoError(t, err)
	connection := create.Connection.ConnectionID
	mini, err := f.platform.Publish(ctx, actor, uuid.NewString(), qualified.PlatformPublishInput{
		ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: connection, Organizations: []string{}}})
	require.NoError(t, err)
	input := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: create.Connection.Revision,
		RegisteredText: true, CapabilityProfile: credential.OpenAIResponsesTemplate, ModelAction: "register",
		Channel:   d.PlatformChannel{ConnectionID: connection, Organizations: []string{}},
		TextModel: &d.PlatformTextModelInput{Model: "fixture-new-text-1", Organizations: []string{}}}
	_, err = f.platform.PublishModel(ctx, actor, uuid.NewString(), input, deny)
	require.ErrorIs(t, err, qualified.ErrModelQueryForbidden)
	key := uuid.NewString()
	choices := newDirectoryChoices()
	f.platform.DirectorySelection = func(template, channel string, version int64, model string) bool {
		return template == credential.OpenAIResponsesTemplate && choices.contains(f.actor, platformOpenAI, channel, version, model)
	}
	_, err = f.platform.PublishModel(ctx, actor, key, input, allow)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	choices.begin(f.actor, platformOpenAI, connection, input.ExpectedConnectionRevision, 1)("listed", []string{"fixture-new-text-1", "another-fixture-model"})
	first, err := f.platform.PublishModel(ctx, actor, key, input, allow)
	require.NoError(t, err)
	directory := f.platform.DirectorySelection
	f.platform.DirectorySelection = nil
	same, err := f.platform.PublishModel(ctx, actor, key, input, allow)
	f.platform.DirectorySelection = directory
	require.NoError(t, err)
	require.Equal(t, first.ID, same.ID)
	replay, err := f.platform.RegisteredTextReceipt(ctx, connection, actor, key)
	require.NoError(t, err)
	require.Equal(t, first.ID, replay.ID)
	_, err = f.platform.RegisteredTextReceipt(ctx, connection, "other-actor", key)
	require.ErrorIs(t, err, d.ErrNotFound)
	old, err := f.platform.Reader.Current(ctx, d.PlatformChannelScope(connection))
	require.NoError(t, err)
	require.Equal(t, mini.ID, old.ID)
	require.Equal(t, mini.Digest, old.Digest)
	require.Equal(t, mini.Payload, old.Payload)
	input.ExpectedRevision = first.ID
	input.TextModel.Model = aicapability.SingleImageMiniModel
	_, err = f.platform.PublishModel(ctx, actor, uuid.NewString(), input, allow)
	require.ErrorIs(t, err, d.ErrInvalid)
	input.TextModel.Model = "another-fixture-model"
	input.ExpectedConnectionRevision++
	_, err = f.platform.PublishModel(ctx, actor, uuid.NewString(), input, allow)
	require.ErrorIs(t, err, d.ErrConflict)
	input.ExpectedConnectionRevision--
	second, err := f.platform.PublishModel(ctx, actor, uuid.NewString(), input, allow)
	require.NoError(t, err)
	require.Len(t, second.Payload.PlatformChannel.TextModels, 2)
	for _, model := range second.Payload.PlatformChannel.TextModels {
		require.Empty(t, model.PriceID)
		require.Empty(t, model.Organizations)
	}
}

func TestRegisteredPlatformTextDoesNotReplaceExistingFixedModels(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	for _, tc := range []struct{ template, name, base, model string }{
		{credential.OpenAIResponsesTemplate, "existing official text", "", credential.OpenAIResponsesModel},
		{credential.BailianResponsesTemplate, "existing Bailian text", "https://fixture.cn-beijing.maas.aliyuncs.com", credential.BailianResponsesModel},
	} {
		created, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, "fixture-admin", uuid.NewString(),
			credential.RegistrationInput{Template: tc.template, Name: tc.name, BaseURL: tc.base, APIKey: "synthetic-test-credential"})
		require.NoError(t, err)
		expected := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: created.Connection.Revision,
			CapabilityProfile: tc.template, ModelAction: "register", Channel: d.PlatformChannel{ConnectionID: created.Connection.ConnectionID, Organizations: []string{}},
			TextModel: &d.PlatformTextModelInput{Model: "cannot-use-the-existing-fixed-slot", Organizations: []string{}}}
		_, err = f.platform.PublishModel(ctx, "fixture-admin", uuid.NewString(), expected, func(context.Context) bool { return true })
		require.ErrorIs(t, err, d.ErrInvalid)
		expected.TextModel.Model = tc.model
		result, err := f.platform.PublishModel(ctx, "fixture-admin", uuid.NewString(), expected, func(context.Context) bool { return true })
		require.NoError(t, err)
		require.Len(t, result.Payload.PlatformChannel.TextModels, 1)
		require.Equal(t, tc.model, result.Payload.PlatformChannel.TextModels[0].Model)
		_, err = f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(created.Connection.ConnectionID))
		require.ErrorIs(t, err, d.ErrNotFound)
	}
}
