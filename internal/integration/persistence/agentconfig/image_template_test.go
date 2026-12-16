package agentconfigpersistence

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/stretchr/testify/require"
)

func imageTemplateFixture() agentconfig.SetTemplate {
	return agentconfig.SetTemplate{Schema: agentconfig.ImageParameterSchema, Mode: "standard", ShareOriginals: true, Background: "白色", Language: "zh", Carousel: []agentconfig.ContentTask{{ID: "identity", Purpose: "product_identity"}}, Detail: []agentconfig.ContentTask{{ID: "overview", Purpose: "product_overview"}}}
}

func TestImageTemplateRevisionRoundTripAndAgentIsolation(t *testing.T) {
	_, store, _ := fixture(t)
	ctx := context.Background()
	scope := agent.Scope{OrganizationID: "image-org", ActorID: "image-actor"}
	enable := command(scope, "enable", 0)
	enable.AgentID, enable.Absent = agentconfig.ImageAgentID, true
	_, err := store.Execute(ctx, enable)
	require.NoError(t, err)
	parameters := imageTemplateFixture()
	create := command(scope, "create-template", 0)
	create.AgentID = agentconfig.ImageAgentID
	create.Input = agentconfig.TemplateInput{Name: "图片模板", TargetPlatform: "product", Image: &parameters}
	receipt, err := store.Execute(ctx, create)
	require.NoError(t, err)
	old, err := store.ReadTemplate(ctx, scope, create.AgentID, receipt.TemplateID, 1)
	require.NoError(t, err)
	require.Equal(t, agentconfig.ImageParameterSchema, old.SchemaVersion)
	require.Equal(t, parameters, *old.Image)
	update := command(scope, "update-template", 1)
	update.AgentID, update.TemplateID, update.Input = create.AgentID, receipt.TemplateID, create.Input
	changed := agentconfig.CloneSetTemplate(parameters)
	changed.Background = "自然光下的室内桌面"
	update.Input.Image = &changed
	_, err = store.Execute(ctx, update)
	require.NoError(t, err)
	old, err = store.ReadTemplate(ctx, scope, create.AgentID, receipt.TemplateID, 1)
	require.NoError(t, err)
	require.Equal(t, parameters, *old.Image, "updates must not rewrite old image parameters")
	newer, err := store.ReadTemplate(ctx, scope, create.AgentID, receipt.TemplateID, 2)
	require.NoError(t, err)
	require.Equal(t, changed, *newer.Image)
	create.AgentID = "product.title.agent"
	_, err = store.Execute(ctx, create)
	require.ErrorIs(t, err, agentconfig.ErrInvalid, "image parameters cannot enter a title template")
}

func TestActiveProductImageTemplatesFiltersBeforePaging(t *testing.T) {
	db, store, _ := fixture(t)
	ctx := context.Background()
	scope := agent.Scope{OrganizationID: "image-org", ActorID: "image-actor"}
	other := agent.Scope{OrganizationID: "other-org", ActorID: "image-actor"}
	for _, candidate := range []agent.Scope{scope, other} {
		enable := command(candidate, "enable", 0)
		enable.AgentID, enable.Absent = agentconfig.ImageAgentID, true
		_, err := store.Execute(ctx, enable)
		require.NoError(t, err)
	}
	parameters := imageTemplateFixture()
	for _, entry := range []struct {
		scope   agent.Scope
		target  string
		id      string
		archive bool
	}{
		{scope, "shein", "11111111-1111-4111-8111-111111111111", false},
		{scope, "product", "22222222-2222-4222-8222-222222222222", true},
		{other, "product", "33333333-3333-4333-8333-333333333333", false},
		{scope, "product", "44444444-4444-4444-8444-444444444444", false},
		{scope, "product", "55555555-5555-4555-8555-555555555555", false},
	} {
		err := db.Create(&templateRow{OrganizationID: entry.scope.OrganizationID, AgentID: agentconfig.ImageAgentID, TemplateID: entry.id, Lifecycle: "ACTIVE", HeadRevision: 1, Revision: 1, CreatedBy: entry.scope.ActorID, UpdatedBy: entry.scope.ActorID}).Error
		require.NoError(t, err)
		raw, err := json.Marshal(parameters)
		require.NoError(t, err)
		err = db.Create(&revisionRow{OrganizationID: entry.scope.OrganizationID, AgentID: agentconfig.ImageAgentID, TemplateID: entry.id, Version: 1, Name: "模板", SchemaVersion: agentconfig.ImageParameterSchema, TargetPlatform: entry.target, ImageParameters: raw, CreatedBy: entry.scope.ActorID}).Error
		require.NoError(t, err)
		if entry.archive {
			err = db.Model(&templateRow{}).Where("organization_id=? AND agent_id=? AND template_id=?", entry.scope.OrganizationID, agentconfig.ImageAgentID, entry.id).Update("lifecycle", "ARCHIVED").Error
			require.NoError(t, err)
		}
	}
	first, next, err := store.ActiveProductImageTemplates(ctx, scope, "")
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Equal(t, "44444444-4444-4444-8444-444444444444", first[0].TemplateID)
	require.Equal(t, first[0].TemplateID, next)
	second, next, err := store.ActiveProductImageTemplates(ctx, scope, next)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Equal(t, "55555555-5555-4555-8555-555555555555", second[0].TemplateID)
	require.Empty(t, next)
}

func TestHomeScenePresetSerializesAcrossMembers(t *testing.T) {
	for _, preset := range []string{agentconfig.HomeScenePreset, agentconfig.GalleryPreset} {
		t.Run(preset, func(t *testing.T) { testImagePresetMembers(t, preset) })
	}
}
func testImagePresetMembers(t *testing.T, preset string) {
	db, store, _ := fixture(t)
	ctx := context.Background()
	scope := agent.Scope{OrganizationID: "home-org", ActorID: "a"}
	enable := command(scope, "enable", 0)
	enable.AgentID, enable.Absent = agentconfig.ImageAgentID, true
	_, err := store.Execute(ctx, enable)
	require.NoError(t, err)
	create := func(actor string) agentconfig.Command {
		member := scope
		member.ActorID = actor
		c := command(member, "create-template", 0)
		c.AgentID, c.Preset = enable.AgentID, preset
		c.Input, _ = agentconfig.ImagePresetInput(preset)
		return c
	}
	a, b := create("a"), create("b")
	var results [2]agentconfig.Receipt
	var errs [2]error
	var group sync.WaitGroup
	for i, c := range []agentconfig.Command{a, b} {
		group.Add(1)
		go func() { defer group.Done(); results[i], errs[i] = store.Execute(ctx, c) }()
	}
	group.Wait()
	for i, c := range []agentconfig.Command{a, b} {
		require.NoError(t, errs[i])
		replay, err := store.Execute(ctx, c)
		require.NoError(t, err)
		require.Equal(t, results[i].CommandID, replay.CommandID)
		require.Equal(t, "1", replay.Version)
	}
	require.Equal(t, results[0].TemplateID, results[1].TemplateID)
	require.NotEqual(t, results[0].Noop, results[1].Noop)
	var owner agentRow
	require.NoError(t, db.Take(&owner).Error)
	require.Nil(t, owner.DefaultTemplateID)
	require.Equal(t, int64(1), owner.Revision)
	a.Preset = ""
	_, err = store.Execute(ctx, a)
	require.ErrorIs(t, err, agentconfig.ErrConflict)
	update := command(scope, "update-template", 1)
	update.AgentID, update.TemplateID = a.AgentID, results[0].TemplateID
	update.Input, _ = agentconfig.ImagePresetInput(preset)
	update.Input.Name = "改过的场景"
	update.Input.Image.Background = "另一背景"
	_, err = store.Execute(ctx, update)
	require.NoError(t, err)
	_, err = store.Execute(ctx, create("a"))
	require.ErrorIs(t, err, agentconfig.ErrChanged)
	archive := command(scope, "archive-template", 2)
	archive.AgentID, archive.TemplateID = update.AgentID, update.TemplateID
	_, err = store.Execute(ctx, archive)
	require.NoError(t, err)
	_, err = store.Execute(ctx, create("b"))
	require.ErrorIs(t, err, agentconfig.ErrChanged)
	var count int64
	require.NoError(t, db.Model(&templateRow{}).Count(&count).Error)
	require.Equal(t, int64(1), count)
}
