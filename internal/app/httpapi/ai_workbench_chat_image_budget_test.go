package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
)

func TestChatImageQuestionUsesAuthorizedBudget(t *testing.T) {
	testProductAgentOwners(t, "full runtime content flow chat mini image question budget")
}

func testChatImageQuestionBudget(t *testing.T, app *aiWorkbenchApplication, db *gorm.DB, server *httptest.Server, sends *atomic.Int32) {
	t.Helper()
	ctx := context.Background()
	objects := &interruptedChatImageObjects{objects: map[string]s3.ImmutableObjectPut{}, writes: map[string]int{}}
	app.chatImages = &ChatImageStorage{Capacity: chatImageStorageCapacityFixture(t), Objects: objects, Namespace: "private-fixture"}
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	const member, question = "member-B-admin", "比较两张原图"
	var created struct{ Conversation aiworkbench.Conversation }
	createBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	status, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), createBody)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(raw))
	require.NoError(t, json.Unmarshal(raw, &created))

	images := make([][]byte, 2)
	random := rand.New(rand.NewSource(20))
	for i := range images {
		picture := image.NewNRGBA(image.Rect(0, 0, 160, 160+i))
		_, err = random.Read(picture.Pix)
		require.NoError(t, err)
		var contents bytes.Buffer
		require.NoError(t, png.Encode(&contents, picture))
		images[i] = contents.Bytes()
	}
	pictures, err := inspectChatImages(images)
	require.NoError(t, err)
	route, err := app.plan.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatImages})
	require.NoError(t, err)
	require.Empty(t, route.CredentialOwner)
	require.EqualValues(t, 70_000, route.TextPurposeSpendLimits.MaximumCostMicros)
	maximum, err := route.Profile.MaximumCost()
	require.NoError(t, err)
	require.Greater(t, maximum, route.TextPurposeSpendLimits.MaximumCostMicros)
	body, err := json.Marshal(chatImageBody{Content: question, Images: images})
	require.NoError(t, err)
	path := workbenchChatBase + "/" + created.Conversation.ID + "/image-questions"
	post := func(key string, status int) map[string]any {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, string(body))
		require.NoError(t, err)
		require.Equal(t, status, code, string(raw))
		var payload map[string]any
		require.NoError(t, json.Unmarshal(raw, &payload))
		return payload
	}

	key := uuid.NewString()
	operation := aiworkbench.ChatImageOperation(scope, member, created.Conversation.ID, key)
	check := func(k, content string, group []aiworkbench.ChatImage, status int) string {
		t.Helper()
		data, err := json.Marshal(map[string]any{"content": content, "images": group})
		require.NoError(t, err)
		code, raw, err := acquisitionHTTPRequest(server, "POST", path+"/receipt", "admin", "B", k, string(data))
		require.NoError(t, err)
		require.Equal(t, status, code, string(raw))
		return string(raw)
	}
	for range 2 {
		require.JSONEq(t, `{"state":null,"storage":"missing"}`, check(key, question, pictures, 200))
	}
	code, _, err := acquisitionHTTPRequest(server, "POST", path+"/receipt", "admin", "B", key, string(body))
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, code, "a verification request must not accept image bytes")
	storage := app.chatImages
	app.chatImages = nil
	check(key, question, pictures, 503)
	app.chatImages = storage
	_, err = app.chatImages.Capacity.FindWrite(ctx, scope.OrganizationID, chatImageCapacityOwner, operation)
	require.ErrorIs(t, err, storagecapacity.ErrNotFound)
	_, err = app.store.GetCommand(ctx, scope, key)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	require.Empty(t, objects.writes)
	require.Zero(t, sends.Load())
	model := chatImageModelInput(scope, member, "", operation, question, pictures, route.Profile)
	whole, err := aicapability.QuoteText(model)
	require.NoError(t, err)
	const output = int64(64)
	limits := &app.agent.config.Limits
	full := *limits
	t.Cleanup(func() { *limits = full })
	limits.Tokens = 1
	rejectedKey := uuid.NewString()
	rejected := post(rejectedKey, http.StatusConflict)
	require.JSONEq(t, `{"state":null,"storage":"aborted"}`, check(rejectedKey, question, pictures, 200))
	check(rejectedKey, "另一问题", pictures, 409)
	require.Equal(t, "CONTENT_QUOTE_LIMIT", rejected["code"])
	require.Equal(t, false, rejected["messageAccepted"])
	require.Empty(t, objects.writes)
	require.Zero(t, sends.Load())
	var invocations int64
	require.NoError(t, db.Table("ai_invocations").Where("operation = ?", aicapability.OperationAIWorkbenchChatImages).Count(&invocations).Error)
	require.Zero(t, invocations)

	limits.Tokens = whole.MaximumTokens - route.Profile.MaximumCompletionTokens + output
	rejected = post(rejectedKey, http.StatusConflict)
	require.Equal(t, false, rejected["messageAccepted"])
	require.Empty(t, objects.writes)
	first := aiworkbench.ChatImageObject(operation, 0)
	second := aiworkbench.ChatImageObject(operation, 1)
	objects.interrupted = second
	post(key, http.StatusServiceUnavailable)
	held, err := app.chatImages.Capacity.FindWrite(ctx, scope.OrganizationID, chatImageCapacityOwner, operation)
	require.NoError(t, err)
	require.Equal(t, "DISPATCHED", held.State)
	for range 2 {
		require.JSONEq(t, `{"state":null,"storage":"reserved"}`, check(key, question, pictures, 200))
	}
	check(key, question, []aiworkbench.ChatImage{pictures[1], pictures[0]}, 409)
	check(key, "修改问题", pictures, 409)
	retained, err := app.chatImages.Capacity.FindWrite(ctx, scope.OrganizationID, chatImageCapacityOwner, operation)
	require.NoError(t, err)
	require.Equal(t, held, retained)
	require.Equal(t, map[string]int{first: 1, second: 1}, objects.writes)
	require.Zero(t, sends.Load())
	sent := post(key, http.StatusOK)
	require.Equal(t, string(aiworkbench.PlanningComplete), sent["state"])
	require.JSONEq(t, `{"state":"COMPLETE"}`, check(key, question, pictures, 200))
	check(key, question, []aiworkbench.ChatImage{pictures[1], pictures[0]}, 409)
	require.Equal(t, map[string]int{first: 1, second: 2}, objects.writes)
	require.EqualValues(t, 1, sends.Load())
	require.Len(t, objects.writes, 2)
	command, err := app.store.GetCommand(ctx, scope, key)
	require.NoError(t, err)
	fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, command.PlannerInvocationID)
	require.NoError(t, err)
	require.True(t, fact.UsageKnown)
	require.Equal(t, output, fact.MaximumCompletionTokens)
	require.Equal(t, whole.MaximumTokens-route.Profile.MaximumCompletionTokens, fact.MaximumPromptTokens)

	limits.Tokens = 1
	require.Equal(t, sent, post(key, http.StatusOK))
	require.EqualValues(t, 1, sends.Load())

	storedKey := uuid.NewString()
	storedOperation := aiworkbench.ChatImageOperation(scope, member, created.Conversation.ID, storedKey)
	require.NoError(t, app.chatImages.store(ctx, scope.OrganizationID, storedOperation, question, pictures, images))
	require.JSONEq(t, `{"state":null,"storage":"reserved"}`, check(storedKey, question, pictures, 200))
	unconfirmed := post(storedKey, http.StatusServiceUnavailable)
	require.NotContains(t, unconfirmed, "messageAccepted", "an existing upload may have been admitted")
	require.EqualValues(t, 1, sends.Load())
}
