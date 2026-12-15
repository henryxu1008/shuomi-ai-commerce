package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
)

// Only the transport is synthetic. The original Run and Invocation owners persist facts.
type proposalFixture struct {
	starts      int
	runtime     proposalRunner
	hide        bool
	reject      bool
	beforeStart func()
	output      string
	sends       int
}

func (f *proposalFixture) StartProposal(ctx context.Context, in proposalContext, group [][]byte) error {
	f.starts++
	if f.beforeStart != nil {
		f.beforeStart()
	}

	if len(group) != 4 || len(in.Materials.Photos) != 3 || len(in.Materials.References) != 1 {
		return intake.ErrInvalid
	}
	hashes := append(append([]string{}, in.Materials.Photos...), in.Materials.References...)
	for i, data := range group {
		if hashes[i] != intakeDigest(data) {
			return intake.ErrInvalid
		}
	}
	p := intake.Proposal{Title: &intake.Suggestion{Value: "Confirmed title", Evidence: intake.Evidence{Sources: hashes[:1]}},
		Questions: []intake.Suggestion{{Value: "Which brand is correct?", Evidence: intake.Evidence{Sources: []string{hashes[0], hashes[3]}}}}}
	for _, hash := range hashes[:3] {
		p.Photos = append(p.Photos, intake.PhotoChoice{ID: hash, Use: "common", Reason: "reuse"})
	}
	raw, _ := json.Marshal(p)
	_, e := intake.DecodeProposal(raw, in.Materials)
	if e != nil {
		return e
	}
	f.output = string(raw)
	return f.runtime.StartProposal(ctx, in, group)
}
func (f *proposalFixture) ReadProposal(ctx context.Context, in proposalContext) (*proposalReceipt, error) {
	if f.hide {
		return nil, nil
	}
	return f.runtime.ReadProposal(ctx, in)
}
func checkProposalHTTP(t *testing.T, chat *aiWorkbenchApplication, fixture *titleToShopifyFixture, media productsourcing.SourceMedia, path string, call func(string, string, string, any, int) []byte, save ownIntakeInput) {
	t.Helper()
	objects := &interruptedChatImageObjects{objects: map[string]s3.ImmutableObjectPut{}, writes: map[string]int{}}
	private := &ChatImageStorage{Objects: objects, Capacity: chatImageStorageCapacityFixture(t), Namespace: "private-test"}
	runner := &proposalFixture{}
	parent := chat.agent
	require.NotNil(t, parent)
	require.True(t, parent.config.ContentOnly)
	_, err := parent.configuration.Execute(fixture.ctx, agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, AgentID: agentconfig.OwnIntakeAgentID, Operation: "enable", Key: uuid.NewString(), Absent: true})
	require.NoError(t, err)
	profile := aicapability.ModelProfile{
		ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterKind: "openai-compatible", AdapterPolicyVersion: aicapability.ChatImageAdapterPolicy,
		UsageMappingVersion: "openai-text-v1", BillingMode: aicapability.ModelUsageOnly, PromptVersion: aicapability.IntakeProposalPrompt, OutputSchemaVersion: aicapability.IntakeProposalOutput,
		ConnectionID: aicapability.ScopedCommandID("uc-", "fixture", "B", "admin", "intake"), ClientName: aicapability.ScopedCommandID("um-", "fixture", "B", "admin", "intake"),
		EndpointIdentityDigest: governed.EndpointIdentityDigest(governed.TitlePilotOpenAIEndpoint),
		RoutingPolicyVersion:   "intake-simulation-v1", CredentialVersion: "channel-credential-v1:synthetic",
		MaximumPromptTokens: 60000, MaximumCompletionTokens: 4000, MaximumInputBytes: aicapability.MaximumChatImageWire, MaximumOutputBytes: 28 << 10, DeadlineBound: 10 * time.Second,
	}
	only := &isolatedIntakeProposal{organization: "B", private: private, allowSend: func(context.Context, proposalContext) bool { return true }, resolve: func(ctx context.Context, in aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
		if in.OrganizationID != "B" || in.Operation != aicapability.OperationOwnProductIntake {
			return governed.QualifiedRoute{}, intake.ErrInvalid
		}
		return governed.QualifiedRoute{Profile: profile, Endpoint: governed.TitlePilotOpenAIEndpoint, APIKey: "synthetic"}, nil
	}, transport: acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		runner.sends++
		body, _ := io.ReadAll(r.Body)
		if bytes.Count(body, []byte("data:image/png;base64,")) != 4 {
			return nil, intake.ErrInvalid
		}
		resp := httptest.NewRecorder()
		resp.Header().Set("Content-Type", "application/json")
		encoded, _ := json.Marshal(runner.output)
		if profile.PromptVersion == aicapability.IntakeProposalPromptV2 {
			require.Contains(t, string(body), `"strict":true`)
			var wire struct {
				Messages []struct{ Content json.RawMessage }
			}
			require.NoError(t, json.Unmarshal(body, &wire))
			var parts []struct{ Text string }
			require.NoError(t, json.Unmarshal(wire.Messages[1].Content, &parts))
			var table proposalInputTable
			require.NoError(t, json.Unmarshal([]byte(parts[0].Text), &table))
			require.Len(t, table.Photos, 3)
			require.Len(t, table.References, 1)
			if profile.OutputSchemaVersion == aicapability.IntakeProposalOutputBound {
				textKey := "N1" + table.Photos[0][2:]
				require.Equal(t, "Cotton", table.Text[textKey])
				require.Contains(t, string(body), fmt.Sprintf(`"enum":["",%q]`, textKey))
				require.Contains(t, string(body), fmt.Sprintf(`"enum":[%q,%q,%q]`, table.Photos[0], table.Photos[1], table.Photos[2]))
				require.Contains(t, string(body), fmt.Sprintf(`"enum":[%q,%q,%q,%q]`, table.Photos[0], table.Photos[1], table.Photos[2], table.References[0]))
			}
			output := fmt.Sprintf(`{"title":{"value":"New title","sources":[%q],"text":""},"description":null,"brand":null,"attributes":[],"variants":[],"photos":[{"id":%q,"use":"common","reason":"Use white background","variant":0},{"id":%q,"use":"common","reason":"Context","variant":0},{"id":%q,"use":"skip","reason":"Same angle","variant":0}],"questions":[],"gaps":[]}`, table.Photos[0], table.Photos[0], table.Photos[1], table.Photos[2])
			if runner.reject {
				// A nonconforming response must still be rejected even with strict output.
				output = strings.Replace(output, `"text":""`, `"text":"not-in-the-source-table"`, 1)
			}
			encoded, _ = json.Marshal(output)
		}
		if runner.sends == 2 {
			encoded = []byte(`"{}"`)
		}
		_, _ = fmt.Fprintf(resp, `{"id":"simulated","model":"%s","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":53,"total_tokens":153,"prompt_tokens_details":{"cached_tokens":0}}}`, profile.ModelID, encoded)
		return resp.Result(), nil
	})}
	require.Nil(t, chat.proposals)
	rootRuntime := &productAgentApplication{content: parent}
	originalConfig := parent.config
	parent.config.ContentImageConfigurationOnly = true
	parent.config.CurrentTextPolicies = &proposalPolicyReader{}
	parent.config.ChannelCredentials = selectionChannelSecrets{}
	production := &AIWorkbenchDependencies{DB: fixture.ownerDB, ChatImages: private, AllowedOrganizationIDs: []string{"B"}, OwnIntakeTrial: &aiworkbench.OwnIntakeTrial{
		Organization: "B", Connection: profile.ConnectionID, Credential: profile.CredentialVersion}}
	require.NoError(t, chat.installOwnedIntakeTrial(fixture.ctx, rootRuntime, production, media.ReadOwnIntake))
	require.NotNil(t, rootRuntime.ownIntakeTrial, "the main catalog uses the root while Chat uses the content runtime")
	require.Nil(t, parent.ownIntakeTrial)
	chat.proposals, parent.config = nil, originalConfig
	wrong := *only
	wrong.organization = "foreign"
	require.Error(t, chat.installIntakeProposal(&wrong, media.ReadOwnIntake))
	require.Nil(t, chat.proposals)
	require.NoError(t, chat.installIntakeProposal(only, media.ReadOwnIntake))
	require.NotNil(t, chat.proposals)
	runner.runtime = chat.proposals.runner
	chat.proposals.runner = runner
	chat.proposals.organization = "other"
	read := func() ownIntakeView {
		var v ownIntakeView
		require.NoError(t, json.Unmarshal(call("GET", path, "", nil, 200), &v))
		return v
	}
	require.Nil(t, read().Draft)
	chat.proposals.organization = "B"
	require.NotNil(t, read().Draft)
	var screenshot bytes.Buffer
	require.NoError(t, png.Encode(&screenshot, image.NewRGBA(image.Rect(0, 0, 7, 7))))
	photos := save.Images
	title := "Manual title"
	form := proposalForm{Title: title, Mode: "single", Images: []string{photos[0].URL, photos[1].URL, photos[2].URL}, Common: []string{photos[0].URL, photos[2].URL},
		Single: editorRow{ID: uuid.NewString(), SKU: "TRAY-01", Price: "9.90", Currency: "USD", Stock: "0", Images: []string{photos[1].URL}, Attributes: map[string]string{}}, Rows: []editorRow{}, Attributes: []editorAttribute{}, Specs: []editorSpec{}, Removed: []string{}}
	raw, _ := json.Marshal(form)
	cmd := proposalCommand{Kind: "reference", Input: &proposalInput{Photos: photos, Notes: "Cotton"}, Files: [][]byte{screenshot.Bytes()}, Form: raw}
	post := func(id string, body proposalCommand, status int) *proposalView {
		result := call("POST", path+"/proposal", id, body, status)
		if status != 200 {
			return nil
		}
		var v ownIntakeView
		require.NoError(t, json.Unmarshal(result, &v))
		require.NotNil(t, v.Draft)
		return v.Draft
	}
	id := uuid.NewString()
	capacity := private.Capacity
	private.Capacity = intakeMissingClose{capacity}
	post(id, cmd, 503)
	pending := read().Draft
	require.True(t, pending.ReferencesPending)
	require.Equal(t, id, pending.LastAction)
	private.Capacity = capacity
	changed := cmd
	changed.Expected = pending.Revision
	edited := form
	edited.Title = "Updated while pending"
	changed.Form, _ = json.Marshal(edited)
	post(uuid.NewString(), changed, 409)
	require.Len(t, objects.objects, 1)
	require.EqualValues(t, 1, post(id, cmd, 200).Revision)
	require.False(t, read().Draft.ReferencesPending)
	require.EqualValues(t, 1, post(id, cmd, 200).Revision)
	cmd.Input.Notes = "Changed"
	post(id, cmd, 409)
	cmd.Input.Notes = "Cotton"
	post(uuid.NewString(), cmd, 409)
	require.Len(t, objects.objects, 1)
	require.Zero(t, runner.starts)
	claim := proposalCommand{Kind: "claim", Expected: 1}
	key := uuid.NewString()
	chat.proposals.allowSend = denyIntakeProposalSend
	blocked := read().Draft
	require.False(t, blocked.CanAnalyze)
	post(key, claim, 503)
	require.Empty(t, read().Draft.Request)
	require.Zero(t, runner.sends)
	chat.proposals.allowSend = only.allowSend
	profile.PromptVersion = "not-intake"
	require.False(t, read().Draft.Available)
	post(key, claim, 503)
	require.Empty(t, read().Draft.Request)
	require.Zero(t, runner.starts)
	profile.PromptVersion = aicapability.IntakeProposalPrompt
	require.True(t, read().Draft.Available)
	v := post(key, claim, 200)
	if v.Proposal == nil {
		var outcomes []string
		fixture.ownerDB.Raw("select outcome from ai_invocations").Scan(&outcomes)
		t.Logf("isolation sends=%d outcomes=%v", runner.sends, outcomes)
	}
	require.NotNil(t, v.Proposal)
	require.Equal(t, v, post(key, claim, 200))
	post(uuid.NewString(), claim, 409)
	require.Equal(t, v, read().Draft)
	receipt := v.Proposal
	chat.ownIntake.WithMedia(nil)
	outage := read().Draft
	require.True(t, outage.PhotosPending)
	require.Equal(t, key, outage.Request)
	require.Equal(t, v.Copy, outage.Copy)
	require.Nil(t, outage.Proposal)
	chat.ownIntake.WithMedia(media)
	require.Equal(t, v, read().Draft)
	runner.hide = true
	require.Equal(t, key, read().Draft.Request)
	require.Nil(t, read().Draft.Proposal)
	runner.hide = false
	adopt := proposalCommand{Kind: "adopt", Input: cmd.Input, Expected: 2, Form: raw, Select: &proposalSelection{Digest: receipt.Digest, Fields: []string{"title"}}}
	post(uuid.NewString(), adopt, 400)
	form.Title = "Confirmed title"
	adopt.Form, _ = json.Marshal(form)
	chat.proposals.allowSend = denyIntakeProposalSend
	profile.PromptVersion = "not-intake"
	require.False(t, read().Draft.Available)
	require.NotNil(t, read().Draft.Proposal)
	require.Equal(t, []string{"title"}, post(uuid.NewString(), adopt, 200).Adopted)
	require.Equal(t, 1, runner.sends)
	chat.proposals.allowSend = only.allowSend
	profile.PromptVersion = aicapability.IntakeProposalPrompt
	chat.proposals.organization = "elsewhere"
	require.Equal(t, "draft_unavailable", read().State)
	chat.proposals.organization = "B"
	edit := proposalCommand{Kind: "edit", Expected: 3, Form: adopt.Form, Input: cmd.Input, Save: &save}
	post(uuid.NewString(), edit, 400)
	var command map[string]any
	require.NoError(t, json.Unmarshal(save.Command, &command))
	product := command["product"].(map[string]any)
	product["title"] = form.Title
	row := product["variants"].([]any)[0].(map[string]any)
	row["sourceId"] = form.Single.ID
	row["stock"] = 0
	row["title"] = form.Title
	row["attributes"] = map[string]string{}
	save.Command, _ = json.Marshal(command)
	rev := post(uuid.NewString(), edit, 200).Revision
	saveKey := uuid.NewString()
	call("POST", path, saveKey, save, 409)
	save.DraftRevision = rev
	call("POST", path, saveKey, save, 200)
	actual := read()
	require.Equal(t, "saved", actual.State)
	require.Equal(t, form.Title, actual.Title)
	require.NotEmpty(t, actual.ItemID)
	call("POST", path, saveKey, save, 200)
	post(uuid.NewString(), adopt, 409)
	var count int
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM product_collection_operations WHERE command_key=?", saveKey).Scan(&count).Error)
	require.Equal(t, 1, count)
	require.Equal(t, 1, runner.starts)
	require.Equal(t, 1, runner.sends)
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM ai_invocations WHERE invocation_id=? AND billing_mode='usage_only' AND total_tokens=153", receipt.Invocation).Scan(&count).Error)
	require.Equal(t, 1, count)
	t.Log("One isolated Chat claim, one governed four-image call, one usage-only invocation, one saved item")
	// Separate card with a definite invalid response and trustworthy usage.
	root := path[:strings.LastIndex(path, "/")]
	message := uuid.NewString()
	call("POST", root, message, nil, 200)
	path = root + "/" + message
	require.Empty(t, read().Draft.Copy)
	post(uuid.NewString(), cmd, 200)
	secondKey := uuid.NewString()
	invalid := post(secondKey, claim, 200)
	require.Equal(t, "invalid", invalid.Outcome)
	var rejection string
	require.NoError(t, fixture.ownerDB.Raw("SELECT convert_from(payload,'UTF8')::jsonb->'State'->'Unresolved'->>0 FROM product_agent_runs WHERE request_key=?", secondKey).Scan(&rejection).Error)
	require.Equal(t, &intake.ValidationIssue{Field: "candidate", Code: "image_reference"}, intake.IssueFromToken(rejection))
	require.Equal(t, invalid, read().Draft)
	require.Equal(t, invalid, post(secondKey, claim, 200))
	require.Nil(t, invalid.Proposal)
	require.Equal(t, 2, runner.sends)
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM ai_invocations WHERE billing_mode='usage_only' AND total_tokens=153").Scan(&count).Error)
	require.Equal(t, 2, count)

	// Simulate the version switch after a terminal v1 failure on an existing card.
	chat.proposals.structured = true
	profile.PromptVersion, profile.OutputSchemaVersion = aicapability.IntakeProposalPromptV2, aicapability.IntakeProposalOutputBound
	if strings.Contains(t.Name(), "/frozen-output/") {
		profile.OutputSchemaVersion = aicapability.IntakeProposalOutputV2
	}
	chat.proposals.allowSend = denyIntakeProposalSend
	retry := proposalCommand{Kind: "claim", Expected: invalid.Revision, Previous: secondKey, Protocol: aiworkbench.OwnProposalV2}
	require.False(t, read().Draft.CanReanalyze)
	post(uuid.NewString(), retry, 503)
	chat.proposals.allowSend = only.allowSend
	runner.hide = true
	post(uuid.NewString(), retry, 409)
	runner.hide = false
	require.True(t, read().Draft.CanReanalyze)
	wrongRetry := retry
	wrongRetry.Previous = uuid.NewString()
	post(uuid.NewString(), wrongRetry, 409)
	wrongRetry = retry
	wrongRetry.Protocol = ""
	post(uuid.NewString(), wrongRetry, 409)
	require.Equal(t, 2, runner.sends)
	nextKey := uuid.NewString()
	historical := profile.OutputSchemaVersion == aicapability.IntakeProposalOutputV2
	runner.reject = historical
	retryResult := post(nextKey, retry, 200)
	sends := 3
	if historical {
		// The same message has a failed v1 and a failed v2. Rebuild the
		// original v2 fingerprint even though the current schema is bound.
		require.True(t, retryResult.Reanalyzed)
		require.Equal(t, "invalid", retryResult.Outcome)
		require.True(t, retryResult.CanRetryOnce)
		profile.OutputSchemaVersion = aicapability.IntakeProposalOutputBound
		require.Equal(t, retryResult, read().Draft)
		manual := proposalCommand{Kind: "claim", Previous: nextKey, Expected: retryResult.Revision, Protocol: aiworkbench.OwnProposalV2, RetryOnce: true}
		chat.proposals.allowSend = denyIntakeProposalSend
		require.False(t, read().Draft.CanRetryOnce)
		post(uuid.NewString(), manual, 503)
		chat.proposals.allowSend = only.allowSend
		runner.hide = true
		require.False(t, read().Draft.CanRetryOnce)
		post(uuid.NewString(), manual, 409)
		runner.hide = false
		bad := manual
		bad.RetryOnce = false
		post(uuid.NewString(), bad, 409)
		bad = manual
		bad.Previous = secondKey
		post(uuid.NewString(), bad, 409)
		require.Equal(t, sends, runner.sends)
		runner.reject = false
		prevKey := nextKey
		nextKey, retry = uuid.NewString(), manual
		retryResult = post(nextKey, retry, 200)
		require.True(t, retryResult.Retried)
		require.False(t, retryResult.CanRetryOnce)
		require.Equal(t, nextKey, retryResult.Request)
		require.NotNil(t, retryResult.Proposal)
		require.NotEmpty(t, retryResult.Proposal.Run)
		require.NotEmpty(t, retryResult.Proposal.Invocation)
		require.Equal(t, retryResult, post(uuid.NewString(), retry, 200))
		require.Equal(t, prevKey, post(prevKey, proposalCommand{Kind: "claim", Expected: invalid.Revision, Previous: secondKey, Protocol: aiworkbench.OwnProposalV2}, 200).Request)
		sends++
	}
	require.Equal(t, !historical, retryResult.Reanalyzed)
	require.NotNil(t, retryResult.Proposal)
	require.Equal(t, "New title", retryResult.Proposal.Result.Title.Value)
	require.Equal(t, invalid.Copy, retryResult.Copy)
	require.Equal(t, retryResult, post(nextKey, retry, 200))
	if !historical {
		post(uuid.NewString(), retry, 409)
	}
	require.Equal(t, retryResult, read().Draft)
	require.False(t, post(secondKey, claim, 200).CanReanalyze)
	require.Equal(t, sends, runner.sends)
	// Read an already-frozen output under the current live route. Its
	// own snapshot remains authoritative even if the output revision changed.
	profile.OutputSchemaVersion = aicapability.IntakeProposalOutputBound
	require.Equal(t, retryResult, read().Draft)
	if !historical {
		post(uuid.NewString(), retry, 409)
	}
	require.Equal(t, sends, runner.sends)
	// Close dispatch. Restore, adopt only the selected title, then save and
	// replay the same creation receipt. The existing gallery stays unchanged.
	chat.proposals.allowSend = denyIntakeProposalSend
	require.NotNil(t, read().Draft.Proposal)
	form.Title = "New title"
	adopt.Form, _ = json.Marshal(form)
	adopt.Expected = retryResult.Revision
	post(uuid.NewString(), adopt, 409)
	adopt.Select.Digest = retryResult.Proposal.Digest
	accepted := post(uuid.NewString(), adopt, 200)
	require.Equal(t, []string{"title"}, accepted.Adopted)
	require.Equal(t, accepted, read().Draft)
	form.Single.SKU = "TRAY-02"
	row["sku"] = form.Single.SKU
	row["title"], product["title"] = form.Title, form.Title
	save.Command, _ = json.Marshal(command)
	save.DraftRevision = 0
	edit.Form, _ = json.Marshal(form)
	edit.Expected = accepted.Revision
	save.DraftRevision = post(uuid.NewString(), edit, 200).Revision
	newSaveKey := uuid.NewString()
	call("POST", path, newSaveKey, save, 200)
	saved := read()
	require.Equal(t, "saved", saved.State)
	require.NotEmpty(t, saved.ItemID)
	require.NotEqual(t, actual.ItemID, saved.ItemID)
	require.Equal(t, form.Title, saved.Title)
	call("POST", path, newSaveKey, save, 200)
	require.Equal(t, saved.ItemID, read().ItemID)
	post(uuid.NewString(), retry, 409)
	require.Equal(t, sends, runner.sends)
	chat.proposals.allowSend = only.allowSend
	t.Log("Reopened the confirmed v2 suggestion and recovered its one saved item with no repeat inference")
	// A fresh v2 failure has one manual attempt, even when it also fails.
	runner.reject = true
	message = uuid.NewString()
	call("POST", root, message, nil, 200)
	path = root + "/" + message
	post(uuid.NewString(), cmd, 200)
	firstV2 := proposalCommand{Kind: "claim", Expected: 1, Protocol: aiworkbench.OwnProposalV2}
	v2Key := uuid.NewString()
	final := post(v2Key, firstV2, 200)
	require.Equal(t, "invalid", final.Outcome)
	require.NotEmpty(t, final.Reason)
	require.NoError(t, fixture.ownerDB.Raw("SELECT convert_from(payload,'UTF8')::jsonb->'State'->'Unresolved'->>0 FROM product_agent_runs WHERE request_key=?", v2Key).Scan(&rejection).Error)
	require.Equal(t, &intake.ValidationIssue{Field: "title", Code: "source_evidence"}, intake.IssueFromToken(rejection))
	require.Nil(t, final.Proposal)
	require.False(t, final.CanReanalyze)
	require.True(t, final.CanRetryOnce)
	sends++
	manual := proposalCommand{Kind: "claim", Expected: final.Revision, Protocol: aiworkbench.OwnProposalV2, Previous: v2Key, RetryOnce: true}
	missing := manual
	missing.RetryOnce = false
	post(uuid.NewString(), missing, 409)
	require.Equal(t, final, read().Draft)
	require.Equal(t, sends, runner.sends)
	retryID := uuid.NewString()
	finished := post(retryID, manual, 200)
	sends++
	require.Equal(t, "invalid", finished.Outcome)
	require.True(t, finished.Retried)
	require.False(t, finished.CanRetryOnce)
	require.False(t, finished.CanReanalyze)
	require.Equal(t, finished, post(retryID, manual, 200))
	require.Equal(t, finished, post(uuid.NewString(), manual, 200))
	require.Equal(t, finished, read().Draft)
	require.False(t, post(v2Key, firstV2, 200).CanRetryOnce)
	manual.Previous, manual.Expected = retryID, finished.Revision
	post(uuid.NewString(), manual, 409)
	require.Equal(t, sends, runner.sends)
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM ai_invocations WHERE billing_mode='usage_only' AND total_tokens=153").Scan(&count).Error)
	require.Equal(t, sends, count)
	// Loss of approval after claim leaves the original attempt visible
	// and spent, even when the worker could not start.
	message = uuid.NewString()
	call("POST", root, message, nil, 200)
	path = root + "/" + message
	post(uuid.NewString(), cmd, 200)
	v2Key = uuid.NewString()
	final = post(v2Key, firstV2, 200)
	require.True(t, final.CanRetryOnce)
	manual.Previous, manual.Expected = v2Key, final.Revision
	runner.beforeStart = func() { chat.proposals.allowSend = denyIntakeProposalSend }
	post(uuid.NewString(), manual, 403)
	chat.proposals.allowSend = only.allowSend
	lost := read().Draft
	require.True(t, lost.Retried)
	require.False(t, lost.CanRetryOnce)
	require.Empty(t, lost.Outcome)
	require.Equal(t, lost, post(uuid.NewString(), manual, 200))
	require.Equal(t, sends+1, runner.sends)

	// A second window edits the material or saves the product after usage
	// authorization, during the final route read. Do not send the paid retry.
	runner.beforeStart = nil
	message = uuid.NewString()
	call("POST", root, message, nil, 200)
	path = root + "/" + message
	post(uuid.NewString(), cmd, 200)
	v2Key = uuid.NewString()
	final = post(v2Key, firstV2, 200)
	require.True(t, final.CanRetryOnce)
	manual.Previous, manual.Expected = v2Key, final.Revision
	before := runner.sends
	executor := runner.runtime.(*ownIntakeApplication).executor
	authorize, resolve := executor.AuthorizeInvocation, executor.Resolve
	defer func() { executor.AuthorizeInvocation, executor.Resolve = authorize, resolve }()
	authorized, changedInput := false, false
	executor.AuthorizeInvocation = func(ctx context.Context, r aicapability.InvocationRecord) error {
		err := authorize(ctx, r)
		authorized = err == nil
		return err
	}
	executor.Resolve = func(ctx context.Context, in aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
		route, err := resolve(ctx, in)
		if authorized && !changedInput {
			changedInput = true
			if historical {
				form.Single.SKU = "TRAY-03"
				row["sku"] = form.Single.SKU
				save.Command, _ = json.Marshal(command)
				save.DraftRevision = 0
				edit.Expected = final.Revision + 1
				edit.Form, _ = json.Marshal(form)
				save.DraftRevision = post(uuid.NewString(), edit, 200).Revision
				call("POST", path, uuid.NewString(), save, 200)
			} else {
				revised := *cmd.Input
				revised.Notes = "Linen"
				post(uuid.NewString(), proposalCommand{Kind: "edit", Input: &revised, Form: cmd.Form, Expected: final.Revision + 1}, 200)
			}
		}
		return route, err
	}
	stale := post(uuid.NewString(), manual, 200)
	require.True(t, changedInput)
	require.Equal(t, before, runner.sends)
	require.True(t, stale.Retried)
	require.Equal(t, "not_sent", stale.Outcome)
	require.False(t, stale.CanRetryOnce)
	if historical {
		require.Equal(t, "saved", read().State)
	} else {
		modified := read().Draft
		require.Equal(t, "Linen", modified.Copy.Input.Notes)
		restored := post(uuid.NewString(), proposalCommand{Kind: "edit", Input: cmd.Input, Form: cmd.Form, Expected: modified.Revision}, 200)
		require.Equal(t, stale.Request, restored.Request)
		require.Equal(t, "not_sent", restored.Outcome)
		require.False(t, restored.CanRetryOnce)
	}
	require.Equal(t, before, runner.sends)
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM saas_organization_resource_reservations").Scan(&count).Error)
	require.Zero(t, count)
}
