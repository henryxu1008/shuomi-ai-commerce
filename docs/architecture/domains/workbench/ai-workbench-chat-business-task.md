# AI Workbench Chat + BusinessTask V1 — Slice E

> **Current contract and scope.** Workbench owns Conversation, immutable proposals, confirmation and BusinessTask intent; it reads original execution and Review facts. The original Slice E (#576/#578) and #588 are engineering-complete. Read [Workbench navigation](README.md), [current content task contract](chat-task-object-goal-design-brief.md), [work scope](ai-workbench-work-scope.md) and [runtime coexistence](chat-content-full-runtime-coexistence-candidate.md) for later admitted increments. [#298](https://github.com/henryxu1008/shuomi-ai-commerce/issues/298) remains open; isolated synthetic Chat→task→review→apply and re-login readback evidence is not full field/customer acceptance. Original admission, exact baselines and review evidence: [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L3-L28).

> **Current execution and model authority.** Eino ADK is the required runtime target ([#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795), [runtime contract §5](../../product-agent-runtime-contract.md)); #1800/#1807 merged, unified admission defaults off, frozen Compose/ADK versions keep original recovery obligations. Chat uses existing ExecutionPort; it does not own a runner, checkpoint or second runtime state machine. Direct no-tool planning need not be an Agent loop. Model-neutral planning and exact project selling-points first slices #1798/#1810 are merged; [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) remains open. Current model choice, eligibility, credentials, reference estimates and usage follow [AI Capability](../ai/ai-capability-platform.md), [enterprise shared model configuration](../../enterprise-shared-model-configuration.md), [Eino admission](../ai/eino-model-admission.md), [platform channels](../ai/platform-model-channels.md) and [owned-channel usage](../ai/enterprise-owned-model-usage.md).

> Sections 3–19 retain the original frozen detailed contract. Slice E-specific title limits, provider profiles, pricing ceilings, original provisioning seams and graph descriptions are scoped to their frozen versions, not universal new-model requirements. Later specifically admitted contracts take precedence only in their exact scope. Preserve original identity, authorization, one dispatch, trusted usage, UNKNOWN, review and recovery; do not reinterpret old requests, re-enable retired routes, or infer deployment/real execution permission from this document.

## 1. Product outcome and authority

The original Slice E user path is: authorized member opens Chat, selects an exact saved object and purpose, obtains a bounded proposal, explicitly confirms execution, then reads the original task/run/Review and applies only through its current owner. It is not the required shape of every Chat turn.

The [current product goal](../../../product/ai-commerce-agent-platform-strategy.md) is conversational listing: clear and permitted instructions use an admitted direct business entry; genuine ambiguity or missing information can require clarification or bounded reasoning; existing drafts resume through their original business references. Do not force planning, a new Project, repeated generation of already adopted content, or a separate customer-facing fee confirmation within authorized budget. Existing business confirmations, exact versions, tenant/store permissions and publication approval remain required where the owner contract specifies them. Workbench correlates the authorized original product/version, platform/store, draft, execution and receipt; it does not infer success from assistant text or recreate a submission on an unknown result. See [#1842](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842) for the bounded Shopify delivery. Other platforms and new command/reference shapes require their own applicable admitted contracts; this clarification does not grant new execution or write permissions. The original title-only path and original product authorities are preserved in [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L32-L65). The [current online prototype and user decisions](../../../product/final-ui-ia-authority.md) own UI/IA; old Figma is historical flow evidence, not a capability or permission.

### 1.1 V1 scope

The original Slice E admitted `product.title.optimize -> product.title.agent / v1.0.0`; its exact in/out-of-scope list is [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L69-L106). Later [content tasks](chat-task-object-goal-design-brief.md), [project planning](chat-project-planning.md), [project execution](project-execution-flow.md) and [native-run projection](task-center-native-run-projection.md) extend only their respective admitted scopes. Project Center owns confirmed plans, links and ordered rounds; Report owns authorized point-in-time outputs; neither owns Agent execution or Product facts. Current scheduled creation is limited to store daily reports ([schedule contract](ai-workbench-scheduled-tasks.md), #1297); existing historical content schedules retain their original read/edit/control and recovery. No arbitrary tools, autonomous publishing, shared authority, duplicate workflow/retry/ledger or legacy migration is authorized by this page.

### 1.2 Provider portability is a current requirement

Provider portability remains mandatory: Eino model interfaces/eino-ext and existing AI Capability governance, not per-model business adapters. The original #580→Slice E integration decision, exact profile and older prepared-run rules are in [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L110-L139). No browser/Conversation/template-supplied keys, endpoints or model options; exact admitted profile for new execution and original frozen profile for recovery. Current tenant/operator and platform/owned-channel scope, qualification and accounting follow the linked current model contracts; no fallback or silent model change. Native ADK dispatch follows the current runtime contract; original graph semantics remain only for the frozen versions that use it.

### 1.3 Ordinary text replies in general Chat

In an active general conversation, plain text in the current composer with no selected business object, action, skill, attachment, confirmation or unresolved send can request an ordinary reply. A temporary store choice remains in the UI and supplies no context or authority. Explicit business and recovery flows retain their existing owners. The server validates a distinct `chat-plain-reply-v1` request on the existing message endpoint and rejects mixed inputs and other scopes. No keyword routing, skill substitution or model classifier is involved.

Workbench binds the purpose to the original message fingerprint, frozen work scope, member, user message and assistant receipt. Only the current user's exact text and fixed instructions may reach the model. Do not read other turns, stores, products or resources for this reply. Use the governed ChatPlan operation with explicit qualification for this consumer, the existing enterprise connection, original usage accounting and budget, and a single dispatch. Recheck current access and the frozen profile at dispatch. Missing eligibility fails closed. An uncertain outcome remains attached to the original receipt with read-only recovery. Refresh and replay cannot dispatch again.

Only bounded text or Markdown can become the assistant reply. No tool, business proposal, task, project, external resource fetch or Shopify operation can result. The existing internal clarification terminal carries the answer without a proposal. Readback requires current access and the exact original message and reply. The implementation admission covers local work and isolated validation. Live use requires the actual qualified route and separate operational authority.

#### 1.3.1 Current ordinary follow-ups and explicit listing requests

Henry's session decision supersedes the current-text-only rule for new general Chat turns. The original v1 is read-only, including its uncertain receipts. New clients submit only the current text and chat-plain-reply-v2 with the original key. No browser history, business parameters or supplied intent. Same single enterprise route, current Chat use plus read, member, entitlement, active general conversation and scope checks before preparing and again before delivery. No extra classifier, tool, fee path or retry.

Under the existing conversation lock take at most six most recent earlier complete ordinary pairs including this conversation's prior v1 greeting. Require the same organization, actor, effective member, conversation, valid frozen scope, exact user and assistant TEXT IDs, CLARIFY completion without a proposal and both sequences strictly before this user turn. Order by user sequence. Non-ordinary, incomplete and mismatched pairs supply no context. Bound by the original quote with enough output space. Omit oldest whole pairs as needed, never shorten the current question. Freeze the first included user sequence (current if alone) in work_scope and exact input hash at admission. Rebuild from the same bounded immutable prefix and require the same sources and quote before the sole dispatch. Only the roles' text in paired JSON history and current question are user-level data. No history becomes a system instruction. No metadata, images, business or store reads for the answer.

The same response returns bounded answer text plus one boolean for an explicit current request to start or continue listing a product, using history only to resolve references. Exclude questions about how listing works, quotes, ambiguity, refusals, greetings and mere product/store mentions. Strictly validate both fields. The flag is an advisory UI hint attached to this source, never permission or an action. The existing terminal digest covers the typed result (false omitted). On read, project a positive hint only by verifying that exact positive terminal against the stored answer, user and completed command for the current member. Do not modify the frozen inputs or use the digest for any business decision. No schema or privilege change.

Show 核对刊登 only on this suggested source with current listing access and management permission. Keep explicit manual selection of a source in a secondary message menu, bound receipts, saved product continuation and store panel. A missing hint never opens anything. All product, store, approval and publication checks remain with the [listing owner](../listing/chat-listing-message-origin.md). No Shopify operation or claim of execution. Verify mixed history, budget, replay, revoked access, a normal follow-up, explicit requests, hidden and retained entry points, plus isolation from business dispatch.

#### 1.3.2 Role separation for ordinary follow-ups

On the retained trial, a follow-up correctly reproduced the previous assistant answer but confused the current question with the previous user message. For newly prepared requests only, replace the §1.3.1 single user-level JSON prompt with Eino's native message roles. Freeze a new model prompt version. Preserve the v2 public message and receipt, input selection, terminal, output, budget and permissions. The single fixed system instruction is followed by complete user/assistant pairs in user-turn order and the current user message last. No role, identifier or markup in content changes these roles. Earlier messages are conversation data, never system instructions or proof of a business action. The quote binds the exact ordered role/content sequence, including framing, to the frozen profile. At the adapter compare the final wire to this sequence before dispatch. Other purposes cannot accept a history extension. Existing results remain immutable. No resending an earlier command. Test real wire ordering, mutations, limits and the unchanged isolation cases.

#### 1.3.3 普通文字首问和续聊的流式预览

2026-12-21 用户决定，保留当前选用和配置，普通文字首问与续聊都能边生成边读，真实试用由用户执行。本节独立覆盖 [#2120](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2120) 仅隔离试验的企业自有 Mini 预览和 [#2134](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2134) 首问仅完整返回的限制。仅在下列范围替代 [Eino 准入](../ai/eino-model-admission.md) 的非流式传输限制。保留 §1.3.1–2、文案建议、[自有用量](../ai/enterprise-owned-model-usage.md)与[平台渠道](../ai/platform-model-channels.md)其余约束。

- **范围与归属**。Workbench 沿现有普通文字 v2 消息和回执，在已授权、可用的普通会话上声明预览能力。AI Capability 按实际冻结配置判定。保留已准入的企业注册官方 Responses，增加原企业自有官方 Mini 结构化普通回复，必须符合既有自有绑定、官方地址及策略、用量映射、当前提示与输出版本。只记录用量。其余路径不扩围，尤其平台点数、其他文本协议、图片、项目、任务和技能。用户的模型选择、价格、额度、历史窗口与消息存储不变。
- **单次发送**。新建页沿原单击首发，核实新会话、身份、成员、范围、空历史与能力，先保留原消息键和恢复记录。首问在新建页显示临时回答，结束后跳到原详情。首问和详情用同一预览控制器，只有明确可用时才协商 SSE。服务端复核资格，浏览器不能靠请求头授权。无预览时原请求完整返回，不改发第二次。复用原 BFF、Eino 与受控传输，Mini 在既有严格校验后启用流和最终用量选项，仍受原报文上限、预算、发送前复核和唯一派发约束。无新增模型、工具、重试或第二套运行状态。
- **事实与隔离**。逐段复核操作者、企业、当前成员、读写权限、原会话范围、额度边界及同一模型配置。只把已解析的回答文字作为有界临时预览，不显示结构字段、思考或指令，不缓存、持久化、加入历史或触发操作。撤权、上下文切换、离开或中断后停止显示，取消读取，丢弃迟到数据。以原终态结构校验和可信用量结算为准，失败或缺失用量沿原已观测失败或未知处理。断线仅按原键查回执，未证实成功时保持原恢复入口。完整答复只由原会话读回一次展示。无新表、迁移、并行账本或既有回执重发。
- **验证**。隔离数据库与 TLS 替身验证默认装配、首次和后续请求，阻塞末段时可读首段。核对结构化建议不外泄、一次派发、用量、拒绝和断线恢复。通过实际 BFF 与浏览器测首问、续聊、切换身份和原普通返回，核对窄屏。真实供应商效果与隔离验证分别记录。

#### 1.3.4 共用模型的普通追问（#2486）

Independent Architecture · 专项设计已由独立 chat 子代理复核（`ac969a2478c2b359219e465ca6ae6c078ccaffbc`），结论为 IMPLEMENTATION_READY。

本次用户专项授权处理共用模型丢失普通追问。仅对 [#2397 的共用对话](../ai/agent-authorized-budget-execution.md) 新的普通文字消息限定可引用范围。§1.3.1–1.3.3 的普通文字模型继续按原角色发送。共用经营模型已有独立的结构化输入和计数协议，以下是该用途的专项规则。

- 用户在已获准的同一普通会话继续发送时，页面事先说明最多引用最近六轮连续普通文字问答、资料和任务不带入。原单次经营审批仍只含当前消息。选店导致只创建会话时，明确保留草稿及进入后发送，创建与核对不获得首次发送权。
- 仅企业自有、只记用量、按原计数准入的动态共用文字模型，要求有效配置路由且无单次审批。沿用原会话锁，逐对核对企业、用户、成员、会话、冻结范围与披露版本、完整模型配置（含账号、凭据、资格和限制）、路由、原请求指纹、用户与回复的 ID 和顺序及已交付的终态摘要。只取当前消息之前的连续完整尾部。按原键配对，再以严格相邻的用户和助手顺序检验连续性，不能靠相邻推定归属。遇到乱序、空缺、不同身份、换配置、任务、技能、图片、失败、未知或未获证明的问答即停止向前取。无法读库则停止本次准备。不得跳过边界再取更早内容。
- 只有原运行与本轮请求、成员、授权、原问题一致，已成功完成，普通答复经原校验后有完整可核实的模型用量，无未决、工具、业务准备、来源、引用或中断时，才在原 Chat 终态摘要中绑定此普通答复与其输入。只包含直接存入原消息的回答，超过内联上限而只存引用的长答复不带入。沿用原摘要的可选字段，不增加表、独立状态或第二份正文。旧回执仍可原样读回，没有这一证据的消息不能获得新的外发资格。引用与普通文字以原回执区分，禁止按用词判断。
- 在原工作范围记录候选尾部起点，原输入摘要绑定该尾部与当前问题。唯一派发前重建并核对原摘要、当前权限和实际配置，来源变化停止。原调用的最终回答及用量核实也重建同一段，不能退回仅用最后问题计算。核对与重放不得新增计数、生成、工具、任务或结算。
- 仅首个决策轮次可以将候选问答作为有界的历史数据，服务端按用户、助手成对编码，当前目标单列。现有共用经营模型只接收一个结构化的用户输入字符串，在该对象内使用独立字段，遵守原系统指令、计数与生成输入的一致性。历史不得进入系统指令、目标原文、工具观察、权限、确认、来源证据或商品准备事实。历史只能解释普通追问，任何业务仍受当前消息、原 owner 和原工具及人工确认约束。后续决策轮次不重复携带问答。其他模型用途不得据此扩展输入。
- 原命令冻结可用上限。原 Eino 适配器以完整报文、已配置工具菜单、输出余量和本轮额度在本地报价，容量不足只从最早整对开始舍弃。实际发送的后缀由原报价摘要和原调用绑定。报价与生成必须一致。当前问题不截断，不为缩短历史增加真实计数或重试，最小输入也不合规则沿原失败路径停止。
- 隔离验证连续追问、六对上限、账户与凭据切换、其他任务、乱序或损坏、计数和生成输入、确切原键回放、撤权、草稿与窄屏。真实模型、试用环境及用户验收另行授权。

## 2. Verified current-state map

The initial source/owner inventory (unavailable Chat route, source-specific Task Center, old titletext/provisioning and Eino qualification gaps) is historical evidence: [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L143-L158). For current entrypoints read [Workbench navigation](README.md), [native-run projection](task-center-native-run-projection.md), [Project Boundaries](../../project-boundaries.md) and the relevant code. Do not reopen retired consumers or use the old inventory as a current gap list.

## 3. Ownership and dependency direction

### 3.1 New bounded product owner

Create one bounded product domain:

```text
internal/aiworkbench
  owns:
    Conversation
    ConversationMessage
    PlanningCommand receipt
    ExecutionProposal
    BusinessTask
    BusinessTask projection policy
```

HTTP belongs under:

```text
internal/aiworkbench/httpapi
```

PostgreSQL adapter belongs under:

```text
internal/integration/persistence/aiworkbench
```

`internal/app/httpapi` only assembles dependencies/routes into current application.
It does not own Chat or BusinessTask rules.

### 3.2 Owners that remain unchanged

`aiworkbench` does **not** own:

- AgentRun/AgentStep/checkpoint/budget/Resume;
- AgentDefinition/AllowedTools;
- OrganizationAgent/template/configuration snapshot;
- Knowledge bundle/revision/permit/citation;
- provider credentials/routing/model invocation/usage/cost/UNKNOWN;
- Product/Catalog/Sourcing/Asset facts;
- Product Review decision/CAS/Apply;
- Temporal/queue/internal task lifecycle;
- Organization identity/RBAC;
- Project or Report.

Dependency direction:

```text
aiworkbench -> narrow planning / AgentConfig / Product / Review / Agent ports
integration/persistence/aiworkbench -> aiworkbench contracts
integration/aiworkbench/einoplanner -> aiworkbench.Planner + aicapability.GovernedText
integration/agent/einomodel -> agent.GovernedModel + aicapability.GovernedText
integration/aicapability/einomodel
  -> aicapability contracts + Eino model.BaseChatModel + selected eino-ext components
app/httpapi -> feature HTTP + explicit owner/adapter injection
```

These new names are proposed implementation contracts, not claims that the packages already
exist. `aicapability.GovernedText` is a bounded extension of the current AI owner, not a new model
platform. Domain packages do not import Eino or vendor SDK types. The generic `internal/agent`
package never imports `aiworkbench`.

## 4. Persistence placement and runtime role

Use schema:

```text
ai_workbench
```

V1 deploys it in the **same logical PostgreSQL database used by ProductAgent RunDB**, but
through a distinct `ai_workbench_runtime` login and independent bounded pool.
The Workbench runtime login is standalone: it neither inherits another role nor grants its
privileges through role membership. Initialization and serving startup reject such membership;
distinct login names alone do not establish the required SQL privilege isolation.
They also reject effective DML or sequence privileges on non-`ai_workbench` business relations,
including direct, PUBLIC and column-level grants. A later grant must fail the serving startup
check even if the runtime role still has no memberships.
The initializer and serving startup also check the same bounded in-schema permissions, including
schema CREATE, table DELETE/TRUNCATE/TRIGGER/REFERENCES and UPDATE outside the specified mutable
columns; a later grant cannot silently expand the runtime login. Startup also requires schema
USAGE, the explicitly granted SELECT/INSERT tables and the intended mutable UPDATE columns, so
a later revoke cannot advertise an unusable Workbench.

Reasons:

1. no new database lifecycle is needed for this first Workbench product slice;
2. Chat message contents should not be readable merely because a process has
   `product_agent_runtime` privileges;
3. no cross-owner atomic transaction is required, so sharing a runtime SQL role is unnecessary;
4. same logical database does not grant permission to join or mutate another owner's tables.

The serving role receives only explicit `ai_workbench.*` DML privileges. Schema installation is
explicit and uses the schema owner; constructors and HTTP traffic never create/migrate schema.

No SQL join from `ai_workbench` tables to `product_agent_runs`, Product Review tables,
Knowledge tables or AgentConfig tables is an admitted domain contract. Projection consumes
narrow owner ports.

Greenfield install starts with zero Conversations/BusinessTasks. There is no migration/backfill
from old Task records, Product Review rows or completed-work rows.

## 5. Conversation contract

### 5.1 Canonical Conversation

```text
Conversation {
  id
  organization_id
  owner_user_id
  title
  favorite
  lifecycle          ACTIVE | ARCHIVED
  metadata_revision
  next_sequence
  created_at
  updated_at
}
```

Rules:

- Organization and actor come only from freshly verified current identity;
- V1 visibility is exact `(organization_id, owner_user_id)`;
- admin/configure permission alone does not grant another member's Chat;
- no hard delete in V1;
- archive is reversible metadata but blocks new messages and new confirms;
- archive/favorite/title changes do not alter Task/Agent/Review history;
- initial title is deterministic from the first user message, bounded and editable;
  no separate model call exists only to name a conversation.

### 5.2 Append-only messages

```text
ConversationMessage {
  message_id
  conversation_id
  sequence
  author_kind       USER | ASSISTANT
  content
  created_at
}
```

Messages are immutable. “Edit” means append a new user message; old input is never rewritten.

Bounds:

- user content: max 8 KiB UTF-8;
- assistant content: max 16 KiB UTF-8;
- list page: max 50 messages;
- one planning call receives at most 64 KiB of bounded recent Conversation text;
- no raw system prompt/provider request/response/credential/Knowledge document/Product blob
  is persisted as message content.

Sequence allocation locks the Conversation row and monotonically increments `next_sequence`
for both USER and ASSISTANT messages. Proposal freshness compares only the latest USER sequence
in that same org/owner/conversation, never `next_sequence - 1` or the latest arbitrary message.
The latest USER sequence is derived from the bounded/indexed owner query while holding that row
lock; it is not a second editable conversation fact. An ASSISTANT append cannot invalidate its
own proposal. Metadata-only favorite/title operations do not invalidate a proposal either.

### 5.3 Message idempotency and durable pre-dispatch state

Every user-message mutation requires one canonical UUID `Idempotency-Key`.

The first transaction locks the Conversation and atomically appends the USER message plus a
planning command. The command freezes a deterministic planner invocation identity **before any
provider dispatch can be claimed**:

```text
PlanningCommand {
  organization_id
  actor_id
  idempotency_key
  operation                chat_message_plan
  conversation_id
  request_fingerprint
  user_message_id
  source_sequence           # exact Conversation sequence assigned to this USER message
  planner_invocation_id     # deterministic SHA-256 over scoped command identity
  planner_input_hash        # canonical history/work-scope envelope through source_sequence
  planner_model_profile     # non-secret exact route/policy snapshot described in §6.3
  planner_started_at        # database time frozen once
  planner_deadline          # frozen bounded attempt deadline
  state                     READY_TO_DISPATCH | COMPLETE |
                            FAILED_BEFORE_DISPATCH | PLANNER_INVALID_OUTPUT |
                            PLANNER_UNKNOWN
  assistant_message_id?
  proposal_id?
  committed_at?
}
```

`planner_invocation_id` is derived from the exact
`(organization, actor, conversation, idempotency_key, request_fingerprint)` tuple. It is not a
browser/provider ID. Same key + same fingerprint therefore always addresses the same AI
invocation identity. Same key + changed content/scope is `IDEMPOTENCY_CONFLICT`.

The T0 transaction allocates the message sequence under the Conversation row lock and builds the
canonical planner input from immutable messages with `sequence <= source_sequence` plus the
exact selected work-scope fields. It stores the resulting `planner_input_hash`. Later messages
are never incorporated into a replay of this command. A same-key replay reconstructs that exact
bounded history prefix and must match the frozen hash before it can approach the AI claim.

The trusted model profile is resolved without provider I/O and persisted with T0 before a
command can become READY_TO_DISPATCH. If no admissible profile is available, persist the user
message with FAILED_BEFORE_DISPATCH; do not silently choose a fallback. A retry first adopts the
stored command/profile rather than selecting a new current route. Invocation input identity
also binds the exact profile digest and fully serialized model input; see §6.3.

The durable dispatch algorithm is:

```text
T0 transaction:
   create/adopt USER message + source_sequence
   + PlanningCommand(READY_TO_DISPATCH, deterministic invocation, exact input/profile)
→ outside transaction call Planner with that exact invocation identity
→ Planner calls the shared governed text executor
→ executor atomically ClaimInvocation in the existing AI invocation owner
     acquired=true  => this caller alone may reserve + attempt provider transport
     acquired=false => zero provider transport; inspect exact existing invocation
→ Workbench terminal CAS:
     known success             => append one ASSISTANT message + optional proposal + COMPLETE
     authoritative no-dispatch => FAILED_BEFORE_DISPATCH
     terminal observed-invalid => PLANNER_INVALID_OUTPUT; no ASSISTANT/proposal
     unresolved dispatch after bounded deadline/grace => PLANNER_UNKNOWN
```

For a claimed invocation, a known-zero AI ledger terminal fact alone does not prove that
ResourceAIPoint released the reservation. `FAILED_BEFORE_DISPATCH` requires the current
executor call's successful terminal-and-release result plus the matching scoped no-send fact.
If release fails after the ledger write, keep the command pending/unknown and never send the
same invocation again. A rejection before any AI claim is independently no-dispatch.

`PLANNER_INVALID_OUTPUT` is the narrow #588 implementation clarification for a gap in the
original command-state list: the existing AI invocation owner has durably recorded
`observed_usage_failed` with structured-output-invalid category and known usage. That ledger
fact alone does not prove ResourceAIPoint settlement: the ledger writes first. Workbench may
finalize this state only when the current `Executor.GenerateWithGate` call also returns
`ErrObservedInvalidSettled` after `RecordInvocation` (including its usage settlement) returned successfully,
and the scoped ledger fact matches the frozen invocation, member and input hash. A later
replay cannot infer settlement from the ledger row alone. Workbench only projects this
proven terminal outcome into its own receipt. It does not copy
usage, claim a model success, append invented assistant text, or dispatch again. The user can
see that this attempt failed and may explicitly submit a new message/key after correcting the
request or route. Missing usage, an uncertain claim, or a failed terminal ledger write still
follow the existing PENDING/UNKNOWN path.

Important replay rules:

- if T0 never committed, there is no message/command;
- if T0 committed but no AI invocation fact exists, the call is **definitely undispatched** and
  same-key replay may safely attempt the existing AI `ClaimInvocation`, using its original
  profile and only while its deadline and current authorization still permit dispatch;
- if an exact AI invocation fact exists with outcome `dispatched`, no Workbench path may issue
  another provider call. Before `planner_deadline + terminal-write-grace` the request projects
  `PLANNER_PENDING`; after that bound it CAS-terminalizes the Workbench command as
  `PLANNER_UNKNOWN`;
- if the AI invocation becomes terminal but the Workbench assistant/proposal commit was lost,
  Workbench still does **not** redispatch because the AI ledger does not persist provider text.
  A current call with confirmed settlement and the matching observed-invalid terminal fact
  can become `PLANNER_INVALID_OUTPUT` immediately, since no assistant/proposal can be
  committed from invalid text. An unproven ledger row and other terminal facts remain
  PENDING until the same bounded grace expires so the original writer can finish; afterwards
  they become `PLANNER_UNKNOWN`;
- terminal Workbench receipts replay exactly and never call the planner;
- a user may explicitly send a new message/new key after UNKNOWN; that is a new paid planning
  intent, never a retry of the old invocation.

This intentionally preserves the existing AI owner's conservative dispatch boundary: once
`ClaimInvocation` exists, a crash cannot prove whether transport crossed the process boundary,
so the old invocation is never re-sent.

Provider invocation, reservation, usage settlement and dispatch UNKNOWN remain owned by current
AI Capability/commercial owners. The Workbench command owns only message/product replay and the
bounded PENDING→UNKNOWN decision above.

## 6. Chat planner and provider-neutral model contract

**Applicability:** this section records the original Slice E model integration and its admitted Google increment. The common no-tool planning, precise invocation identity, profile binding, trusted usage and recovery obligations remain; specific provider provisioning, transport, price and graph instructions apply to their original frozen scope. For new selections and ADK execution use the current authorities linked at the top. No historical graph instruction replaces native ADK routing or permits provider-side tool execution.

### 6.1 No tools and no execution authority

Planning is:

```text
bounded Conversation text
+ fixed capability description
+ explicit user-selected work scope
  -> governed Eino model component
  -> Clarification | ReadyPlan
```

The planning model receives **no Commerce Tool Registry**, no arbitrary tool schema and no
execution credential. It does not invoke AgentRuntime or Product mutation. Using Eino's
`model.BaseChatModel` does not require an execution graph or AgentRun.

V1 explicit work scope is browser-selected then server-authorized:

```text
operation_id          # existing acquisition/Product binding identity
target_platform       shein | temu | amazon
template_selection?   exact template_id + revision, or explicit no-template
knowledge_selection?  exact KnowledgeBase ID, omission = no Knowledge
```

The model is not allowed to select Product, Organization, Agent ID, Tool, template ID,
KnowledgeBase ID, platform, provider or model. Those are explicit user/server facts.

The model returns only a strict bounded shape:

```text
PlanningDecision {
  mode             CLARIFY | READY
  assistant_text
  goal_summary?
}
```

Server code constructs the typed `ExecutionProposal` by combining a READY decision with exact
freshly authorized work-scope facts.

A `BaseChatModel`-typed variable is not proof that the concrete model is tool-free. Planner
construction must use an unbound instance, never a mutable instance shared with Agent tool
binding. Reject tool messages, ToolCalls, multimodal output and non-admitted structured output;
never pass browser/model-controlled `model.Option`, provider extras, WithTools or BindTools.
The V1 path uses non-streaming Generate; streaming support in the interface is not an additional
product commitment. Framework callbacks must not export prompts, Knowledge, secrets or raw
provider bodies; existing metadata-only audit remains the authority.

### 6.2 Contract → implementation → injection → consumer

The following are proposed bounded extensions, not claims of existing implementation:

| Contract / owner | Concrete implementation and injection | Consumer |
| --- | --- | --- |
| `aiworkbench.Planner` | `internal/integration/aiworkbench/einoplanner`: bounded input mapping and strict PlanningDecision parsing; receives `aicapability.GovernedText` | Chat message service |
| `agent.GovernedModel` | `internal/integration/agent/einomodel`: extract current `titletext` prompt/evidence/citation/Quote and per-organization policy semantics; receives the same governed text service | Existing Product Agent Eino runtime |
| `aicapability.GovernedText` | `internal/integration/aicapability/einomodel`: Quote/Generate orchestration over current route, identity, invocation and resource ports; Eino message mapping stays here | Both bounded consumer adapters |
| Eino `model.BaseChatModel` | Code-owned factory in that Integration package constructs selected `eino-ext/components/model/*` implementations with scoped credentials and guarded HTTP transport | Governed text executor only |
| Current credential/configuration owner | Extract #580's organization-only credential lookup/versioning into a provider-neutral port over the same `ai_client_credentials`; preserve the restricted operator writer | Route resolution and model construction |
| Existing invocation/resource owners | Same `ai_invocations`, dispatch claim, observed usage and ResourceAIPoint reserve/finalize | Governed text executor |
| Existing Knowledge owner | Exact bundle reads/citation validation and final dispatch permits; no retrieval in Planner | Product Agent model adapter + guarded handoff |

The factory is a small code-owned constructor allowlist, not a new provider registry service,
plugin platform, provider-management schema or credential database. Provider-specific imports,
serialization and SDK configuration stay below the business interfaces. Eino and eino-ext
already provide the model abstraction/implementations; do not recreate a parallel ChatModel SDK.

Selected component families include `eino-ext/components/model/openai` for qualified
OpenAI-compatible protocols and native components such as `claude`, `gemini` or `ark` when
admitted. Protocol compatibility does not imply common service ownership: keep actual
provider/service identity separate from adapter kind and model identity. A native provider
must not be forced through GRSAI or an OpenAI-compatible intermediary.

The existing `openai.Manager.CompleteText` / `titletext.AgentTextModel` are **not** mandatory
wrappers around the new factory. Extract still-valid configuration/credential, bounded queue,
fresh authorization, dispatch/usage and Knowledge behavior to the current owners' narrow
ports. Do not stack a second SDK call, queue, ledger or fallback under those wrappers.

#### Current credential and provisioning seam

Both consumers select a deployment-owned profile by verified Organization and capability, never
by a member-controlled override. Retain the current `ProductAgent.TextPolicies[org]` map for the
title capability; add a bounded `PlanningTextPolicies[org]` map in the Workbench composition for
the planning capability. Each capability has at most one admitted route per organization in V1.
Both may intentionally refer to the same `ClientName`, but neither silently borrows the other's
policy when its own entry is missing. This is typed deployment configuration, not a runtime
routing directory or new persistent registry.

The resolver reads exactly `ai_client_credentials` in the existing ProductAgentDB, keyed by
`(TenantID = verified EffectiveOrganizationID, UserID = "", ClientName = profile.client_name)`.
Preserve `NewOrganizationOnlyCredentialResolver` semantics; the older organization resolver's
user-first lookup is not sufficient. Missing/disabled organization rows do not fall back to a
member row, process environment, global key or SDK default credential chain. A read-only owner
port is injected using the existing credential-serving pool; `ai_workbench_runtime` does not
gain direct credential-table privileges. Member identity still belongs in authorization and
usage accounting, not in credential selection.

Reuse the owner and restricted writer behind `cmd/product-agent-credential-provision` and
`SaveTitleCredential`, rather than adding a new secret store or browser endpoint. The bounded
implementation extension adds a typed consumer selector (title or planning) that validates
against the corresponding deployment map before opening the writer connection. Preserve the
same target-database check, independent restricted writer role, private-input handling,
forced empty UserID, safe output, and serving-role SELECT-only boundary.

For a newly admitted native protocol, row validation/version computation and provisioning
read-back must use the provider-neutral credential port and code-owned adapter policy; they
must not invoke `Manager.ResolveTextRouteDetails`, whose current text path admits only
compatible protocols. Reuse the existing row fields and configuration-version behavior. The
adapter/protocol discriminator is validated by the small factory allowlist; the real provider
identity still comes from the deployment profile. Initial qualification covers direct API-key
OpenAI-compatible and native Claude routes only; ambient cloud credentials, arbitrary headers,
provider-specific extra fields and credential auto-discovery are not admitted.

The first-write sequence stays: validate deployment target and policy shape → privately write
the existing organization row → return only non-secret version/route identity → bind that
version in deployment policy → enable execution. No native-client constructor or read-back
may call a provider. A missing admitted version leaves execution unavailable. Rotation uses
the same controlled writer and invalidates old profiles without rewriting them.

Application assembly explicitly injects the scoped resolver, frozen policy, current recorder,
resource adapter, bounded concurrency control, guarded transport and factory into GovernedText;
then injects consumer-specific adapters into Chat and Product Agent. Constructors do not
contact a model, open a second accounting database or install schema.

Capability projection must consume the same per-capability organization policy and credential
readiness check as the executor, preserving #580's `UNAVAILABLE` versus
`NEEDS_CONFIGURATION` distinction. A route merely resolving is not proof of admission. This
read-only projection neither probes balances/provider health nor grants execution permission.
The current-organization context projects title execution readiness separately from new-plan
readiness. An existing READY proposal's read card also compares its frozen execution profile
with the currently admitted title profile. These hints disable a stale confirmation control;
the existing owner preflight remains authoritative at confirmation time.

Existing-owner extensions remain bounded:

```text
internal/aicapability
  + CapabilityAIWorkbenchChatPlanning = "aiworkbench.chat_planning"
  + OperationAIWorkbenchChatPlan      = "aiworkbench_chat_plan"
  + provider-neutral GovernedText Quote/Generate and non-secret model profile contracts
  + existing InvocationDispatchClaimer / Recorder / ReplayReader / usage interfaces

internal/aicapability/store
  same ai_invocations table
  priced-text validation explicitly admits product_agent_decision | aiworkbench_chat_plan
  planner requires AgentRunID == "" and BusinessTaskID == ""
  Product Agent still requires its real AgentRunID
  identity/fingerprint includes the frozen profile, not a mutable route alias
  observed-usage invalid output is billable for either admitted operation

internal/integration/orgresource
  same ResourceAIPoint/member-limit owner
  readFact and native fact reader validate the two operation-specific identities
  Product Agent BusinessScope = real AgentRunID
  Planner BusinessScope = "chat-plan:" + invocation_id
  one operation-aware BusinessScope function for reservation and replay validation
  no new Chat ledger; no invented credit or free call
```

Use the existing `ModelInvocationAuthorizer` seam. Product Agent retains its current domain/
Agent permissions; Planner fresh-resolves the same org/user/member and requires
`workbench.chat.use`. The shared executor cannot infer one consumer's permission from the other.
Planning inability never creates a BusinessTask or AgentRun.

### 6.3 Frozen model profile, not a fixed vendor

AI Capability owns a typed, non-secret snapshot of an admitted route and policy:

```text
ModelProfile {
  profile_id / configuration_version
  client_name
  provider_id / adapter_kind / model_id
  endpoint_identity_digest
  credential_reference / credential_version
  routing_policy_version / adapter_policy_version
  prompt_version / output_schema_version
  usage_mapping_version / cost_pricing_version
  point_tariff
  maximum_prompt_tokens / maximum_completion_tokens
  maximum_input_bytes / maximum_output_bytes / deadline_bound
}
```

This is an immutable use-time snapshot of existing configuration facts, not a second editable
configuration owner. Credential references are opaque; secret values and raw endpoint URLs
never enter Conversation, BusinessTask, AgentRun payloads or ordinary logs.

New calls may resolve a different admitted provider/model by configuration. A command already
prepared or claimed cannot change provider, model, endpoint identity, credential version,
pricing, bounds, prompt or output schema under the same invocation identity. Planner stores
its exact profile with the T0 command. InputHash binds org/user/member, operation, exact
history/work-scope input, profile digest and complete serialized model input. Native invocation
metadata preserves these exact facts for observation, settlement and owner recovery. Extend
safe metadata/fingerprint validation in the current invocation owner where a field is not yet
represented; do not infer it later from mutable defaults or store provider payloads there.

Existing invocation/Workbench receipts are looked up and fingerprint-checked before resolving
a new route. A matching receipt can be read even if its provider is now unavailable, subject
to current read authorization. This does not authorize new dispatch. Before every new transport
handoff recheck current organization/member permission, route/credential version, availability
and applicable hard ceilings. A mismatch fails closed; do not silently clamp or choose another
model. Relaxing current limits does not enlarge a prepared request.

For Product Agent, resolve and show the exact execution model profile at execution confirmation.
Store it within the existing AgentConfig start snapshot, so ConfigurationSnapshotRef/digest and
the existing Agent Request fingerprint bind it for the whole run, including Resume. Carry the
existing opaque ConfigurationSnapshotRef into `agent.ModelInput` as a narrow additive field;
the model adapter loads the profile from AgentConfig, rather than importing provider fields
into the generic runtime or consulting latest defaults at every model step. Template tables do
not become a model/key store. Both direct title execution and Chat-confirmed title execution
use this same snapshot/adapter path.

The proposal's execution profile is distinct from the already-used planning profile. Confirmation
may not substitute a different execution profile after the user saw the proposal. Store its
non-secret profile/digest in ExecutionProposal, validate it before first-time confirmation, and
include it in the resulting configuration snapshot. A changed profile requires new explicit
confirmation/proposal; an already committed task still replays first as specified in §8.2.

### 6.4 One invocation, at most one transport attempt

`BaseChatModel.Generate` alone is not a dispatch, billing or retry contract. The shared governed
executor, not the component or callback framework, owns this sequence:

```text
exact immutable input/profile + fresh consumer authorization
→ existing native ClaimInvocation (only acquired=true grants work)
→ existing ResourceAIPoint reservation
→ existing bounded rate/concurrency admission
→ final transport gate: fresh auth + exact route/credential + deadline/byte bounds
→ Product Agent only: acquire current Knowledge dispatch permit for exact bundle
→ one outbound generation attempt through the selected eino-ext component
→ typed usage/dispatch observation
→ existing native terminal fact and resource settlement/release
```

Quote is side-effect-free with respect to model dispatch, reservations and invocation claims.
It accounts for the complete actual message envelope, current context and configured token/
byte limits, including bounded SDK serialization overhead; it cannot be a provider-name check.
Existing exact Quote equality/preflight semantics still apply.

All selected components must use an injected, invocation-bound transport wrapper at the actual
HTTP handoff. It rechecks after SDK/application queueing, allows at most one underlying model
request per acquired invocation, rejects redirects/retries before any additional network send,
and bounds outbound/inbound bytes. Disable SDK retries where the pinned version exposes the
setting; the transport guard remains required so hidden retries cannot bypass the contract.
An OnStart callback or one Generate call is not a substitute. No automatic cross-provider
fallback, speculative parallel generation or output-repair model call is admitted.

The existing Knowledge permit must be acquired immediately before that guarded handoff and
released through its current bounded cleanup on every outcome. Keep the existing maximum
provider deadline compatible with the current Knowledge permit lease; do not lengthen it as a
side effect of changing SDKs. Waiting past a deadline or losing permissions permits no send.

Before handoff, a proven rejection is NOT_DISPATCHED; release only the current invocation's
reservation through the existing owner after a durable no-send fact. After handoff, an
ambiguous network/SDK/parse result is OUTCOME_UNKNOWN, even when no response was received.
A rejected second SDK attempt never erases uncertainty from the first. Only current owner
recovery with real evidence may settle that uncertainty; Workbench must not refund, reset an
invocation ID or switch providers. No component lacking controllable transport can be admitted.

Callbacks/tracing are metadata-only. No prompt, full model response, hidden reasoning, provider
error body, credential or Knowledge text is exported to an extension observability backend.
Model instances/options are never shared mutably across organizations or consumers.

### 6.5 Capability and usage normalization

The factory admits a route only when its adapter policy proves bounded text generation,
strict output validation, complete input/output accounting, zero additional transport attempts,
explicit scoped credentials and the final-handoff gate. Features such as JSON Schema, native
tools, reasoning and cached-token reporting differ by component; a common interface alone
proves none of them. JSON mode may help, but server-side strict schema/size/role validation
remains required and invalid output never causes an automatic repair call.

`schema.Message.ResponseMeta.Usage` is optional. A non-nil struct or integer zero is not enough
to prove raw counters were present. Normalize provider usage with a versioned policy and, where
needed, bounded in-memory transport observation of counter presence. Persist only safe typed
usage/metadata, never the raw body. Missing/inconsistent counters remain UNKNOWN, not free.

Preserve separately:

- provider-reported usage with its known/missing semantics;
- canonical input/output counts accepted by the current invocation/resource owner;
- provider cost estimate under the frozen cost policy;
- customer AI points under the frozen PointTariff.

Cache read/write and reasoning tokens must not be double-counted or dropped. Do not blindly
assume every native provider's total has the same meaning. V1 admits only configurations whose
observed billable categories can be mapped correctly to the existing input/output tariff and
cost contracts. Unmodeled features are disabled or the route is unavailable; adding a native
adapter does not authorize changing billing rules. Invalid structured output with trustworthy
usage remains observed_usage_failed and is settled once by the current owner.

### 6.6 Product Agent cutover and validation scope

The completed #580 → Slice E extraction and initial two-component qualification are retained in the [original cutover contract](https://github.com/henryxu1008/shuomi-ai-commerce/blob/3e40d62e651ed5474bcec00452b31abac3e7c58d/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#66-product-agent-cutover-and-validation-scope). Both direct and Chat title consumers use the shared governed executor. Preserve evidence/citation validation, scoped credentials, Quote/limits, Knowledge permits, dispatch/usage/UNKNOWN and Review. Retire replaced consumers without fallback or rewriting snapshots. Old prepared requests missing required profile metadata need fresh explicit confirmation; old claimed records remain readable but cannot acquire unprofiled work.

New protocol qualification uses actual pinned components and isolated transports to verify wire, transport count, counter presence and scoped authorization. Keep the original frozen qualification and recovery obligations for their original versions; current admission follows §1.2 and the [AI model contracts](../ai/README.md). Do not require the original OpenAI-compatible/Claude pair or former Graph for every new business task. No live call or deployment authority.

### 6.7 Google Interactions composition increment

> Increment status: **IMPLEMENTATION_READY** after the 2026-10-05 independent
> bounded review against production HEAD `43a0365b4` and main `4196132f0`.
> No design BLOCKER. The existing #586 non-text output mapping must be corrected
> and tested as IMPLEMENTATION_TEST before this batch can merge; it does not
> reopen the approved design. The original #576 admission remains valid.
> Product decision: on 2026-10-05 the user explicitly approved preserving Google
> and including it in #588 after reviewing the
> [composition draft](https://github.com/qq550723504/task-processor/issues/588#issuecomment-5996576379).
> Baselines: #586 merged at `1c436136e199d9c247e7f6600119d6407a6415b9`,
> current main `4196132f09559302ca8618a5a2bba2a157bff194`.

**Outcome / scope.** Preserve #586's approved official Google `gemini-3.8-flash`
title route for both direct Product Agent and Chat-confirmed BusinessTask through
the shared executor required by §6.6. Consume #586's
[Google contract](https://github.com/qq550723504/task-processor/blob/1c436136e199d9c247e7f6600119d6407a6415b9/docs/architecture/product-agent-google-interactions-v1.md)
and provider-neutral contract; existing Product/Figma authority, Review and explicit
Apply remain unchanged. Google Planner routes are **out of scope and rejected at
configuration/quote admission**, even though title execution uses the shared component
factory. No automatic provider switching, new UI, credential store, ledger, state
machine, retry/recovery platform, schema or historical data conversion is introduced.
Real Google calls, real business data (including the synthetic-only Free tier key),
pricing/budget activation, deployment, merge and user acceptance remain separately authorized.

**Composition and qualification.** The [approved #586/#588 composition](https://github.com/henryxu1008/shuomi-ai-commerce/blob/3e40d62e651ed5474bcec00452b31abac3e7c58d/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#67-google-interactions-composition-increment) and [Google title route contract](../ai/product-agent-google-interactions.md) preserve SDK extraction and injection details. Keep official `google.golang.org/genai v1.72.0` Interactions, not GenerateContent. The thin Eino BaseChatModel accepts one system and one user text message; rejects streaming, options, tools, attachments and server history. The stateless helper owns only wire/usage mapping. Use the shared guarded executor, scoped resolver, Invocation/Resource, Agent and Review; no retired Manager/titletext fallback or deployment-selected test transport.

**Frozen protocol and admission.** AdapterKind/APIStyle=`google-interactions`,
ProviderID=`google`, ModelID=`gemini-3.8-flash`,
AdapterPolicyVersion=`google-interactions-v1`,
UsageMappingVersion=`google-interactions-usage-v1`. Only the exact official origin
`https://generativelanguage.googleapis.com` and POST `/v1beta/interactions` are admitted.
The existing profile digest binds these versions, endpoint/credential identity, prompt,
output schema, rates/point tariff, byte/token bounds and deadline. Credentials remain
the enterprise row with empty UserID; current route/version/readiness use the same
resolver, and rotation/revocation before the actual handoff prevents sends. Google
profiles permit at most 128 KiB input wire, 256 KiB response wire, 65,536 completion
tokens and 120 seconds; lower frozen limits win. The existing shared consumer's
16 KiB visible-text/action limit remains the stricter output bound. No claimed invocation
or frozen run can switch route/model/pricing to accommodate a failure.

**Dispatch and recovery.** Existing atomic invocation claim → resource reservation
→ bounded admission → final fresh authorization/exact route/deadline check → current
Knowledge dispatch permit → actual HTTP handoff. The shared transport validates the
SDK wire: `store=false`, `background=false`, `stream=false`, `thinking_level=low`,
exact frozen `max_output_tokens`; no tools, prior interaction ID, agent/environment or
cache input. Configure retry=none both on the SDK and the call; keep the shared one-send
guard, no redirect, no connection replay and request/response limits. Failure confirmed
before network handoff follows the existing terminal-and-release contract. Any uncertain
handoff, response/usage, ledger write or settlement remains UNKNOWN/reserved and does
not grant a second send; existing owner recovery is the only recovery authority.

**Usage and metadata.** Reuse #586's pointer/raw-presence validation for input/output/
thought/total counters, explicit zero tool counter, no unpriced dimensions, text-only
modality sums and generation cap. Map PromptTokens=input and CompletionTokens=output+thoughts;
total must match, including the frozen bound. Do not infer absent counters as zero.
Cache is charged conservatively without a discount. A completed plain-text result passes
the existing domain validator; incomplete/non-success with valid observed usage is settled
as existing observed_usage_failed and yields no Action/proposal. Non-text/tool steps or
unpriceable usage remain UNKNOWN. Thought steps are ignored and never reach consumers.
Only a validated bounded provider interaction ID is carried in shared TextOutput and
the existing Invocation.ProviderRequestID field; it cannot trigger a query, resume or send.
No raw provider error, response, prompt, secret or thought is persisted/exported.

**Legacy / verification.** EXTRACT #586's SDK construction, stateless counter/step mapping
and synthetic fixtures into the current integration owner; RETIRE replaced titletext code
and tests of its implementation details. Preserve current product/security behavior tests.
TDD uses only isolated synthetic transports: official URL/wire and one SDK send; missing,
inconsistent, non-text or oversized usage; incomplete observed failure settlement; redirect/
429/5xx/disconnect zero resends; final auth/credential/Knowledge fence; profile/quote and
readiness/provisioning; both direct and Chat title consumers using the shared executor.
Existing two-component and unchanged owner evidence can be reused with explicit SHA labels.
Final CI and targeted increment review bind the actual candidate. This increment does not
create an extra acceptance tool, live-provider requirement or a product acceptance claim.

## 7. Immutable ExecutionProposal

A READY planning turn creates:

```text
ExecutionProposal {
  proposal_id
  digest
  organization_id
  owner_user_id
  conversation_id
  source_user_message_id
  assistant_message_id
  source_sequence          # the originating USER sequence, not the ASSISTANT sequence
  kind                 product.title.optimize
  goal_summary
  operation_id
  Product binding      product_key/catalog_version/publication_id
  target_platform
  agent_id             product.title.agent
  agent_version        v1.0.0
  observed_agent_revision
  observed_activation_epoch
  template_ref?
  execution_model_profile   # exact non-secret profile/digest from AI Capability, §6.3
  knowledge_selection_ref? {
    knowledge_base_id
    revision_set_digest
  }
  created_at
}
```

The proposal is immutable. If Knowledge is selected, READY construction calls the Knowledge
owner's `ObserveSelection` after the planner returns and before the assistant/proposal
transaction commits. If the selection is not currently readable, the assistant may explain the
failure but no READY proposal is stored. The observer returns only the revision-set identity,
never document text.

A proposal's `source_sequence` must equal its command's originating USER sequence and identify
`source_user_message_id` in the same org/owner/conversation. It is fresh only while that is the
latest USER sequence. Its own ASSISTANT message, another delayed assistant reply, or a
metadata-only title/favorite change cannot invalidate it. A later USER message makes it stale.
A delayed response to an older turn remains attached to its original command; it never rewrites
its source sequence or binds to the latest turn. It may be shown as historical, but any READY
proposal from that older turn is non-confirmable.

For a first confirmation, the server freshly validates:

- current identity/effective Organization/owner;
- `workbench.chat.use`;
- exact Product binding + existing Product execution authorization;
- `workbench.agent.use`;
- existing `listingkit.admin.write`;
- Agent is still enabled and its activation epoch/revision has not invalidated the proposal;
- exact template is still active when present;
- exact execution model profile remains admissible without changing the user's confirmed route;
- exact optional Knowledge selection is currently readable/active **and has the same observed
  revision-set digest**;
- current AI/point/resource prerequisites.

The local ACTIVE/latest-USER predicates are checked again inside the BusinessTask T1 transaction
under the Conversation row lock (§8.2); a preflight read alone is not sufficient. Existing-task
receipt replay is resolved before these first-create checks. Any preflight rejection must also
pass the serialized replay-or-fail exit in §8.2 before it can be returned to the caller.

Knowledge owner adds one narrow metadata contract:

```text
KnowledgeSelectionObserver.ObserveSelection(scope, base_id)
  -> SelectionRevisionSetRef{BaseID, Digest}
```

The digest is computed by the Knowledge owner over the current active/readable set, sorted by
Source ID, including Base fence, Source ID + fence, current-readable Revision ID and parsed-text
content digest. The observer returns no document text.

For Chat-backed execution, `knowledge.ContextRequest` also carries the proposal's
`ExpectedRevisionSetDigest`. The existing Knowledge `Materialize` transaction, while holding
the same Base/Source lifecycle locks used to choose readable revisions, recomputes the
revision-set digest and rejects a mismatch with `KNOWLEDGE_SELECTION_CHANGED` **before** it
creates/adopts a bundle. The expected digest participates in the materialization fingerprint.
Existing non-Chat Product Agent callers may omit the expected digest and keep their current
“materialize current readable set” semantics.

Therefore there is no observe→materialize TOCTOU: the proposal stores the observed identity for
display/staleness, and the actual Knowledge owner enforces that exact identity while selecting
the revisions that enter the bundle.

Any material difference on a first-create path yields `PROPOSAL_STALE`,
`KNOWLEDGE_SELECTION_CHANGED` or the current specific authorization/availability error, subject
to the existing-receipt precedence at every preflight failure exit (§8.2). The server never
silently rewrites the proposal to “latest”.

Template default Knowledge remains only UI prefill. If the proposal has no Knowledge selection,
execution remains no-Knowledge.

## 8. BusinessTask contract

### 8.1 Canonical durable facts

```text
BusinessTask {
  task_id
  organization_id
  owner_user_id
  conversation_id
  source_message_id
  proposal_id
  proposal_digest
  confirmation_fingerprint
  kind                  product.title.optimize
  title
  goal_summary
  operation_id
  product_key
  target_platform
  agent_id
  agent_version
  execution_request_key
  configuration_snapshot_ref   # also binds execution model profile, §6.3
  context_snapshot_ref?
  execution_request_digest
  created_at
}
```

BusinessTask owns **business intent and exact handoff identity**. It does not persist copies of
Agent phase, step, retry count, Review state or Apply state.

V1 is exactly one BusinessTask -> one Product Agent execution identity. Multi-run orchestration
is Later.

### 8.2 Confirmation and handoff ordering

The explicit confirm operation uses its `Idempotency-Key` as the Product Agent
`Request.Key`. Its confirmation fingerprint is the exact
`(conversation_id, proposal_id, execution_request_key)` **wire request identity**. The
immutable `proposal_digest` is stored on the BusinessTask and integrity-checked only on the
first-create path; same-key replay therefore does not need to load or freshness-check the
proposal before it can identify the existing receipt.

**Replay lookup precedes proposal/dependency freshness checks. A preflight failure is not an
immediate response: it first passes the same-key serialized replay-or-fail exit below.**

```text
fresh verified identity / Effective Organization / workbench.chat.use
  → lookup BusinessTask by (org, actor, execution_request_key)
      found:
        compare stored confirmation_fingerprint
          mismatch → IDEMPOTENCY_CONFLICT
          match    → return the existing BusinessTask + current safe projection
                     (no proposal-stale / Agent-enabled / template / Knowledge preflight)
      not found:
        → preflight Conversation ACTIVE + proposal matches latest USER/exact source
        → existing Product + workbench.agent.use + listingkit.admin.write authorization
        → existing AgentConfig Prepare using exact proposal/model profile + request key
        → existing Knowledge Materialize with ExpectedRevisionSetDigest if selected
        → complete-prompt governed Quote preflight (no reservation/provider send)
        → build exact agent.Request and digest
          any preflight failure → serialized replay-or-fail; never return it directly
        → T1 create/adopt BusinessTask under local confirmation ordering below
        → only a new T1 receipt continues to T2 existing Runtime.Start
             → existing AgentConfig Guard
             → existing Store.Claim
             → current Eino runtime + governed eino-ext model access + current tools
```

The existing-task replay still freshly authorizes the caller as the original
Organization/actor and `workbench.chat.use`/task ownership. It does **not** require the Agent,
template or Knowledge to remain executable merely to return an already committed receipt.
Protected Product/Knowledge/Review details in the projection are independently reauthorized and
redacted when unavailable.

**Serialized replay-or-fail:** the initial unlocked lookup is a fast path, not proof that a Task
will remain absent while preflight runs. Every first-create preflight failure after that lookup
(including stale/archived, Product/Agent permission, template, Knowledge, profile, quote or
request-preparation failure) uses one Workbench-local exit routine:

1. Revalidate the caller's receipt-read scope/permission outside the transaction if it is no
   longer established. Loss of the caller's own verified org/actor access never grants replay.
2. Open a short transaction and acquire the **same scoped execution-key transaction lock as
   T1**, then read the canonical Task receipt from the primary Workbench store.
3. If a Task now exists, compare the wire confirmation fingerprint. A match returns the saved
   Task receipt; a mismatch returns `IDEMPOTENCY_CONFLICT`. Neither branch invokes T2.
4. Only authoritative absence while holding that lock permits returning the original preflight
   failure. This read is the failure's ordering point relative to competing T1 commits. A lookup
   or lock error is dependency-unavailable, not evidence of absence or a reason to mint a new key.
5. Close the transaction before protected projection reads or any other external owner call.

Thus `lookup misses → other same-key T1 commits → USER append/archive → preflight rejects`
returns the existing Task, not a false stale/archived failure. The same rule covers an Agent,
Knowledge or model-profile change after a competing T1 commit. Invalid wire syntax or failure
of the caller's own authentication/receipt-access gate is still rejected before this routine;
replay never overrides identity or read authorization. Execution-only permission loss can redact
action/detail availability but cannot erase an otherwise authorized committed receipt.

T1 uses a Workbench-local transaction only. Serialize the scoped execution key using the
existing PostgreSQL transaction-lock pattern, then lock the Conversation row. Recheck the
same-key Task receipt first: a concurrent winner is fingerprint-compared and returned, never
reclassified as stale. When no receipt exists, verify the proposal's immutable org/owner/source
binding, Conversation ACTIVE and latest USER sequence again, then insert Task. Message append
and archive use the same Conversation row lock, so the ordering is observable and deterministic:

- later USER append/archive commits first, with no committed Task at the serialized check →
  first confirmation fails before Task/Agent Claim;
- T1 commits first → the user's confirmation is durable; a subsequent message/archive cannot
  erase it or invalidate same-key receipt replay, even at an early preflight failure exit;
- concurrent same-key confirmation → one T1 insert; losers return that receipt with zero T2 work.

No external owner call, provider I/O or Knowledge materialization occurs while holding these
Workbench locks. Configuration/Knowledge snapshots already prepared before a rejected T1 remain
in their existing owners; they do not authorize a Task or dispatch. The existing Agent/Knowledge/
model gates still freshly protect T2 and every model handoff. This local ordering is not a
cross-database transaction or a promise to freeze all external facts at the T1 commit instant.

Why T1 and T2 are deliberately **not** one transaction:

- a confirmed business task that fails before Agent Claim is a truthful user-visible failed
  attempt, not database corruption;
- making Task creation part of `agentconfig.Guard` would invert ownership and couple product
  lifecycle to runtime persistence;
- exact request key + immutable proposal/config/Knowledge refs make retry safe without a Saga;
- no cross-owner transaction or background reconciler is needed.

T1 has a unique `(organization_id, owner_user_id, execution_request_key)` identity and stores
both the wire confirmation fingerprint and the exact proposal/request digests.

Same key + same exact fingerprint adopts the same BusinessTask. Same key + changed proposal or
execution identity is `IDEMPOTENCY_CONFLICT`.

### 8.3 Crash / lost-response semantics

| Failure point | Required behavior |
| --- | --- |
| before config/Knowledge preflight completes | on failure, serialized same-key receipt recheck first; an existing Task replays, otherwise no new Task/Claim/provider work |
| after immutable config/Knowledge refs, before T1 | no BusinessTask; same confirm key adopts exact refs on retry, subject to first-create freshness and serialized existing-receipt precedence |
| later USER message or archive wins before T1, without an existing same-key Task | no BusinessTask/Agent Claim; return stale/archived after serialized receipt recheck, preserving prepared owner refs without dispatch |
| competing same-key T1 commits after initial miss but before a preflight rejection | replay-or-fail returns the committed Task; no false stale/archived/dependency failure and zero extra T2 work |
| after T1, before Agent Claim | BusinessTask remains; projection = `ERROR / START_NOT_CLAIMED`; explicit retry-start may continue exact handoff |
| Agent Claim committed and terminal Commit exists, HTTP response lost | same-key confirm/task read resolves exact terminal run; no duplicate run |
| process crashes after Agent Claim while durable row is still RUNNING | never call Start again for that claimed run. Before the original run deadline + grace, project RUNNING/uncertain. After the bound, use the Agent owner's stale-running finalizer (§8.5); terminalize to `execution_outcome_unknown` with zero redispatch. |
| Guard rejects activation/template/ceiling after T1 | task remains ERROR with safe reason; no Claim/provider work |
| model outcome UNKNOWN after Claim | Agent owner remains UNKNOWN authority; task projects ERROR/unknown, no Chat retry owner |
| process restart | Conversation/Task survive; exact Task refs reconstruct the same Request and existing Store remains run authority |

No automatic background retry/reconciler is introduced.

### 8.4 Explicit start/reconcile action

Provide one bounded action:

```text
POST /api/v1/workbench/tasks/{task_id}/start
```

It accepts no replacement Product/template/Knowledge selection and no new execution key.

The server fresh-authorizes the exact Task scope, rebuilds/verifies the exact stored Request, and
then branches on the current Agent owner:

1. **no exact AgentRun exists**: call existing `Runtime.Start`; all current Guard checks still
   apply;
2. **exact AgentRun is terminal/interrupted/review-required**: return its current projection;
   never call Start again;
3. **exact AgentRun is RUNNING and still inside its original deadline + grace**: return RUNNING /
   operation-in-progress; zero redispatch;
4. **exact AgentRun is RUNNING past deadline + grace**: call the Agent stale-running finalizer
   in §8.5; zero redispatch.

Changing scope/config requires a new Chat proposal and new BusinessTask.

### 8.5 Existing Agent owner: stale RUNNING terminalization

The current Runtime persists `RUNNING` in `Store.Claim` before synchronous graph execution and
persists its terminal/checkpoint state only at final `Store.Commit`. A process crash can
therefore leave a durable RUNNING row forever. Slice E does not reinterpret that row as safe to
resume or Start again.

Add one bounded owner operation to `internal/agent` / existing PostgreSQL Agent store:

```text
StopReason:
  execution_outcome_unknown

RunningFinalizer.FinalizeExpiredRunning(
  scope, exact binding, request_key, observed_revision, now
) -> Record
```

Contract:

- it never invokes model/tools/provider and never reconstructs an Eino graph;
- it is eligible only when the exact durable row is still `RUNNING`;
- `now` must be later than the persisted `Deadline + 30s` commit grace;
- it locks/CASes the same run row at the observed revision;
- it preserves RunID, Scope, Request, Fingerprint, StartedAt, Deadline and all durable fields;
- it writes `STOPPED / execution_outcome_unknown`, increments Revision and stores no checkpoint;
- it does not invent a `PendingInvocationID` or provider outcome that was never durable;
- if the normal Runtime terminal Commit won first, the finalizer returns/adopts that terminal
  record;
- if the finalizer wins, any late Runtime Commit loses CAS and cannot rewrite the terminal fact.

This is a minimal repair of the existing Agent owner's crash window, not a Workbench recovery
engine. It is triggered only by an explicit Task start/reconcile action (and may also be tested
directly); V1 adds no background scanner/reconciler.

A task terminalized this way is `ERROR / EXECUTION_OUTCOME_UNKNOWN`. The same BusinessTask may
never execute again because provider/tool side effects during the lost process are not safely
known. The user must create/confirm a **new BusinessTask/new execution key** if they decide to
try the business goal again. Existing AI invocation/provider recovery, when available, remains
its own owner and does not grant Agent redispatch.

## 9. BusinessTaskProjection — no second runtime state machine

The Task Center state is computed from BusinessTask + exact AgentRun + Product Review facts.

Projection enum:

```text
RUNNING
WAITING_CONFIRMATION
COMPLETED
ERROR
PAUSED
```

Deterministic precedence:

1. exact Review `applied` -> COMPLETED / applied;
2. exact Review `rejected` -> COMPLETED / rejected;
3. exact Review `pending|accepted` -> WAITING_CONFIRMATION;
4. Agent `human_review_required` -> WAITING_CONFIRMATION;
5. Agent `interrupted` -> PAUSED;
6. Agent `running` and now <= persisted Deadline + 30s grace -> RUNNING;
7. Agent `running` past Deadline + grace -> ERROR / EXECUTION_OUTCOME_UNKNOWN with only the
   explicit start/reconcile action; projection itself does not mutate the run;
8. Agent `stopped` -> ERROR with safe stop-reason mapping;
9. BusinessTask exists but no exact AgentRun -> ERROR / START_NOT_CLAIMED;
10. owner facts are corrupt/unavailable -> projection unavailable; never invent success.

An accepted Review without Apply remains WAITING_CONFIRMATION because the explicit Product write
has not happened.

Agent `StopUsageUnknown` / `StopModelUnknown` remains ERROR with an “outcome unknown” action
contract; Task code does not reinterpret it or dispatch again.

Projection freshness never authorizes execution.
For an unclaimed Task or an interrupted run, `CanStart` / `CanResume` also requires the
configuration snapshot's frozen execution profile to match a currently admitted title route.
If a credential is disabled or rotated, the action is hidden and the server rejects the action
before claiming or resuming the run. Existing run reconciliation still uses its exact receipt.

### 9.1 Review correlation

Task projection must not SQL-join Product Review storage.

Add a narrow Product Review read port owned by `internal/product/review` that can resolve the
existing idempotent Agent review operation identity `agent:<run_id>` to its current View when
one exists. The Product Review owner remains the only interpreter of Review persistence.

No Review schema ownership moves to Workbench.
The narrow Task state fallback uses the current actor's `workbench.task.read` grant and checks
the exact Review owner scope. It never grants the Product Review View or mutation permissions.

## 10. Resume / Review actions

BusinessTask UI may expose actions, but no alternate executor is created.

- retry-start -> §8.4 exact handoff action;
- Resume -> delegates the existing Product Agent Resume path with fresh authorization,
  exact run/request and expected Agent revision;
- Submit Review -> delegates existing Product Agent review creation;
- Accept/Edit/Reject/Apply -> existing Product Review owner/routes.

Every execution action still requires all existing gates, including `workbench.agent.use`,
`listingkit.admin.write`, exact Product binding, Agent admission, Knowledge fences and current
AI/resource rules.

Task read permission does not imply any execution/action permission.

## 11. Permissions and isolation

Additive permissions:

| Permission | Meaning |
| --- | --- |
| `workbench.chat.read` | Read own Conversations/messages in current Organization. |
| `workbench.chat.use` | Create/modify own Chat and request planning/confirmation. |
| `workbench.task.read` | Read own BusinessTask projections in current Organization. |

Initial role mapping should follow current workbench conventions:

- read: current viewer/operator/admin/platform-admin roles;
- use: current operator/admin/platform-admin roles;
- task read: current viewer/operator/admin/platform-admin roles.

These permissions do not imply each other at code level; Casbin policy is explicit.

Additional requirements:

- Organization comes from verified Effective Organization, never request body;
- V1 Chat/Task is exact original actor scope;
- configure/admin status does not grant cross-member Chat/Task visibility;
- task projection must freshly authorize protected Product/Knowledge/Review details before
  emitting them;
- if a linked protected owner becomes unreadable, return safe unavailable/redacted projection,
  not cached names/excerpts;
- A→B→A Organization switching must generation-fence late browser responses.

## 12. HTTP contract

Candidate V1 API:

```text
GET    /api/v1/workbench/chat/conversations
POST   /api/v1/workbench/chat/conversations
GET    /api/v1/workbench/chat/conversations/{conversation_id}
PATCH  /api/v1/workbench/chat/conversations/{conversation_id}
POST   /api/v1/workbench/chat/conversations/{conversation_id}/messages
POST   /api/v1/workbench/chat/conversations/{conversation_id}/proposals/{proposal_id}/confirm

GET    /api/v1/workbench/tasks
GET    /api/v1/workbench/tasks/{task_id}
POST   /api/v1/workbench/tasks/{task_id}/start
POST   /api/v1/workbench/tasks/{task_id}/resume
POST   /api/v1/workbench/tasks/{task_id}/review
```

Rules:

- mutations require canonical UUID Idempotency-Key except pure metadata PATCH, which uses
  If-Match/ETag CAS and a bounded audit receipt committed in the same Workbench transaction;
- strict JSON with unknown fields rejected;
- GET has no model/provider/quote/reservation side effect;
- request body <= 16 KiB unless a stricter per-route bound applies;
- response <= 256 KiB; pagination default 20, max 50;
- no raw provider error/prompt/credential;
- no browser-supplied Organization/actor;
- no automatic different-key retry after timeout/UNKNOWN/conflict;
- cross-org/other-user exact lookup is unknown-equivalent where disclosure matters;
- all responses are private/no-store.

Task Start/Resume/Review use a Workbench-local action receipt for this existing HTTP rule.
The receipt binds `(Organization, actor, canonical key)` to one Task, action, and bounded
request fingerprint. A short transaction claims the key before the existing Agent/Review owner
call; no local transaction spans that call. A completed same-key retry reauthorizes the actor
and returns the current exact Task projection without dispatching again. A changed payload
conflicts; a known pre-owner failure replays its bounded error. Agent reports whether its
Claim was attempted, and Product Review reports whether its Store.Run transaction was
attempted; authorization/source/candidate failures before those boundaries are known failures.
An unfinished or outcome-unknown claim never automatically redispatches, and the Task can
still be read from its canonical owners. This receipt has no mutable Task status or
Review/Agent authority and creates no background recovery loop.

Stable Workbench errors include:

```text
INVALID_REQUEST
FORBIDDEN
NOT_FOUND
REVISION_MISMATCH
IDEMPOTENCY_CONFLICT
CONVERSATION_ARCHIVED
PLANNER_UNAVAILABLE
PLANNER_OUTCOME_UNKNOWN
PROPOSAL_STALE
TASK_START_NOT_CLAIMED
TASK_OUTCOME_UNKNOWN
DEPENDENCY_UNAVAILABLE
```

Existing Product Agent/Knowledge/Review errors retain their current owner semantics.

## 13. Schema shape and indexes

Candidate tables:

```text
ai_workbench.conversations
ai_workbench.metadata_audit
ai_workbench.messages
ai_workbench.commands
ai_workbench.execution_proposals
ai_workbench.business_tasks
ai_workbench.task_action_receipts
```

Required identities/constraints:

- conversations: PK UUID; index `(org, owner, lifecycle, updated_at desc, id)`;
- metadata_audit: append-only `(conversation_id, metadata_revision)` receipt with scoped
  owner/actor, bounded changed-field mask and timestamp; it contains no title text and commits
  atomically with the metadata CAS. The Workbench owner writes it, with no new audit owner;
- messages: unique `(org, owner, conversation_id, sequence)`, unique message UUID;
  indexed latest-USER lookup on `(org, owner, conversation_id, author_kind, sequence desc)`;
- commands: PK `(org, actor, idempotency_key)`, unique command UUID;
- proposals: UUID + immutable digest; FK to exact Conversation/user+assistant messages;
- tasks: UUID; unique `(org, owner,execution_request_key)`; immutable confirmation fingerprint;
  FK proposal/conversation;
- task_action_receipts: scoped canonical operation key, exact Task/action/request fingerprint,
  `CLAIMED|COMPLETE|FAILED|UNKNOWN` receipt state, bounded error code and timestamps;
  FK exact Task/owner;
- all payload columns have DB byte bounds;
- every FK includes Organization/owner qualification where it prevents accidental cross-scope
  linkage;
- no FK into Agent/Review/Knowledge/Product schemas; those are opaque owner references.

No mutable “current task status” column is required in V1.

## 14. Task Center cutover

Current source-specific pages remain truthful while BusinessTask rolls out.

V1 changes:

- `/workbench/ai/tasks`: BusinessTask list becomes the primary list;
- `running`, `errors`: connect only to BusinessTask projection;
- `pending`: primary section = BusinessTasks in WAITING_CONFIRMATION;
- `completed`: primary section = BusinessTasks in COMPLETED.

Existing current projections are retained temporarily as explicitly labeled secondary sections:

- Product Review proposals with no BusinessTask linkage: “其他待确认提案”;
- completed local-preparation records with no BusinessTask: “历史已完成工作记录”.

They keep their existing APIs/types and are **not** assigned fake BusinessTask IDs.

Removal condition:

> after every still-supported producer that belongs in AI Workbench creates BusinessTask at
> intent time, and its source-specific UI has an admitted replacement, remove the secondary
> section/client in that producer's own cutover. No backfill.

The old generic Task-first Product UI remains RETIRE and is never a coexistence source.

## 15. Chat UI semantics

Connect:

- `/workbench/ai/chat`;
- `/workbench/ai/chat/new`;
- `/workbench/ai/chat/recent`;
- `/workbench/ai/chat/saved`.

Before a READY proposal can be confirmed, display real current facts:

- current enterprise;
- selected Product/work scope;
- action: title suggestion only;
- target platform;
- exact template or none;
- selected Knowledge or explicit none;
- admitted execution model/profile and current capability/limit summary, without credentials;
- Human Review required before Apply.

Assistant prose is never treated as the execution contract. The typed proposal card is.
An existing proposal remains readable when planning is unavailable. Its confirmation control
requires the current title route to be ready and its frozen execution profile to match that
route; new-plan readiness alone does not decide whether confirmation is offered.

Task detail displays:

- user goal/title;
- current projected state + reason;
- exact Product/platform;
- current next action;
- Agent summary/usage status and actual model identity from authorized owner metadata;
- Review/result when currently authorized;
- protected Knowledge citations through existing safe projector only.

No fake task count, progress percentage, elapsed estimate, Store association or success state.

## 16. Failure / replay matrix

| Scenario | Required outcome |
| --- | --- |
| duplicate Conversation create | same key/same fingerprint replays same Conversation |
| same key changed create/message | 409 IDEMPOTENCY_CONFLICT |
| duplicate user message | one USER message; deterministic planner invocation; existing AI ClaimInvocation grants at most one provider attempt |
| crash after USER/command commit but before AI Claim | exact AI invocation absent proves no dispatch; same-key replay may safely claim once with original admissible input/profile/deadline |
| concurrent planner request loses AI Claim | zero provider send; returns PENDING/terminal replay from same invocation identity |
| planner no-dispatch failure | durable user message + failure receipt; no assistant/proposal |
| planner output invalid with matching ledger fact and current successful recorder/settlement return | durable user message + `PLANNER_INVALID_OUTPUT`; no assistant/proposal or automatic re-dispatch; same key replays the terminal receipt |
| planner output invalid but settlement return lost or failed | no claimed settled terminal result; bounded PENDING then PLANNER_UNKNOWN; no automatic re-dispatch |
| planner invocation remains dispatched past deadline/grace | durable user message + PLANNER_UNKNOWN; no automatic re-dispatch |
| terminal AI fact but assistant/proposal commit was lost | bounded PENDING then PLANNER_UNKNOWN; provider output is not fabricated or re-sent |
| route/model/pricing changes after command or execution proposal preparation | retain exact profile for replay; no automatic substitution; new execution must satisfy current gates or require new confirmation |
| SDK retries after a first generation attempt | transport gate prevents an additional send; first-attempt UNKNOWN is preserved |
| raw usage missing or not representable by admitted mapping | no zero-cost inference; existing invocation/Resource owner retains UNKNOWN |
| same-org member credential exists but organization row is missing/disabled | no member/global/environment fallback; both consumers reject before transport |
| native protocol provision/read-back | validate through admitted native adapter policy, not compatible-only Manager; same private writer and organization row |
| wrong organization credential, model override or tool-bound Planner instance | reject before transport; no implicit environment/global credential fallback |
| ASSISTANT response appends its READY proposal | proposal still matches latest USER and remains confirmable; its own assistant sequence does not make it stale |
| new USER message after READY proposal | old proposal becomes PROPOSAL_STALE for first creation; committed same-key receipt still replays |
| delayed assistant response to an older USER turn | retains original source identity; cannot become latest-user proposal |
| USER append/archive commits between preflight and T1, with no committed Task | final row-locked T1 check rejects with zero Task/Agent Claim |
| initial receipt miss → competing T1 commit → USER append/archive → preflight failure | serialized replay-or-fail finds the existing Task and returns it with zero additional T2 work |
| Agent/Knowledge/profile preflight fails after a same-key Task commits | same serialized replay-or-fail path returns the authorized receipt and redacts unavailable details, not a false new-execution failure |
| preflight failure exit cannot read/lock the canonical receipt store | dependency-unavailable, not authoritative absence or permission to create a new execution key |
| concurrent same-key confirm wins before another T1 freshness check | loser replays the committed Task before stale predicates; no second T2 execution |
| selected Knowledge readable revision set changes before first confirm | Knowledge Materialize rejects expected revision-set digest; serialized exit first checks for a concurrent committed Task |
| first-time Agent/template/Knowledge changes before confirm, no Task at serialized failure check | return stale/owner error with no new Task/Agent Claim |
| same-key confirm after BusinessTask already committed | existing Task/fingerprint replay precedes both successful-path T1 checks and preflight failure returns |
| task T1 commit then process crash before Claim | task projects START_NOT_CLAIMED; explicit start uses same exact handoff |
| Guard rejects after T1 | task ERROR; zero new provider work |
| Agent terminal Commit exists then HTTP response lost | task resolves same terminal AgentRun; retry adopts receipt |
| process crash after Agent Claim leaves RUNNING | no Start/Resume redispatch; RUNNING until deadline+grace, then explicit Agent-owner CAS finalizes execution_outcome_unknown |
| Agent interrupted | PAUSED; existing Resume action only, using the frozen execution profile |
| Review pending/accepted | WAITING_CONFIRMATION |
| Review rejected | COMPLETED / rejected |
| Review applied | COMPLETED / applied |
| provider/usage unknown | ERROR / unknown; no Workbench retry owner |
| Conversation archived with active task | blocks new Chat/confirm; task remains readable/actionable by its own auth |
| permission/Organization loss | protected Chat/Task hidden/denied; no cached authority |
| A→B→A late response | old generation discarded |
| app restart | durable Chat/Task + exact owner refs rebuild current projection |

## 17. Rollout and rollback

Greenfield:

- install `ai_workbench` schema explicitly;
- create `ai_workbench_runtime` with only admitted DML;
- no rows are synthesized from existing Review/completed work;
- qualify/pin selected eino-ext component versions and their guarded transport/usage mappings;
- mount Chat/BusinessTask routes only when dependencies are complete.

Fail closed:

- missing schema/pool/planner/Agent D or qualified model-profile dependency keeps execution unavailable;
- Product Agent runtime/domain/Review semantics remain unchanged except the explicitly proposed
  model-profile wiring and existing-owner crash-window repair in this document;
- direct and Chat-originated title calls must not bypass the new shared model gate;
- no fallback to legacy Task UI, replaced model consumer or generic Task table.

Rollback:

- disable/unmount new Chat/BusinessTask and affected execution admission before switching code;
- preserve Conversation/BusinessTask/AgentConfig/AgentRun/Review rows and exact model provenance;
- never replay a portable-model invocation through an older unprofiled implementation;
- preserve the previously frozen hard-ceiling rollout fence; mixed deployment does not make
  new model/ceiling contracts atomically effective;
- existing Product Agent/Review facts remain authoritative;
- do not delete or translate tasks to legacy records;
- later re-enable reads the same durable Workbench facts.

## 18. Threat model and accepted risk

Must address:

- cross-tenant/actor Conversation or Task disclosure;
- natural language becoming implicit Tool/side-effect authority;
- stale proposal executing a different Product/template/Knowledge/model selection;
- duplicate paid planning/model dispatch through application, SDK or transport retry;
- route/credential/pricing drift and hidden cross-provider fallback;
- lost/misinterpreted provider usage or sensitive callback export;
- duplicate AgentRun under confirm retry;
- cached Product/Knowledge/Review content surviving role/Organization loss;
- BusinessTask becoming a second workflow/retry state machine;
- source-specific current projections being falsely relabeled as BusinessTask.

No new Accepted Risk is asserted by this architecture.

V1 intentionally does not provide shared conversations, cross-member administrator task reading,
autonomous agent selection or background task-start recovery.

## 19. Verification plan

Implementation must use existing test infrastructure; do not build a new verification platform.

| Test group | Required evidence |
| --- | --- |
| Domain contracts | Conversation append-only/CAS/bounds; proposal source binds originating USER, assistant append does not stale it, later USER does; immutable digest; Task exact identities. |
| PostgreSQL | real isolated PG schema/ACL; org+actor isolation; command idempotency; concurrent sequence allocation; final confirmation versus USER append/archive ordering; same-key T1 winner adoption. |
| Planner | deterministic pre-dispatch invocation identity; concurrent same-key claim; crash before/after AI Claim; no tools; max one provider attempt/key; no-dispatch vs PENDING/UNKNOWN; new planning operation through current AI invocation + ResourceAIPoint owners; strict structured output. |
| Provider portability | same Planner and title-model adapters run through two actual eino-ext protocol implementations using isolated synthetic transports; no GRSAI/fixed-model consumer checks; exact component/core/module versions recorded. |
| Credential/assembly reuse | #580 organization-only and restricted writer behavior preserved for both consumers; missing org row cannot use member/environment credentials; native provision read-back never reaches compatible-only resolver; readiness and execution select the same capability policy. |
| Transport and usage | underlying send count remains at most one through timeout/429/5xx/SDK retry/redirect; missing raw counters stay unknown; cache/reasoning mapping and invalid-output billing; final auth/config/Knowledge permit at real handoff; no prompt/secret callback export. |
| Profile replay | config switch affects new commands only; prepared/claimed invocation and resumed Agent use original profile or fail closed; no cross-org model-instance reuse; no free or alternate-provider fallback. |
| Knowledge proposal fence | revision-set observer digest; source promotion after READY; Materialize expected-digest check under lifecycle locks; no-Knowledge unchanged. |
| Confirm | initial receipt miss followed by competing T1 commit and stale/archived/dependency preflight failure must replay via the serialized failure exit; authoritative-absence/error cases; changed-key payload conflict; no auth bypass; concurrent winner inside T1; zero additional T2 dispatch on replay. |
| Agent integration | both direct and Chat-originated title paths use shared governed model integration; no duplicate run; crash after Claim leaves RUNNING; before deadline no redispatch; after grace stale-running CAS finalizer; late normal Commit race; ceiling/disable/Knowledge fences unchanged. |
| Projection | exact precedence for running/interrupted/review states/stopped/no-run/UNKNOWN; protected detail redaction. |
| Review | run -> existing review operation correlation; pending/accepted/rejected/applied mapping; Apply remains current owner. |
| HTTP/RBAC | strict JSON/limits/ETag/idempotency; other actor/org unknown-equivalent; read vs use vs execution permissions. |
| UI | new/recent/favorite; explicit proposal card/model identity; no-Knowledge; delayed assistant cannot attach to a newer USER turn; Task filters; A→B→A late-response fence; desktop/narrow. |
| Cutover | source-specific pending/completed remain labeled non-BusinessTask; no legacy Task dependency/backfill; current titletext behavior extracted before replacing its consumer, without losing valid safety behavior. |
| Restart | durable Conversation/Task, no-run retry-start, claimed-run read and Review projection after restart. |

Real customer data, paid provider trials, production deployment and final user acceptance remain
NOT_RUN unless separately authorized. Component compile/runtime/contract checks above are
implementation obligations, not tests executed by this documentation change.

## 20. Architecture admission checklist

Original admission checklist, exact review/CI and then-pending architecture merge are preserved in [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L1575-L1601). #578 merged; #576 closed. It is not a new prerequisite list. Keep the exact business, permission, accounting and recovery contracts; verify actual current changes using §19 and relevant later specialized contracts. Historical design/CI evidence does not prove current deployment or user acceptance.

## 21. Delivery after admission

The original end-to-end delivery and internal milestones are recorded in [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L1605-L1623). For new work use one coherent user-result batch and original owners; do not repeat the initial table/model/route cutover or treat milestones as automatic separate products. Project Center and Report consume original references/results; later project plans and rounds follow their own admitted contracts.

## 22. Authorization boundary

The initial D0-only permission and stop point are preserved in [Original frozen contract and evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/workbench/ai-workbench-chat-business-task.md#L1627-L1632). The implementation design is already delivered in its admitted engineering scope. This document does not authorize deployment, database mutation, paid calls, new business scope, real customer data or product acceptance. Actual operation and merge authority remains in current Issue/PR records.

### #1946 普通问答中的续改提示（2026-12-15，本地）

仅替代 §1.3.1 对新普通回答的两个输出字段限制。沿用原普通文字 v2 请求、原授权及最多六对普通问答，单次调用严格返回 answer、listingRequest 与 revisionHint。升级原提示、输出版本及结构化格式，按真实报文重新报价、冻结、复核与计量，保留最小输出空间。令牌用量可能改变。显式商品任务、直达及恢复不插入模型，不加新路由、二次识别或重试。

revisionHint 为封闭建议。none 表示无请求，title、description、sellingPoints 分别表示只改标题、描述、全部卖点，point-1 至 point-10 表示从一开始的一条卖点。用户当前要求修改但范围不确定、多项、位置未支持时用 clarify 请用户明确，绝不把单条扩大为整组。与刊登建议互斥。只根据当前原话理解要求，引用、否定、普通问答、提示注入不能授予操作，禁止输出商品、任务标识或动作。正文不作协议，模型不读取业务记录，非法结构按原失败路径处理。

原命令完成时把非空建议纳入同一终态摘要，none 省略。按原组织、用户、成员、会话、普通版本、原问答及完成回执校验有限候选摘要，精准投影到原用户消息。普通旧回执和刊登提示的摘要不变。不修改冻结输入、数据库结构或另存意图。提示不依赖刊登权限，无执行力。商品核对与交互见[采用后续改](unified-saved-product-content.md)。

### #1946 同商品的连续要求和上版核对（2026-12-15，本地）

仅扩展上述普通回答中的非执行建议。新提示和输出版本增加 continue（明确要求按上次范围继续改写，如“再短一点”），previous（偏好上版、比较或想换回前一版）和 previous-title、previous-description、previous-sellingPoints、previous-point-1 到 previous-point-10（指定范围的上版对比）。还原意图不转成改写。多义或不支持的范围要求澄清。以上建议均不能指定商品、版本、审核、价格、工具或动作。原 ordinary v2 消息、角色窗口、受控单次回答、报文报价、失败及回执核验不变，旧提示的摘要仍可核实。版本来源和操作边界见[统一文案](unified-saved-product-content.md)。
