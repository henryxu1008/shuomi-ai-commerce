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
	path := workbenchTaskBase + "/" + task + "/restore-copy"
	in := map[string]any{"conversationId": chat[strings.LastIndex(chat, "/")+1:], "assistantMessageId": assistant, "reviewId": parent.ID, "revision": strconv.FormatUint(parent.Revision, 10), "productVersion": strconv.FormatUint(parent.Receipt.ProductVersion, 10), "publicationId": parent.Receipt.PublicationID, "targets": map[string]any{"positions": []int{2}}}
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
	check := func(status int) []byte {
		t.Helper()
		return dualTitleHTTP(t, server, owner, "POST", path+"-receipt", key, string(request), status)
	}
	// No prior submission. Repeated reads must not create a child or retire the key.
	require.JSONEq(t, `{"reviewId":null}`, string(check(200)))
	require.JSONEq(t, `{"reviewId":null}`, string(check(200)))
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
	require.JSONEq(t, `{"reviewId":"`+child+`"}`, string(check(200)))
	grants.revoked.Store(true)
	require.NotContains(t, string(check(403)), child)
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
	in["targets"] = map[string]any{"positions": []int{1}}
	mismatched, err := json.Marshal(in)
	require.NoError(t, err)
	dualTitleHTTP(t, server, owner, "POST", path+"-receipt", key, string(mismatched), 409)
	send(key, 409)
	send(uuid.NewString(), 409)
	in["targets"] = map[string]any{"positions": []int{2}}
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

func exerciseRestoredCopy(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, chat, task string, candidate review.View) {
	t.Helper()
	call := func(method, path, key, body string, status int) []byte {
		t.Helper()
		return dualTitleHTTP(t, server, owner, method, path, key, body, status)
	}
	edit := func(v review.View, values []review.ContentValue, status int) review.View {
		t.Helper()
		data, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: v.Revision, Content: values})
		require.NoError(t, err)
		return titleCall(t, server, "POST", titleBasePath+"/"+v.ID+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(data), status)
	}
	updates := append([]review.ContentValue(nil), candidate.Content.After...)
	updates[0].Value = "New title with recent edits"
	targets := map[string]any{"title": true}
	points := candidate.Content.Selection.SellingPoints
	if points {
		updates[1].Value = `["New first","Keep this second"]`
		targets["positions"] = []int{1}
	} else {
		updates[1].Value = "New plain text"
		targets["description"] = true
	}
	parent := titleApply(t, server, titleDecision(t, server, edit(candidate, updates, 200), "accept", owner.ActorID, "", 200), uuid.NewString(), 200)
	var page struct {
		ContentReviewLinks []struct{ ReviewID, AssistantMessageID string }
	}
	require.NoError(t, json.Unmarshal(call("GET", chat+"?limit=50", "", "", 200), &page))
	var assistant string
	for _, l := range page.ContentReviewLinks {
		if l.ReviewID == parent.ID {
			assistant = l.AssistantMessageID
		}
	}
	require.NotEmpty(t, assistant)
	send := func(k string, selected any, status int) string {
		t.Helper()
		b, err := json.Marshal(map[string]any{"conversationId": chat[strings.LastIndex(chat, "/")+1:], "assistantMessageId": assistant, "reviewId": parent.ID, "revision": strconv.FormatUint(parent.Revision, 10), "productVersion": strconv.FormatUint(parent.Receipt.ProductVersion, 10), "publicationId": parent.Receipt.PublicationID, "targets": selected})
		require.NoError(t, err)
		reply := call("POST", workbenchTaskBase+"/"+task+"/restore-copy", k, string(b), status)
		if status != 200 {
			return ""
		}
		var out struct{ ReviewID string }
		require.NoError(t, json.Unmarshal(reply, &out))
		require.NotEmpty(t, out.ReviewID)
		return out.ReviewID
	}
	for _, bad := range []any{map[string]any{}, map[string]any{"title": false, "description": true}, map[string]any{"title": true, "positions": []int{}}, map[string]any{"positions": []int{2, 1}}, map[string]any{"positions": []int{1, 1}}, map[string]any{"title": true, "text": "injected"}} {
		send(uuid.NewString(), bad, 400)
	}
	send(uuid.NewString(), map[string]any{"title": true, "positions": []int{3}}, 409)
	key := uuid.NewString()
	id := send(key, targets, 200)
	require.Equal(t, id, send(key, targets, 200))
	send(key, map[string]any{"title": true}, 409)
	read := func(id string) review.View {
		return titleCall(t, server, "GET", titleBasePath+"/"+id, owner.ActorID, owner.OrganizationID, "", "", 200)
	}
	title := read(send(uuid.NewString(), map[string]any{"title": true}, 200))
	require.Equal(t, parent.Content.Before[:1], title.Content.After)
	pending := read(id)
	require.Equal(t, "pending", pending.State)
	require.Nil(t, pending.Execution)
	require.Nil(t, pending.Receipt)
	require.Equal(t, parent.Content.After, pending.Content.Before)
	expected := append([]review.ContentValue(nil), parent.Content.Before...)
	if points {
		var old []string
		require.NoError(t, json.Unmarshal([]byte(expected[1].Value), &old))
		raw, _ := json.Marshal([]string{old[0], "Keep this second"})
		expected[1].Value = string(raw)
		forged := append([]review.ContentValue(nil), expected...)
		forged[1].Value = `["Not original","Overwritten"]`
		edit(pending, forged, 400)
		require.Equal(t, pending, read(id))
		both := read(send(uuid.NewString(), map[string]any{"positions": []int{1, 2}}, 200))
		require.Equal(t, parent.Content.Before[1:], both.Content.After)
	} else {
		description := read(send(uuid.NewString(), map[string]any{"description": true}, 200))
		require.Equal(t, parent.Content.Before[1:], description.Content.After)
	}
	require.Equal(t, expected, pending.Content.After)
	expected[0].Value = "Adjusted in human review"
	changed := edit(pending, expected, 200)
	accepted := titleDecision(t, server, changed, "accept", owner.ActorID, "", 200)
	require.Nil(t, accepted.Receipt)
	got := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.Equal(t, parent.Receipt.ProductVersion+1, got.Receipt.ProductVersion)
	require.Equal(t, expected, read(id).Content.After)
	require.Equal(t, parent, read(parent.ID))
	titleDecision(t, server, title, "accept", owner.ActorID, "", 409)
	require.Equal(t, id, send(key, targets, 200))
	t.Log("combined restore and edit preserved all unselected values, then published one version", targets)
}

func exerciseCopyHistory(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, chat string, first, candidate review.View, body workbenchMessageBody) {
	t.Helper()
	call := func(method, path, key string, in any, status int) []byte {
		t.Helper()
		var wire string
		if in != nil {
			raw, err := json.Marshal(in)
			require.NoError(t, err)
			wire = string(raw)
		}
		return dualTitleHTTP(t, server, owner, method, path, key, wire, status)
	}
	read := func(id string) review.View {
		return titleCall(t, server, "GET", titleBasePath+"/"+id, owner.ActorID, owner.OrganizationID, "", "", 200)
	}
	head := titleApply(t, server, titleDecision(t, server, candidate, "accept", owner.ActorID, "", 200), uuid.NewString(), 200)
	ref := func(v review.View) map[string]any {
		var page struct {
			ContentReviewLinks []struct{ ReviewID, AssistantMessageID, TaskID string }
		}
		require.NoError(t, json.Unmarshal(call("GET", chat+"?limit=50", "", nil, 200), &page))
		for _, l := range page.ContentReviewLinks {
			if l.ReviewID == v.ID {
				return map[string]any{"assistantMessageId": l.AssistantMessageID, "taskId": l.TaskID, "reviewId": v.ID, "revision": strconv.FormatUint(v.Revision, 10), "baseVersion": strconv.FormatUint(v.Input.BaseVersion, 10), "basePublicationId": v.Execution.Binding.PublicationID}
			}
		}
		t.Fatal("no Chat origin for review", v.ID)
		return nil
	}
	current := ref(head)
	earlier := ref(first)
	earlier["targets"] = map[string]any{"title": true}
	pos := 2
	body.RequestedSellingPointPosition = &pos
	body.RevisionTaskID = current["taskId"].(string)
	body.TaskSelection.Subject.CatalogVersion = strconv.FormatUint(head.Receipt.ProductVersion, 10)
	body.TaskSelection.Subject.PublicationID = head.Receipt.PublicationID
	body.TaskSelection.Parameters.Title = false
	body.TaskSelection.Parameters.Description = false
	var plan struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), body, 200), &plan))
	var result struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", chat+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString(), nil, 200), &result))
	require.True(t, result.Task.CanReview, result.Task.Reason)
	var generated struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+result.Task.ID+"/review", uuid.NewString(), nil, 200), &generated))
	pending := read(generated.Task.ReviewID)
	suggested := ref(pending)
	suggested["targets"] = map[string]any{"positions": []int{2}}
	targets := map[string]any{"title": true, "description": true, "positions": []int{2}}
	req := map[string]any{"conversationId": chat[strings.LastIndex(chat, "/")+1:], "assistantMessageId": current["assistantMessageId"], "reviewId": head.ID, "revision": current["revision"], "productVersion": body.TaskSelection.Subject.CatalogVersion, "publicationId": head.Receipt.PublicationID, "targets": targets, "history": []any{earlier}, "generated": suggested}
	send := func(key string, status int) string {
		t.Helper()
		reply := call("POST", workbenchTaskBase+"/"+body.RevisionTaskID+"/restore-copy", key, req, status)
		if status != 200 {
			return ""
		}
		var child struct{ ReviewID string }
		require.NoError(t, json.Unmarshal(reply, &child))
		require.NotEmpty(t, child.ReviewID)
		return child.ReviewID
	}
	key := uuid.NewString()
	id := send(key, 200)
	require.Equal(t, id, send(key, 200))
	saved := read(id)
	require.Equal(t, head.Content.After, saved.Content.Before)
	expected := []review.ContentValue{first.Content.Before[0], head.Content.Before[1], pending.Content.After[0]}
	require.Equal(t, expected, saved.Content.After)
	require.Equal(t, "pending", saved.State)
	require.Nil(t, saved.Execution)
	earlier["basePublicationId"] = "other"
	send(uuid.NewString(), 409)
	earlier["basePublicationId"] = first.Execution.Binding.PublicationID
	earlier["targets"] = map[string]any{"positions": []int{2}}
	send(uuid.NewString(), 400)
	earlier["targets"] = map[string]any{"title": true}
	delete(req, "generated")
	delete(targets, "positions")
	send(key, 409)
	historical := read(send(uuid.NewString(), 200))
	require.Equal(t, expected[:2], historical.Content.After)
	req["generated"] = suggested
	targets["positions"] = []int{2}
	accepted := titleDecision(t, server, saved, "accept", owner.ActorID, "", 200)
	if strings.HasSuffix(t.Name(), "/history-apply") {
		applied := titleApply(t, server, accepted, uuid.NewString(), 200)
		require.Equal(t, expected, applied.Content.After)
		require.Equal(t, head.Receipt.ProductVersion+1, applied.Receipt.ProductVersion)
		require.Equal(t, id, send(key, 200))
		edit, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: pending.Revision, Content: pending.Content.After})
		require.NoError(t, err)
		titleCall(t, server, "POST", titleBasePath+"/"+pending.ID+"/decisions", owner.ActorID, "B", uuid.NewString(), string(edit), 409)
		titleDecision(t, server, pending, "accept", owner.ActorID, "", 409)
		titleDecision(t, server, pending, "reject", owner.ActorID, "", 200)
		return
	}
	titleDecision(t, server, pending, "reject", owner.ActorID, "", 200)
	titleApply(t, server, accepted, uuid.NewString(), 409)
	titleDecision(t, server, accepted, "reject", owner.ActorID, "", 200)
	require.Equal(t, id, send(key, 200))
	send(uuid.NewString(), 409)
	applied := titleApply(t, server, titleDecision(t, server, historical, "accept", owner.ActorID, "", 200), uuid.NewString(), 200)
	require.Equal(t, expected[:2], applied.Content.After)
	require.Equal(t, head.Receipt.ProductVersion+1, applied.Receipt.ProductVersion)
	require.Equal(t, id, send(key, 200))
	t.Log("cross-version sources and generated point verified, changed pending blocked publication, independent history applied once")
}
