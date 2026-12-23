package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/dataacquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

const savedMarketGoal = "我想在美国 Shopify 店试卖收纳用品，用现有资料找值得核实的方向，说明为什么并准备上架。"

type observedGoalRow struct {
	CurrentSaved                                                                              int
	Ref, Title, Site, CapturedAt, Currency, PriceBasis, Applicability, CostStatus, Pack, Unit string
	Price                                                                                     *float64
	AssessmentAvailable                                                                       bool
}
type observedGoalPage struct {
	Status                    string
	Rows                      []observedGoalRow
	Warnings                  []string
	Incomplete, NextAvailable bool
}
type observingGoalModel struct{ decisions atomic.Int32 }

type goalExecRoles struct {
	organizationIdentityResolver
	role string
}

func (g goalExecRoles) Resolve(ctx context.Context, p httproute.OrganizationAccessPolicy, in workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	id, err := g.organizationIdentityResolver.Resolve(ctx, p, in)
	if err == nil {
		id.Roles = []string{g.role, authz.EnterpriseRoleKey("B", 4)}
	}
	return id, err
}

type goalAgentCustomModule struct{}

func (goalAgentCustomModule) RoleModules(_ context.Context, org string, keys []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, key := range keys {
		if key == authz.EnterpriseRoleKey(org, 4) {
			out[key] = []string{"chat", "projects", "data-mine", "data-market"}
		}
		if key == authz.EnterpriseRoleKey(org, 3) {
			out[key] = []string{"agent-custom"}
		}
	}
	return out, nil
}

func (m *observingGoalModel) Quote(context.Context, agent.ModelInput) (agent.Quote, error) {
	return agent.Quote{Known: true, Tokens: 10, Currency: "USD"}, nil
}

// This double sees the user's sentence and the real outputs in the ADK history.
// It has no pointer to the fixture, branch, database, generated IDs or clock.
func (m *observingGoalModel) Decide(_ context.Context, in agent.ModelInput) (agent.ModelResult, error) {
	m.decisions.Add(1)
	allowed := map[string]commercetool.ToolRef{}
	if len(in.GoalTools) != 4 {
		return agent.ModelResult{}, fmt.Errorf("expected four allowed tool descriptions")
	}
	for _, t := range in.GoalTools {
		if t.Ref.Validate() != nil || strings.TrimSpace(t.Description) == "" {
			return agent.ModelResult{}, fmt.Errorf("invalid allowed goal tool")
		}
		b, _ := json.Marshal(t)
		var dto map[string]json.RawMessage
		if json.Unmarshal(b, &dto) != nil || len(dto) != 2 {
			return agent.ModelResult{}, fmt.Errorf("allowed tool exposes private schema")
		}
		n := strings.TrimPrefix(t.Ref.ID, "product.research.goal_")
		if !slices.Contains([]string{"discover", "samples", "inspect", "assessment"}, n) || allowed[n].ID != "" {
			return agent.ModelResult{}, fmt.Errorf("unexpected/duplicate catalog item %q", t.Ref.ID)
		}
		allowed[n] = t.Ref
	}
	r := agent.ModelResult{InvocationID: in.InvocationID, Usage: agent.ObservedUsage{Known: true, Tokens: 3, Currency: "USD"}}
	var tools []agent.Observation
	for _, o := range in.History {
		if o.Tool.ID != "" {
			tools = append(tools, o)
		}
	}
	tool := func(name string, input *agent.ObservationInput) {
		r.Action = agent.Action{Kind: "tool", Tool: allowed[name], ObservationInput: input}
	}
	if len(tools) == 0 {
		if in.GoalSummary == "不查资料，请帮我准备已有商品上架。" {
			b, err := json.Marshal(goalresult.Result{Text: "请选择已有商品和 Shopify 店铺。", ListingSuggested: true})
			if err != nil {
				return r, err
			}
			r.Action = agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: goalresult.Kind, Payload: b}}
			return r, nil
		}
		tool("discover", nil)
		return r, nil
	}
	obs := tools[len(tools)-1]
	if strings.Contains(string(obs.Output), `"proof":`) {
		return r, fmt.Errorf("opaque database proof reached the governed model")
	}
	var data observedGoalPage
	if err := json.Unmarshal(obs.Output, &data); err != nil {
		return r, err
	}
	refs := func(rows []observedGoalRow) *agent.ObservationInput {
		out := &agent.ObservationInput{CallID: obs.CallID}
		for _, row := range rows {
			out.Refs = append(out.Refs, row.Ref)
		}
		return out
	}
	finish := func(answer string, inputs ...agent.ObservationInput) {
		b, _ := json.Marshal(goalresult.Result{Text: answer, Sources: inputs})
		r.Action = agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: goalresult.Kind, Payload: b}}
	}
	switch obs.Tool.ID {
	case "product.research.goal_discover":
		switch {
		case data.Incomplete || data.Status == "PROJECT_PAGE_INCOMPLETE":
			finish("研究项目列表还没读全，请指定要查看的研究项目。", *refs(data.Rows))
			return r, nil
		case data.Status == "PROJECT_CHOICE_REQUIRED" && len(data.Rows) > 1:
			finish("有多个可读研究项目，请指定其中一个，我再查看它的样本。", *refs(data.Rows))
			return r, nil
		case data.Status != "READY" || len(data.Rows) != 1:
			return r, fmt.Errorf("no uniquely authorized project in %s", obs.Output)
		}
		tool("samples", refs(data.Rows))
	case "product.research.goal_samples":
		if data.NextAvailable {
			finish("本次只读到部分资料，还有未读样本；应继续核对剩余资料，不能判断市场需求。", *refs(data.Rows))
			break
		}
		if data.Incomplete {
			finish("本次只读到部分资料，请核实原样本版本和读取权限；这不代表没有市场需求。", *refs(data.Rows))
			break
		}
		if len(data.Rows) < 2 {
			finish("这个项目没有足够的已保存样本；需要补充同日同口径报价，不能据此判断需求。", *refs(data.Rows))
			break
		}
		tool("inspect", refs(data.Rows[:2]))
	case "product.research.goal_inspect":
		if len(data.Rows) == 2 && (data.Status == "PRICE_BASIS_INCOMPLETE" || data.Status == "COMPARISON_BASIS_DIFFERS" && data.Rows[0].Pack != data.Rows[1].Pack) {
			if !slices.Contains(data.Warnings, "DO_NOT_RANK_BY_UNIT_PRICE") {
				return r, fmt.Errorf("missing comparison warning: %s", obs.Output)
			}
			if data.Status == "PRICE_BASIS_INCOMPLETE" {
				finish("有报价，但包装或计量单位缺失，请补齐原始规格后再比较，不能按单价排序。", *refs(data.Rows))
			} else {
				finish("两条报价的包装件数不同，请先核实同规格报价，不能按单价排序。", *refs(data.Rows))
			}
			return r, nil
		}
		if len(data.Rows) != 2 || data.Rows[0].Price == nil || data.Rows[1].Price == nil {
			return r, fmt.Errorf("incomplete inspected quotes %s", obs.Output)
		}
		for _, row := range data.Rows {
			if row.Currency != "USD" || row.PriceBasis != "displayed_listing_offer" || row.Pack != "1 piece" || row.Unit != "piece" {
				return r, fmt.Errorf("fixture must provide recorded currency/offer and single-piece basis: %+v", row)
			}
		}
		if slices.Contains(data.Warnings, "COMPARISON_BASIS_DIFFERS") || data.Rows[0].CapturedAt != data.Rows[1].CapturedAt {
			a, b := data.Rows[0], data.Rows[1]
			finish(fmt.Sprintf("两条已存报价采于不同时间：%s %s %.2f；%s %s %.2f。先核实同日价格，不按差价排名。", a.CapturedAt, a.Currency, *a.Price, b.CapturedAt, b.Currency, *b.Price), *refs(data.Rows))
		} else {
			for _, row := range data.Rows {
				if row.AssessmentAvailable && row.CurrentSaved > 0 {
					tool("assessment", refs([]observedGoalRow{row}))
					return r, nil
				}
			}
			finish("两条已保存报价可以对照，但没有可读的已存经营评估，不能据此判断利润。", *refs(data.Rows))
		}
	case "product.research.goal_assessment":
		inspect := tools[len(tools)-2]
		var i observedGoalPage
		if err := json.Unmarshal(inspect.Output, &i); err != nil {
			return r, err
		}
		if len(i.Rows) != 2 || i.Rows[0].Price == nil || i.Rows[1].Price == nil {
			return r, fmt.Errorf("assessment missing comparative evidence")
		}
		ri := agent.ObservationInput{CallID: inspect.CallID, Refs: []string{i.Rows[0].Ref, i.Rows[1].Ref}}
		if len(data.Rows) == 0 || data.Rows[0].Applicability != "CURRENT" {
			finish("只有样本报价，缺少当前经营评估，不推断利润。", ri, *refs(data.Rows))
			break
		}
		if data.Rows[0].CostStatus != "INSUFFICIENT_INPUT" {
			return r, fmt.Errorf("fixture must preserve original assessment status: %s", data.Rows[0].CostStatus)
		}
		finish(fmt.Sprintf("值得先核实单件水槽下收纳架：两款已存报价分别为 %.2f 和 %.2f 美元。已保存的经营评估仍缺少成本数据，不能据此判断销量或利润。下一步先核实同规格到岸成本，再决定是否准备上架。", *i.Rows[0].Price, *i.Rows[1].Price), ri, *refs(data.Rows))
	default:
		return r, fmt.Errorf("unexpected tool %q", obs.Tool.ID)
	}
	return r, nil
}
func TestOrdinaryChatSavedMarketGoal(t *testing.T) {
	for _, name := range []string{"comparable", "conflicting dates", "empty", "old link", "partial page", "no saved assessment", "discover unique", "discover multiple", "discover partial", "missing unit", "different packs"} {
		t.Run(name, func(t *testing.T) {
			testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{plainReply: true, transport: func(_ *testing.T, calls *atomic.Int32) http.RoundTripper {
				return acquisitionHTTPTransport(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					return nil, fmt.Errorf("ordinary paid provider must not be used")
				})
			}, exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, s *httptest.Server, _ *collection.Service, legacy, plans *atomic.Int32) {
				ctx, tz := context.WithTimeout(ctx, time.Minute)
				defer tz()
				require.NoError(t, ps.InstallSchema(f.owner))
				store, err := ps.New(f.owner)
				require.NoError(t, err)
				projectAuth := &projectSources{resolver: app.agent.resolver, policy: app.agent.authorizer}
				projects := &pc.Service{Store: store, Authorize: projectAuth.authorize}
				pScope := pc.Scope{OrganizationID: "B", ActorID: "admin"}
				project, err := store.Commit(ctx, pScope, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "美国收纳样本", Goal: "核对现有资料", Kind: "PRODUCT_RESEARCH"}}, nil)
				require.NoError(t, err)
				owner := newSavedGoalOwner(t, f.owner, project.ID)
				now := time.Now().UTC().Truncate(time.Second)
				discover := strings.HasPrefix(name, "discover ")
				hasAssessment := name == "comparable" || name == "discover unique"
				hasOffers := hasAssessment || name == "conflicting dates" || name == "no saved assessment" || name == "missing unit" || name == "different packs"
				var savedAssessmentCandidate string
				var savedCollectionItem string
				var savedCollectionRevision int64
				if hasOffers {
					second := now
					if name == "conflicting dates" {
						second = now.Add(-48 * time.Hour)
					}
					a := goalStorageSample("B000123456", "Adjustable under-sink organizer", "1 piece", 29.99, now)
					b := goalStorageSample("B000123457", "Fixed under-sink organizer", "1 piece", 24.99, second)
					if name == "different packs" {
						b.Attributes["pack"] = "2 pieces"
					}
					if name == "missing unit" {
						delete(b.Attributes, "unit")
					}
					saved := owner.save(t, hasAssessment, a, b)
					require.Len(t, saved, 2)
					for _, c := range saved {
						page, e := owner.research.Assessments(owner.actor, owner.access.scope, project.ID, c.ID, 0)
						require.NoError(t, e)
						if len(page.Items) == 1 {
							savedAssessmentCandidate = c.ID
						}
					}
					savedCollectionItem, savedCollectionRevision = saved[0].Observation.Ref.Selection.ItemID, saved[0].Observation.Ref.Selection.Revision
				}
				if name == "old link" {
					stale := owner.save(t, false, goalStorageSample("B000123455", "Former organizer", "1 piece", 35, now))
					require.Len(t, stale, 1)
					sel := stale[0].Observation.Ref.Selection
					_, err = owner.products.Mutate(owner.actor, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: sel.ItemID, ExpectedRevision: sel.Revision})
					require.NoError(t, err)
				}
				if name == "partial page" {
					for start := 0; start < 21; start += 5 {
						var samples []dataacquisition.Evidence
						for j := start; j < min(start+5, 21); j++ {
							samples = append(samples, goalStorageSample(fmt.Sprintf("B%09d", j+100), fmt.Sprintf("Organizer %d", j), "1 piece", 19, now))
						}
						owner.save(t, false, samples...)
					}
				}
				owners := researchProjects{service: projects, auth: projectAuth}
				owner.research.Projects = owners
				app.agent.authorizer.SetRolePolicyReader(goalAgentCustomModule{})
				model := &observingGoalModel{}
				// Retain a distinct readable decoy for each explicitly bound scenario.
				// Unbound Chat instead lets the original project directory determine cardinality.
				addProject := func(scope pc.Scope, n int) pc.Receipt {
					t.Helper()
					v, e := store.Commit(ctx, scope, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: fmt.Sprintf("Other storage research %d", n), Goal: "Separate project", Kind: "PRODUCT_RESEARCH"}}, nil)
					require.NoError(t, e)
					return v
				}
				if !discover || name == "discover multiple" {
					addProject(pScope, 1)
				}
				if name == "discover partial" {
					for n := 0; n < 20; n++ {
						addProject(pScope, n)
					}
				}
				if name == "discover unique" {
					archived := addProject(pScope, 1)
					_, err = store.Commit(ctx, pScope, uuid.NewString(), pc.Command{Operation: "archive", ID: archived.ID, Expected: archived.Revision}, nil)
					require.NoError(t, err)
					addProject(pc.Scope{OrganizationID: "B", ActorID: "admin2"}, 2)
				}
				projectBinding := project.ID
				if discover {
					projectBinding = ""
				}
				profile := CommerceGoalProfile{ProjectID: projectBinding, RouteID: "offline-goal", Revision: "v1", Limits: agent.Limits{Steps: 16, ModelCalls: 8, Tokens: 400, CostMicros: 100, Currency: "USD", Runtime: time.Minute}}
				models := &CommerceGoalModels{Resolve: func(_ context.Context, id agent.ExecutionIdentity, c string) (CommerceGoalProfile, bool, error) {
					return profile, id == (agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}) && c != "", nil
				}, Bind: func(_ context.Context, p CommerceGoalProfile, _ []aicapability.PlainReplyTurn) (agent.GovernedModel, error) {
					if p != profile {
						return nil, agent.ErrInvalid
					}
					return model, nil
				}}
				require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, app.agent.store))
				create := workbenchCreateFixtureBody(t, s, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
				var c struct{ Conversation aiworkbench.Conversation }
				require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &c))
				base := workbenchChatBase + "/" + c.Conversation.ID
				before := func() map[string]int64 {
					out := map[string]int64{}
					for _, table := range []string{"research_commands", "research_assessments", "ai_workbench.execution_proposals", "ai_workbench.business_tasks", "saas_organization_resource_operations", "saas_organization_resource_reservations"} {
						var n int64
						require.NoError(t, f.owner.Table(table).Count(&n).Error)
						out[table] = n
					}
					return out
				}()
				key := uuid.NewString()
				body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion}
				raw := titleListingHTTP(t, s, "POST", base+"/messages", key, body, 200)
				var ack struct{ State, UserMessageID, AssistantMessageID string }
				require.NoError(t, json.Unmarshal(raw, &ack))
				require.Equal(t, "COMPLETE", ack.State, string(raw))
				record, found, err := app.agent.store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, ack.UserMessageID, ack.UserMessageID)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, c.Conversation.ID, record.State.Request.Binding.MessageGoal.ConversationID)
				require.Equal(t, projectBinding, record.State.Request.Binding.MessageGoal.ProjectID)
				require.Equal(t, savedMarketGoal, record.State.Request.GoalSummary)
				var seq []string
				var detail json.RawMessage
				var audit int64
				for _, o := range record.State.History {
					if o.Tool.ID == "" {
						continue
					}
					seq = append(seq, strings.TrimPrefix(o.Tool.ID, "product.research.goal_"))
					require.Equal(t, agent.StepCallID(record.State.RunID, o.Step), o.CallID)
					require.Equal(t, commercetool.AuditStatusRecorded, o.AuditStatus)
					var safe struct{ Payload []byte }
					require.NoError(t, f.owner.Table("product_agent_tool_calls").Select("payload").Where("run_id = ? AND call_id = ?", record.State.RunID, o.CallID).Take(&safe).Error)
					var trace commercetool.AuditRecord
					require.NoError(t, json.Unmarshal(safe.Payload, &trace))
					require.Equal(t, o.Tool.ID, trace.ToolID)
					require.Equal(t, ack.UserMessageID, trace.BusinessTaskID)
					require.Equal(t, record.State.RunID, trace.AgentRunID)
					require.Equal(t, commercetool.AuditOutcomeSucceeded, trace.Outcome)
					if o.Tool.ID == "product.research.goal_discover" {
						var page struct {
							Status string
							Rows   []observedGoalRow
							Proof  struct{ Pins []struct{ Project string } }
						}
						require.NoError(t, json.Unmarshal(o.Output, &page))
						switch name {
						case "discover multiple":
							require.Equal(t, "PROJECT_CHOICE_REQUIRED", page.Status)
							require.Len(t, page.Rows, 2)
						case "discover partial":
							require.Equal(t, "PROJECT_PAGE_INCOMPLETE", page.Status)
							require.Len(t, page.Rows, 20)
						default:
							require.Equal(t, "READY", page.Status)
							require.Len(t, page.Rows, 1)
							require.Len(t, page.Proof.Pins, 1)
							require.Equal(t, project.ID, page.Proof.Pins[0].Project)
						}
					}
					if strings.HasSuffix(o.Tool.ID, "_inspect") {
						detail = o.Output
					}
				}
				require.NoError(t, f.owner.Table("product_agent_tool_calls").Where("run_id = ?", record.State.RunID).Count(&audit).Error)
				require.EqualValues(t, len(seq), audit)
				expected := []string{"discover", "samples"}
				if name == "discover multiple" || name == "discover partial" {
					expected = []string{"discover"}
				}
				if hasOffers {
					expected = append(expected, "inspect")
					require.Contains(t, string(detail), "24.99")
					require.Contains(t, string(detail), "29.99")
				}
				if hasAssessment {
					expected = append(expected, "assessment")
				}
				require.Equal(t, expected, seq)
				require.EqualValues(t, len(seq)+1, model.decisions.Load())
				read := func() []byte { return titleListingHTTP(t, s, "GET", base, "", nil, 200) }
				state := read()
				var conversation struct {
					Messages []struct {
						ID, Kind, Content string
						CommerceGoal      *struct{ Text string }
					}
				}
				require.NoError(t, json.Unmarshal(state, &conversation))
				var answer string
				for _, m := range conversation.Messages {
					if m.ID == ack.AssistantMessageID {
						require.Equal(t, "COMMERCE_GOAL_REF", m.Kind)
						require.NotNil(t, m.CommerceGoal, string(state))
						answer = m.CommerceGoal.Text
					}
					if m.ID == ack.UserMessageID {
						require.Equal(t, savedMarketGoal, m.Content)
					}
				}
				require.NotEmpty(t, answer)
				// Inspect the projected user-facing response, not just the ADK terminal.
				switch name {
				case "discover partial":
					require.Contains(t, answer, "列表还没读全")
				case "discover multiple":
					require.Contains(t, answer, "请指定其中一个")
				case "missing unit", "different packs":
					require.Contains(t, answer, "不能按单价排序")
					require.Contains(t, answer, "24.99")
					require.Contains(t, answer, "29.99")
				case "comparable", "discover unique":
					require.Contains(t, answer, "经营评估仍缺少成本")
				case "conflicting dates":
					require.Contains(t, answer, "不按差价排名")
				case "no saved assessment":
					require.Contains(t, answer, "没有可读的已存经营评估")
				case "partial page":
					require.Contains(t, answer, "未读样本")
				case "old link":
					require.Contains(t, answer, "原样本版本")
				default:
					require.Contains(t, answer, "不能据此判断需求")
				}
				require.JSONEq(t, string(state), string(read()))
				deniedCode, denied, deniedErr := acquisitionHTTPRequest(s, "GET", base, "admin2", "B", "", "")
				require.NoError(t, deniedErr)
				require.Contains(t, []int{403, 404}, deniedCode)
				require.NotContains(t, string(denied), strings.Split(answer, "\n")[0])
				require.JSONEq(t, string(raw), string(titleListingHTTP(t, s, "GET", base+"/plain-replies/"+key, "", nil, 200)))
				require.EqualValues(t, len(seq)+1, model.decisions.Load())
				require.NoError(t, f.owner.Table("product_agent_tool_calls").Where("run_id = ?", record.State.RunID).Count(&audit).Error)
				require.EqualValues(t, len(seq), audit)
				require.Zero(t, legacy.Load())
				require.Zero(t, plans.Load())
				for table, n := range before {
					var got int64
					require.NoError(t, f.owner.Table(table).Count(&got).Error)
					require.Equal(t, n, got, table)
				}
				if name == "empty" {
					// The same admitted ordinary chat may answer without a research tool.
					// The original listing projection alone decides whether to display the hint.
					app.messageListings = &messageListingDependencies{}
					otherKey := uuid.NewString()
					ordinary := titleListingHTTP(t, s, "POST", base+"/messages", otherKey, map[string]string{"content": "不查资料，请帮我准备已有商品上架。", "plainReply": aiworkbench.PlainReplyVersion}, 200)
					var next struct{ State, AssistantMessageID, UserMessageID string }
					require.NoError(t, json.Unmarshal(ordinary, &next))
					require.Equal(t, "COMPLETE", next.State, string(ordinary))
					require.JSONEq(t, string(ordinary), string(titleListingHTTP(t, s, "GET", base+"/plain-replies/"+otherKey, "", nil, 200)))
					var page struct{ Messages []projectedWorkbenchMessage }
					require.NoError(t, json.Unmarshal(read(), &page))
					var plainFound, hintFound bool
					for _, m := range page.Messages {
						if m.ID == next.AssistantMessageID {
							require.Nil(t, m.CommerceGoal)
							require.True(t, m.OrdinaryReply)
							require.Equal(t, "请选择已有商品和 Shopify 店铺。", m.Content)
							plainFound = true
						}
						if m.ID == next.UserMessageID {
							hintFound = m.ListingSuggested
							require.False(t, m.ListingBound)
						}
					}
					require.True(t, plainFound)
					require.True(t, hintFound)
					require.EqualValues(t, len(seq)+2, model.decisions.Load())
					require.NoError(t, f.owner.Table("product_agent_tool_calls").Count(&audit).Error)
					require.EqualValues(t, len(seq), audit)
					require.Zero(t, legacy.Load())
					require.Zero(t, plans.Load())
					app.messageListings = nil
				}
				if name == "conflicting dates" {
					owner.access.denied = true
					require.NotContains(t, string(read()), strings.Split(answer, "\n")[0])
					owner.access.denied = false
					require.Contains(t, string(read()), "不按差价排名")
					batch, err := owner.products.Mutate(owner.actor, uuid.NewString(), collection.Mutation{Action: "create_batch", Name: "New evidence revision"})
					require.NoError(t, err)
					_, err = owner.products.Mutate(owner.actor, uuid.NewString(), collection.Mutation{Action: "move_item", ItemID: savedCollectionItem, TargetBatchID: batch.BatchID, ExpectedRevision: savedCollectionRevision})
					require.NoError(t, err)
					require.NotContains(t, string(read()), "不按差价排名")
					require.EqualValues(t, len(seq)+1, model.decisions.Load())
				}
				if name == "comparable" {
					previousResolver, previousPolicy := app.agent.resolver, app.agent.authorizer
					agentPolicy, err := authz.NewListingKitAuthorizer(nil, nil)
					require.NoError(t, err)
					agentPolicy.SetRolePolicyReader(goalAgentCustomModule{})
					app.agent.authorizer = agentPolicy
					for _, test := range []struct {
						role       string
						write, use bool
					}{{"admin", true, false}, {authz.EnterpriseRoleKey("B", 3), false, true}} {
						require.Equal(t, test.write, authz.AllowedOrganization(ctx, agentPolicy, "", "B", []string{test.role}, authz.PermissionLocalAgentWrite))
						require.Equal(t, test.use, authz.AllowedOrganization(ctx, agentPolicy, "admin", "B", []string{test.role}, authz.PermissionWorkbenchAgentUse))
						app.agent.resolver = goalExecRoles{previousResolver, test.role}
						// Deep inspection retains its original LocalAgentWrite permission, even on reads.
						reopened := read()
						if test.write {
							require.Contains(t, string(reopened), "成本数据")
						} else {
							require.NotContains(t, string(reopened), "成本数据")
						}
						otherBody, e := json.Marshal(body)
						require.NoError(t, e)
						status, _, e := acquisitionHTTPRequest(s, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(otherBody))
						require.NoError(t, e)
						require.GreaterOrEqual(t, status, 400)
						require.EqualValues(t, len(seq)+1, model.decisions.Load())
						var runs int64
						require.NoError(t, f.owner.Table("product_agent_runs").Count(&runs).Error)
						require.EqualValues(t, 1, runs)
					}
					app.agent.resolver, app.agent.authorizer = previousResolver, previousPolicy
					require.NotEmpty(t, savedAssessmentCandidate)
					owner.makeAssessmentHistorical(t, savedAssessmentCandidate, now)
					historical := read()
					require.Contains(t, string(historical), "历史记录")
					require.NotContains(t, string(historical), "成本数据")
					require.EqualValues(t, len(seq)+1, model.decisions.Load())
					_, err = store.Commit(ctx, pScope, uuid.NewString(), pc.Command{Operation: "archive", ID: project.ID, Expected: project.Revision}, nil)
					require.NoError(t, err)
					blocked := read()
					// The original placeholder remains; quoted evidence does not.
					require.NotContains(t, string(blocked), strings.Split(answer, "\n")[0])
					var hidden struct {
						Messages []struct {
							ID           string
							CommerceGoal json.RawMessage
						}
					}
					require.NoError(t, json.Unmarshal(blocked, &hidden))
					var masked bool
					for _, m := range hidden.Messages {
						if m.ID == ack.AssistantMessageID {
							require.Empty(t, m.CommerceGoal)
							masked = true
						}
					}
					require.True(t, masked)
					require.EqualValues(t, len(seq)+1, model.decisions.Load())
				}
			}})
		})
	}
}
