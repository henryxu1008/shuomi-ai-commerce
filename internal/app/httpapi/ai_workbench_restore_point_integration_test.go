package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
)

func exerciseRestoredPoint(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, chat, assistant, task string, parent review.View, grants *titleGrants) {
	t.Helper()
	require.NotEmpty(t, assistant)
	path := workbenchTaskBase + "/" + task + "/restore-point"
	in := map[string]any{"conversationId": chat[strings.LastIndex(chat, "/")+1:], "assistantMessageId": assistant, "reviewId": parent.ID, "revision": strconv.FormatUint(parent.Revision, 10), "productVersion": strconv.FormatUint(parent.Receipt.ProductVersion, 10), "publicationId": parent.Receipt.PublicationID, "position": 2}
	send := func(key string, status int) string {
		t.Helper()
		body, err := json.Marshal(in)
		require.NoError(t, err)
		b := dualTitleHTTP(t, server, owner, "POST", path, key, string(body), status)
		if status != 200 {
			return ""
		}
		var result struct{ ReviewID string }
		require.NoError(t, json.Unmarshal(b, &result))
		require.NotEmpty(t, result.ReviewID)
		return result.ReviewID
	}
	key := uuid.NewString()
	request, err := json.Marshal(in)
	require.NoError(t, err)
	type attempt struct {
		code int
		data []byte
		err  error
	}
	results := make(chan attempt, 2)
	for range 2 {
		go func() {
			code, data, e := acquisitionHTTPRequest(server, "POST", path, owner.ActorID, owner.OrganizationID, key, string(request))
			results <- attempt{code, data, e}
		}()
	}
	var created struct{ ReviewID string }
	for range 2 {
		result := <-results
		require.NoError(t, result.err)
		require.Equal(t, 200, result.code, string(result.data))
		var got struct{ ReviewID string }
		require.NoError(t, json.Unmarshal(result.data, &got))
		require.NotEmpty(t, got.ReviewID)
		if created.ReviewID != "" {
			require.Equal(t, created, got)
		}
		created = got
	}
	child := created.ReviewID
	grants.revoked.Store(true)
	code, wireDenied, e := acquisitionHTTPRequest(server, "POST", path, owner.ActorID, owner.OrganizationID, key, string(request))
	readCode, readDenied, readErr := titleRequest(server, "GET", titleBasePath+"/"+child, owner.ActorID, owner.OrganizationID, "", "")
	grants.revoked.Store(false)
	require.NoError(t, e)
	require.NoError(t, readErr)
	require.Equal(t, 403, code)
	require.NotContains(t, string(wireDenied), child)
	require.Equal(t, 403, readCode)
	require.NotContains(t, string(readDenied), child)
	require.NotEqual(t, parent.ID, child)
	require.Equal(t, child, send(key, 200))
	in["position"] = 1
	send(key, 409)
	send(uuid.NewString(), 409)
	in["position"] = 2
	in["assistantMessageId"] = uuid.NewString()
	send(uuid.NewString(), 409)
	in["assistantMessageId"] = assistant
	in["publicationId"] = "wrong"
	send(uuid.NewString(), 409)
	in["publicationId"] = parent.Receipt.PublicationID
	in["text"] = "injected"
	send(uuid.NewString(), 400)
	delete(in, "text")
	open := func(id string) review.View {
		return titleCall(t, server, "GET", titleBasePath+"/"+id, owner.ActorID, owner.OrganizationID, "", "", 200)
	}
	pending := open(child)
	require.Equal(t, "pending", pending.State)
	require.EqualValues(t, 1, pending.Revision)
	require.Nil(t, pending.Execution)
	require.Nil(t, pending.PolicyAdoption)
	require.Equal(t, parent.Receipt.ProductVersion, pending.Input.BaseVersion)
	require.Equal(t, parent.Content.After, pending.Content.Before)
	require.Equal(t, parent.Content.Before, pending.Content.After)
	require.Equal(t, parent, open(parent.ID))
	_, wire, err := titleRequest(server, "GET", titleBasePath+"/"+child, owner.ActorID, owner.OrganizationID, "", "")
	require.NoError(t, err)
	var info struct {
		From struct {
			ID string `json:"proposal_id"`
		} `json:"restored_from"`
		Position int `json:"selling_point_position"`
	}
	require.NoError(t, json.Unmarshal(wire, &info))
	require.Equal(t, parent.ID, info.From.ID)
	require.Equal(t, 2, info.Position)
	require.NotContains(t, string(wire), "runId")
	bad := review.DecisionInput{ExpectedRevision: 1, Action: "edit", Content: []review.ContentValue{{Field: "selling_points", Value: `["Overwrite","Changed"]`}}}
	raw, err := json.Marshal(bad)
	require.NoError(t, err)
	titleCall(t, server, "POST", titleBasePath+"/"+child+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(raw), 400)
	titleApply(t, server, pending, uuid.NewString(), 409)
	other := open(send(uuid.NewString(), 200))
	accepted := titleDecision(t, server, pending, "accept", owner.ActorID, "", 200)
	require.Equal(t, "accepted", accepted.State)
	require.Nil(t, accepted.Receipt)
	applyKey := uuid.NewString()
	restored := titleApply(t, server, accepted, applyKey, 200)
	require.Equal(t, restored, titleApply(t, server, accepted, applyKey, 200))
	require.Equal(t, parent.Content.Before, restored.Content.After)
	require.Equal(t, parent.Receipt.ProductVersion+1, restored.Receipt.ProductVersion)
	require.Equal(t, child, send(key, 200))
	send(uuid.NewString(), 409)
	titleDecision(t, server, other, "accept", owner.ActorID, "", 409)
	titleDecision(t, server, other, "reject", owner.ActorID, "", 200)
	var actual struct{ Subject aiworkbench.Subject }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchSubjectBase+"/own_product/"+parent.Execution.Binding.ContextID, "", "", 200), &actual))
	require.Equal(t, restored.Receipt.PublicationID, actual.Subject.PublicationID)
	require.Equal(t, parent, open(parent.ID))
	t.Log("same-key concurrent restore produced one new review, access and scope checked, explicit acceptance and apply preserved the other point, replay remained possible after head changed")
}
