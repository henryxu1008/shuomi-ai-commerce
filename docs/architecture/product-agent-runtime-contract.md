# Product Agent 最小运行合同与接入依赖

依据：[#131](https://github.com/qq550723504/task-processor/issues/131)、
[#132](https://github.com/qq550723504/task-processor/issues/132)、
[#134](https://github.com/qq550723504/task-processor/issues/134)、
[产品战略](../product/ai-commerce-agent-platform-strategy.md)、
[目标架构](project-target-architecture.md) 与
[全新系统基线](../product/greenfield-no-legacy-migration.md)。

> **现行运行权威**：按用户决定（[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)），Eino ADK 是业务 Agent 唯一通用编排框架。以 §5.5.2 为现行接纳、执行及退役权威：当前源码已删除自建 Compose Graph、旧执行回退与双路径接纳开关；八类已注册 Product Agent 的合法新请求冻结 ADK v2（符合直接标题条件时为固定预读 ADK v2）。旧 Compose 原记录仅保留授权回读、原审核与调用核查，不提供开始/继续执行；已冻结 ADK 版本保持原执行与 checkpoint 合同。§3–§4 的业务治理不变量继续有效。§5 中早期 A1/A2/B/C 切换、旧执行兼容和试用开关描述及 §8 原 Compose 证据均为历史，不得覆盖 §5.5.2 或用于恢复退役路径。ADK 使用的 SDK Compose 原生中断接口不是旧编排器。源码状态不代表所有实例已升级或业务验收完成。
>
> 模型治理与当前估算/费用沿 [AI Capability](domains/ai/ai-capability-platform.md)、[企业共享模型](enterprise-shared-model-configuration.md) 和 [自有渠道用量](domains/ai/enterprise-owned-model-usage.md)：§4.2/§8 原最坏费用及固定供应商细节仅适用原冻结合同，现行参考估算与独立用量约束以各用途后续批准合同为准；不从旧 Ready 推定新能力、不释放 UNKNOWN。模型无关规划及精确卖点首切片已分别由 [#1798](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1798)、[#1810](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1810) 合入；其余业务用途仍按 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)。
>
> 原 #131/#132 首次准入、#573 单供应商纠偏、#134 C1/C2/C3 的阶段决定与全部旧文首见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L9-L61)。C1 使用原受治理 Model Decision 直接产生 typed Candidate，经原 Validator/Review，不另造独立 metered propose Tool；授权、来源、预算、唯一派发和人工采用保持。现行 Tool 准入沿 [Commerce Tool](commerce-tool-foundation.md)。

### C2-1 / C3-1 当前阶段范围（2026-11-02）

本节为当时分批决定的历史索引。#134 已按批准工程范围关闭，原 #1076/#1077 与后续独立增量分别保留各自的权限、结果和版本合同。图片事实/非执行性意见见 [图片事实与建议](domains/catalog/product-image-facts-advice.md)，单图视觉见 [单图视觉分析](domains/catalog/product-image-visual-analysis.md)，候选类目见 [候选类目规则](domains/listing/listing-candidate-category-rules.md)。不将旧 DEFERRED/NOT_IMPLEMENTED 恢复为现行待办，不把工程关闭视作真实运行或全部产品通过。原 C2/C3 决定、准入、D2/D3 与历史阶段门禁见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L35-L61)；版本执行资格和旧版 resume/adopt 仍按相应冻结合同。

## 1. 用户结果与阶段边界

运营从已授权商品取得有证据的结构化建议，经原确定性校验和人工 Review/Apply；不自动采用或发布。原诊断、选择工具、候选、校验、有界修复及人工审核流程仍按实际用途执行；原 title-only 首片不是其它字段的新禁令或全功能完成证据。

Must：真实上下文、fresh 授权、精确商品版本、有限执行/费用、唯一重试责任、可信校验、提案可追溯、人工 Apply。保持现有业务 owner、UI 和 Go runtime。原 #131/#132 的首片交付边界、样本、非目标与 Accepted Risk 见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L63-L82)；实际业务扩展、真实费用与部署分别授权。

## 2. 现有能力与具体缺口

原首次装配调查、当时尚未接线的接口及已退休传输见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L84-L99)；不重复开工或复建旧 TextInvoker、ListingKit、旧任务/兼容 facade。现行代码入口按任务读取：

| 原 owner | 合同 / 实际入口 |
| --- | --- |
| Run、Store、ADK/旧 Compose | [Agent 接口](../../internal/agent/contracts.go)、[Runtime](../../internal/integration/agent/eino/runtime.go)、[ADK](../../internal/integration/agent/eino/adk.go)、[Store](../../internal/integration/persistence/agent/store.go) |
| 模型调用与工具准入 | [AI Capability](domains/ai/ai-capability-platform.md)、[Commerce Tool](commerce-tool-foundation.md) |
| 领域事实、提案与审核 | [事实边界](project-boundaries.md)、[Review Proposal](../../internal/product/review/proposal/candidate.go)、[Review](../../internal/product/review/service.go) |
| 业务消费者与实际缺口 | §5.2 装配表、[AI 导航](domains/ai/README.md)、[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)、[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) |

真实来源披露与准确商品绑定仍沿原工具；source identity、readiness 或原版本 ready 均不能替代补丁证据与校验。

## 3. Owner 与调用合同

### 3.1 运行输入

应用在 verified request/Effective Organization 上构造 RunRequest：

- 固定的 `AgentDefinition{ID, Version, AllowedTools}`，复用 Commerce Tool 定义；
- `RunID`、trace、调用方真实 context reference（kind、ID），由应用生成/解析；
- 精确 `ProductKey + CatalogVersion + CatalogPublicationID + TargetPlatform`；版本是非零十进制字符串；
- 当前策略/prompt/工具版本、hard limits 与 feature flag/组织 allowlist；
- 来源/素材仅通过工具拿到授权投影，模型不能提交完整快照作为事实输入。

首个可接入场景是既有 acquisition operation：应用从 owner 读取其已发布回执，
证明它属于当前组织/允许的操作者，并取得上述精确绑定。没有回执则拒绝。
`CallMetadata.BusinessTaskID` 保留现有传输字段名，填这个真实 context ID，语义明确
为 correlation，不将其解释成新建 BusinessTask 或授权凭据；与当前组织 ImageAgent
使用 operation ID 的做法一致。通用商品入口没有合法 context 时保持未开放，
不得生成一个无 owner 的假 task ID 绕过 Registry 的必填检查。

浏览器/模型不得设置 org/user/member/roles、AgentRunID、allowlist、预算、模型路由或
审核状态。组织身份沿当前 authidentity/workbenchcontext 传递；模型 session 内的
字符串不是认证依据。每个工具调用、模型 dispatch、resume 和结果读取重新授权。
重放/缓存不绕过授权；组织、操作者或绑定变化不能继承旧运行结果。
目标平台由当前调用方显式选择并经服务端校验，进入 fingerprint/resume 比较；采集回执
不提供平台选择，缺失时不得默认 neutral、聚合平台或让模型补填。
canonical Invoker 的真实组合须注入现有 FreshWorkbenchPrincipalResolver；仅每次解析
principal 或历史 CachedRead 集成证据不能证明 fresh grant，需验证 warm cache 后撤权。

### 3.2 执行适配层

`internal/agent` 只拥有运行合同、预算/停止语义和结构化结果，不导入 provider SDK、
GORM、marketplace client、retired Task/ListingKit owner。框架适配放在 Integration，
应用只做组装。具体 Product 规则仍在 review/proposal、readiness、review 内。
SDK DTO 留在 Integration，领域接口不得依赖框架 DTO；Store 必须原子 claim/CAS 保存控制字段与 checkpoint，保持 §5.5 的唯一执行权、原调用身份和原 UNKNOWN 恢复合同。

只开放以下接口职责；具体 Go DTO 在实现时依据本合同确定：

| 接口职责 | 唯一责任方 | 必须返回/保证 |
| --- | --- | --- |
| Run / Resume / Interrupt | Agent runtime + 一个框架适配 | 运行状态、step、剩余预算、stop reason；不拥有业务生命周期 |
| 调用已绑定工具 | 既有 BoundToolSet / Invoker | 原 Result.Output、AIInvocationID、AuditStatus 与错误均保留 |
| 有界模型决策/文本生成 | AI Capability 治理的 Integration adapter | 冻结的 invocation ID、配置/prompt 引用、已知/未知 usage/cost、dispatch outcome；Agent 不选 provider、不处理 key |
| 校验候选 | Review Proposal 的纯校验 | 精确 base/policy/candidate hash、字段证据、拒绝/未解决项；不调模型、不写 Catalog |
| 接收审核提案 | Product Review owner | 幂等 pending proposal 引用；复用原 owner/事务/校验，不重跑生成、不直接 Apply |

模型选择的工具名/参数只是建议。适配层在 Registry 前核对 run 的精确资源绑定、
allowlist 和剩余预算，Registry/领域入口仍执行各自 fresh 授权与 schema 校验。
固定字段不能由模型改成另一个商品、版本或平台；任何建议修改都拒绝。
任何 `write/publish` 工具不进入首版；propose 的外部模型调用仍受费用与未知结果门禁，
“无业务写入”不等于“没有外部成本”。

### 3.3 结构化结果

返回 `RunID/context ref/base binding/agent version`、ProposedProductPatch、字段证据引用、
字段 confidence、unresolved issues、校验报告、调用引用与 stop reason。
confidence 必须标出来源/是否已知；不把 reviewproposal.Quality 或任意固定数值当模型置信度。
结果默认 `HumanReviewRequired=true`，不提供 Agent 可设的 approved/applied/publish-ready。
校验报告绑定 exact base + candidate hash + rule/policy version；candidate 修改使原校验失效。
禁止 raw provider body、secret、任意外链、隐藏推理内容进入 trace/UI。

C2-1 候选的 image-advice-v1 是带准确观察依据的只读检查/建议结果，不加入
ProposedProductPatch/Candidate.Changes 或新增可执行 DomainProposalKind。
已有原生图片选择/摆放仍用原 materials.Proposal.Images，经原固定 Validator/Target owner 重验；
通用建议不能交标题 Review 保存。结构化结果/消费者和新版本按独立设计冻结，当前尚未实现。

## 4. 状态、预算与恢复

### 4.1 状态和前置条件

| 前态/事件 | 后态 | 持久效果和责任 |
| --- | --- | --- |
| 未运行，身份/绑定/策略/预算完整 | running | 运行调用方冻结 request fingerprint；不是业务 task 创建 |
| running，工具/模型 step 完成且结果可用 | running | 保存有限 step 结果/引用、消耗与 next step；不复制权威商品事实 |
| running，请求人工补充信息 | interrupted | 仅在完整 checkpoint 已确认保存且无未决 dispatch 时可返回可恢复状态 |
| interrupted，有效 exact revision 的显式 resume | running | fresh 授权、原绑定/版本、原剩余预算和原 deadline；同一 revision 至多一个执行者 |
| running，校验完成或 repair 达两次 | human_review_required | 保存有效候选/诊断；校验失败保持不可应用，不因停止循环变成成功 |
| running，取消/耗尽/依赖失败/结果未知 | stopped | 保留明确 stop reason 和已发生调用引用，不自动重新运行模型 |
| human_review_required/stopped | 终态 | Agent 不自动恢复；人工审核由 Product Review 独立接管 |

“达到人工审核”是 Agent 推理终态；等待 accept/edit/Apply 不是运行中的 Agent step。
人工补充信息的 interrupted 与业务提案审批不同，不建立另一套审批状态机。
目录版本/策略/定义变化使 checkpoint 失效，返回冲突；不自动换成 latest/rebase。

### 4.2 Hard limits

steps、model calls、tokens、elapsed runtime、estimated cost 都是服务端正数上限；
repair 上限为两次，执行串行，不加并行 scheduler。模型不能修改限制。
每次外部调用前预留该次最坏 tokens/cost，并计入所有决策、生成和 repair 调用。
不能获得可信上界、币种不符、用量/费用未知时停止新增付费 dispatch；不把 unknown 当 0。
商用额度/扣费仍由现有 Commercial/AI Capability owner 负责，Agent 只限制自己的运行。

模型返回后只用受治理 adapter 的 observed usage 结算；不能用模型 JSON 自报 tokens。
如果实际消耗违反上界，记录异常并停止；不能声称事后检查能撤销已发生的费用。
文本 adapter 必须证明输入计数和 provider 最大输出约束才能开放；不能借用图片计数、
Review 的 token ceiling 或新造价格换算。数值随实际模型策略配置，不在合同中发明价格。

每个 step 的 deadline 是运行绝对 deadline、工具/模型 timeout 与调用方 deadline 的最小值。
人工等待不延长原运行 deadline，耗尽后只能由用户另行发起新运行。
请求取消向下传播，返回后再次检查；不允许另起失联 goroutine 绕过 deadline。
输入/单次输出保留现有工具限额；run 聚合 transcript/checkpoint 上限为 2 MiB，单模型
输出沿现有文本 adapter 的 64 KiB，超限即停止，不静默截断关键证据或清零计数。
实现对新 payload 先检查可容纳性，并为调用引用、停止原因及恢复输入预留 64 KiB；
拒收内容记录类型、call ID、字节数、SHA-256 和原因，不清空既有 History/候选/校验。
非法工具 JSON 不进入状态，并保留原 tool/audit 失败类别；超大校验报告不能标记候选有效。
最终序列化 Record（包含 checkpoint）仍须满足 2 MiB；框架 blob 过大时停止并保留调用
证据，不返回可恢复状态，不提交超限 Record。
CPU/存储边界属实现测试；fake tests 使用低限额，不引入真实模型费用。

### 4.3 幂等、失败与唯一恢复责任

运行身份为 `(org, actor, context kind/ID, idempotency key)`，fingerprint 包含精确商品/来源
绑定、target platform、agent/tool/policy/prompt 版本及 limits。同键不同 fingerprint 冲突；同键同请求
返回既有状态，不能再次开始执行。call ID 由 run + step 固定生成，与 invocation ID 关联。
repair 是得到确定性拒绝后的新 step，不是重试丢失响应的同一次模型调用。

| 失败边界 | 行为 |
| --- | --- |
| 工具读取失败/取消 | 首版无自动重试；报告 tool_error/cancelled；不进入假成功或 fallback 到 legacy |
| Tool AuditStatus=record_failed | 保留状态与有用诊断，停止后续步骤并标记 audit_unavailable；不重调工具补审计 |
| 模型 dispatch 前记录/预算预留失败 | 不 dispatch，停止 dependency_unavailable；不存在待推测的外部效果 |
| 模型已 dispatch，响应丢失/超时/结果记录失败 | 标记 model_outcome_unknown，保留 invocation ID，不重试、不换 provider、不释放未知消耗为零 |
| checkpoint 保存失败/响应丢失 | 不暴露可 resume 的成功；读取唯一记录确认状态；不得以缺记录推断模型未调用 |
| 并发 Start/Resume | 唯一 run 身份 + expected checkpoint revision/CAS；失败者只读取，不能 dispatch |
| 重启/取消后发现 in-flight 调用 | 由 AI Capability 的既有 invocation 事实判定；未决则停止，不能从旧 checkpoint 重发 |
| 输出交付/提案保存响应丢失 | 用原 run/result hash/review key 查询同一 owner；不重新生成或 Apply |

现有合同的实现约束：文本 transport 以进入 `http.Client.Do` 为保守发送边界；排队、配置
重读、BeforeDispatch 或 SDK/wire 构造拒绝可返回确定未发送标记。Governed adapter 只有
确认本次唯一 Claim、未发送且现有 `RecordInvocation(Failed)` 的终结与 Commercial 释放
整体成功，才向 runtime 返回 `ErrModelNotDispatched` 和零用量；Claim 未确认/已被占用、
终结或释放未确认时继续保留 UNKNOWN。runtime 只结清当前 step 的预留，保留历史消耗、
调用引用并停止，不自动重发。未取得唯一 Claim 前的错误不作为清除已有调用事实的依据。

确定性 Validator 接收 runtime 克隆的本 run History。当前标题策略只接受准确 canonical
工具版本、CallID、成功审计、精确商品/版本/publication 的工具输出中实际披露的 raw evidence
字段，并继续执行原 Review/Proposal 规则。证据门槛使用与模型相同的有界 prompt 投影；
被省略字段、source identity、ProductKey、资产或 readiness 不能替代 raw evidence。读取结果
和提交 Review 共用该门槛。暂停恢复保留相同 History；具体 flow payload 使用 Go 标准 JSON
编解码，避免框架反射序列化破坏嵌套 RawMessage，仍由 Eino 保存 checkpoint、Store 执行原 CAS。

Temporal/调用方拥有 run 级调度，首版不得设置会重放完整有费用循环的自动 retry。
框架的 failover/重试必须关闭或由 AI Capability 的单一策略控制；不得叠加 SDK 默认重试。
当前 ImageAgent 的 Review 专用 replay envelope 不能直接用于文本模型结果恢复。
在文本调用的可恢复结果合同/记录尚未完成前，只运行 fake 模型，不开放真实 dispatch。

持久化：运行调用方与框架 checkpoint adapter 是同一运行状态 owner，使用同一事务/CAS
保存运行控制字段与 checkpoint；不以独立 KV + 第二 run 表做双写同步。框架 blob 只是
内部推理状态，不能被浏览器提交/替换，不能持有 token/key 或当作当前授权缓存。
AI invocation 和 Product Review 的持久事务保持各自 owner；上述未知结果停止规则负责
跨边界，不为本批新建 Saga/outbox/reconciler。自动恢复任务不在本次范围。

stop reason 至少覆盖：budget_steps/model_calls/tokens/runtime/cost、repair_limit、
cancelled、unauthorized、binding_conflict、invalid_model_output、tool_error、
audit_unavailable、dependency_unavailable、model_outcome_unknown、checkpoint_conflict。
不透传原始 SQL/provider 错误；面向 UI 区分“未执行”“已停止”“结果待核实”。

### 4.4 调研与选品：按原键找回一次运行

**设计范围：** 操作人刷新页面或重开同一结果，从原记录找回同一份建议，不重新调用模型。这是对既有运行合同的应用层去重，不是第三种运行方式。基于 `424dc620`，新切片待独立架构复核；不授权部署、付费、扩充数据来源或新的执行入口。

**可删的接线。** [`marketResearchApplication.readRun`](../../internal/app/httpapi/market_research_execution.go) 与 [`productSelectionApplication.readRun`](../../internal/app/httpapi/product_selection_execution.go) 各有一份 45 行的原键读取流程。只在 `internal/app/httpapi` 提取一个包内函数，使两者成为薄适配：各自传已有 `currentIdentity`、两个原 Store、固定的 context kind/已注册 Agent ID 与版本、领域历史授权方法。研究只在历史授权位置保留 `researchHistoryError`；选品原样传错。不能在函数出口做全局错误翻译。没有新注册表、接口层或第二份查询。直接 GET、原键重复 start 命中及 resume 前置读取继续走原方法；后两者的执行部分不进共享函数。

| 次序 | 共享函数必须沿用的动作 | 失败时的边界 |
| --- | --- | --- |
| 1 | 校验路径 contextID/key 都是 UUID；按当前业务应用重新取得获准的 org/actor/effective member，再检查两个 Store 可用。 | 不采用浏览器提供的身份或授权，不提前读快照、正文或凭据。 |
| 2 | 原 Agent Store `LookupContext(org, actor, 固定 kind, contextID, 原 key)`；原 AgentConfig Store 用该 run 自带的完整 `ConfigurationSnapshotRef`（ID **和** digest）`LoadSnapshot`。 | 查错照原样返回，不当作无记录；仅 lookup 明确未命中才在此处返回 `agentconfig.ErrNotFound`，不换 key。 |
| 3 | 核实 frozen scope/member、该领域 AgentID/version、contextID/key；只在 run request 的比较副本清空自指 configuration ref，然后与 frozen request **全值相等**（含原 Binding、mode ref、版本、限额等）。原 run/ref 不变。 | 不匹配冲突，不以当前模式、配置、候选或最新快照补齐。 |
| 4 | 用完整原 Binding 调该领域 `Inspector.AuthorizeHistory`，返回的 org/actor/member 须与当前身份相等。 | 未授权既不投影部分候选/正文，也不尝试结清过期运行。 |
| 5 | 只有授权成功且原状态 RUNNING、当前时间严格晚于原 deadline + 30 秒，才调用原 Store `FinalizeExpiredRunning(scope, binding, key, observedRevision, now)`；使用其返回记录/错误。 | 事务、并发 revision fence、迟到写入、清 checkpoint 与未知终态均由原 Store 处理；读取不启动/恢复 ADK。 |

**适配器保留什么（Must）。** [研究](domains/research/market-research-evidence-analysis-v1.md) 固定 `ResearchSelectionContextKind` 与 Research 定义。逐项验证项目、2–5 个原候选、原有效 link、证据 digest、`amazon_data` 原观察及 Collection 权限；发送前要求当前 revision/selected link，历史不要求仍选中或 revision 未变，原 link/来源必须仍可读。来源撤权或解除绑定时，保留原 403 和 `operationMayExist`，不可退化为通用 404。[选品](domains/research/product-selection-comparison-agent.md) 固定 `SelectionContextKind` 与 Selection 定义，沿原 Collection Inspector 验全部商品，不能套研究项目/来源限制。归档一件后，原 run 可为 404，而原 prepare receipt 是 403；两者都不表示可以重新发送。

**不合并 start/resume、投影或账本。** 研究 start 只有在未尝试 claim、请求未取消、原 mode 已变且二次原键 lookup 明确不存在时，才返回 `false, ErrChanged`；否则不能据此放弃原 key。选品的 start bool 在 HTTP 被丢弃，合法的 start/read/resume 路由错误仍保守返回 `runMayExist=true`。领域 `projectRun` 仍从原 `ModeSnapshotRef` 读取模式，经现有 `decisionUsage` 区分已确认用量为零、未发送及未知；超时、账本未知不得重发或补扣。ADK、精确 consumer/发送前全候选检查、准备回执、人工恢复、账本和业务数据 owner 不变。

**合成验收（实施前置；非运行报告）。**

- Must：用两种 kind 运行同一组原键找回用例。跨 org/actor/member、错 kind、错 key、错误 ref/digest 或篡改冻结 request 均不能获得结果；查库失败不证明不存在。撤权且已过期，验证没有 finalizer 调用；有权且已过期，验证只有原 Store fence、旧 revision 不可再提交，模型/工具发送计数不增加。保留两个 Store 的原失败结果，不新增自动重试。
- Must：保留原 HTTP `TestResearchHTTPUsesOriginalConfigurationToolLedgerAndRecovery`、`TestResearchHTTPReferenceZeroUsageKeepsOriginalReadonlyJourney`、`TestSelectionHTTPUsesRealConfigurationToolModelLedgerAndReceipt`、`TestOwnedDecisionHTTP`；检查换选但原 link 有效仍读历史、撤 link 隐去全部结果及选品归档的 404/403 分流。
- Must：`TestDecisionUsageDistinguishesNoSendZeroAndUnknown`、`TestDecisionResumeUsesFrozenRun`、两个 `Test{Research,Selection}ModelUsesExactConsumerAndFreshAllCandidateDispatchGate` 和 `TestExpiredRunningFinalizerFencesLateRuntimeCommit` 不得弱化。若为复用而需统一授权/错误/MayExist、增加状态、或修改原 Store/模型账本，则停止扩大范围。
- Should：review 直接比较两个适配器的固定参数与既有调用方；不以总行数、另写一个框架或多做一次真实模型调用作为验收。

## 5. 复用框架，不自建通用引擎

### 5.1 当前选型与迁移设计候选（#1795）

**Design Basis: Independent Architecture。** A1 [两轮独立复核](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1800#issuecomment-7469310328) 绑定 `e398c32ea272c93e1430539b7ad39991d1a0ae29`。[A2/B/C 独立开工复核](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1800#issuecomment-7470019973) 绑定 `c670effa60d38ad2d60766ed6058482cf3bcf333`，A1、A2、B、C 均达到 IMPLEMENTATION_READY。A1 单独接纳范围仍为原默认人工审核模式下获准的项目标题和精确 1／2 条卖点。复用 Eino v0.9.21（Apache-2.0）。Eino ADK 负责通用 Agent 运行，Eino Model/AI Capability 负责受治理模型调用，Temporal 负责原持久业务工作流，Commerce Tool、领域 owner 与人工审核继续负责业务效果。

**用户结果与边界。** 原商品标题优化和卖点生成继续通过正常商品入口、Chat 或项目步骤使用准确商品资料，形成可审核的结果；切换合格模型不改业务 Agent。后续所有实际使用通用 Agent Runtime 的消费者迁入同一 ADK 执行机制。不是所有 LLM 调用都需要 ReAct Loop；普通规划、意图分类、确定性业务服务不为迁移强加循环。图片生成/处理、刊登、履约、定时触发继续原 Temporal/业务 owner。禁止把 ADK 仅作为旧自研通用 Graph 的包装，长期维护两套通用 Runtime 或复制业务/运行事实。

### 5.2 已核实的版本、消费者和 POC 边界

原 Windows/Go/Eino v0.9.21 POC、装配基线、#1798 规划证据见[固定原记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/3e40d62e651ed5474bcec00452b31abac3e7c58d/docs/architecture/product-agent-runtime-contract.md#52-已核实的版本消费者和-poc-边界)。隔离替身不证明真实 PG、账本、供应商或生产恢复；旧 NO-GO 不改变 ADK 迁移决定。

固定版本可用接口以 [ChatModelAgentConfig](https://github.com/cloudwego/eino/blob/v0.9.21/adk/chatmodel.go#L260-L414)、[Runner](https://github.com/cloudwego/eino/blob/v0.9.21/adk/runner.go#L64-L151)、[Handlers](https://github.com/cloudwego/eino/blob/v0.9.21/adk/handler.go#L139-L259)、[BaseModel](https://github.com/cloudwego/eino/blob/v0.9.21/components/model/interface.go#L32-L71) 为准。Model 使用 BaseModel，工具需要相符的 WithTools 合同；MaxIterations 约束模型生成循环而非全部业务预算。GenModelInput/Handlers 可以组织输入和调用边界；优先 Handlers，不新写通用循环。Runner 提供非流式 Run/Query、Resume/ResumeWithParams、CheckPointStore；其内部取消/中断 checkpoint 保存行为不是原 Agent Store 的持久成功证明。使用 SDK 内部执行机制，不需要把 ADK DTO 扩散到领域合同。

在固定基线搜索 `einoruntime.New` 的生产构造点（下表不包括测试；最终实施前再核对别名、动态装配和调用者）：

| 批次 | 当前实际消费者 | 迁移责任与结果 |
| --- | --- | --- |
| A1 | [项目当前商品步骤](../../internal/app/httpapi/project_execution.go) → [Workbench 确认和执行](../../internal/app/httpapi/ai_workbench_application.go) → [商品内容运行选择](../../internal/app/httpapi/product_content_application.go) | 先迁已准入、原模式为默认人工审核且实际走固定预读的 title-only 和精确 1／2 条卖点合同。走同一批准、执行、结果和审核入口，具体分支见下文。 |
| A2 | [采集标题](../../internal/app/httpapi/product_agent_title_runtime.go)、其余标题/商品内容配置、商品描述、脚本等现有合同 | 先完成其余标题入口，再按原功能迁其余商品内容。保留受限动态读取、反馈恢复、脚本沙箱和人工采用。专用标题试用继续用其自己的准入和配额。 |
| B | [刊登资料](../../internal/app/httpapi/listing_materials_application.go)、[市场研究](../../internal/app/httpapi/market_research_application.go)、[选品](../../internal/app/httpapi/product_selection_application.go)、[经营诊断](../../internal/app/httpapi/shop_diagnosis_application.go) | 迁现有受限工具、领域提案和校验；验证动态工具循环；不借迁移扩大调研覆盖、外部副作用或已批准业务范围。 |
| C | [自有商品整理](../../internal/app/httpapi/own_product_intake.go)、[单图视觉意见](../../internal/app/httpapi/image_analysis_application.go) | 两者也实际消费旧通用 Runtime；核对多模态输入、同一调用/图像限制及 DomainValidator，满足原合同后共用迁移后的运行机制。不能因只迁文本而遗漏共享 Runtime 消费者；不是 ImageAgent 生图 workflow。 |
| 不迁 | Workbench 的直接 Chat/计划/意图等受治理模型调用，ImageAgent/Marketplace/Temporal 原业务流程 | 这些不是旧通用 Agent 执行器本身；保留各自运行合同。Workbench 通过原业务任务入口消费已迁移 Agent。 |

A1 验收走现有项目当前商品步骤的正常 Workbench 入口。运营选择已保存自有商品，确认标题或卖点方案，任务保存精确请求后调用 `workbenchExecution.startTask`。读取和反馈走[原任务操作](../../internal/app/httpapi/ai_workbench_tasks.go)，审核走原 Review。A1 用现有执行配置认定入口资格，继续校验项目步骤、冻结范围和商品版本。在原 AgentConfig 首次冻结时，只有同一事务取得的原执行模式为 `ModeDefault` 才可冻结 ADK 版本。原 FullAccess、AutoApprove 等其他已批准模式继续使用相应原执行路径；该切片不更改用户的执行模式、原采用权限或 Review 的授权规则。已进入同一路由的其他任务（如定时、技能、脚本或其他字段组合）不自动迁入 A1。

| A1 冻结合同 | 现路径与用量 | 必须保留的分支 |
| --- | --- | --- |
| 项目商品步骤，title-only，已准入且当前走固定商品预读的配置 | 普通确认 → 原 Content Agent 的预读路径。已读资料充分且候选有效时，验收一次 canonical read、一次受治理生成。运行上限取原冻结请求。 | 原标题合同允许的来源读取映射到下面的固定 ADK 工具边界。保留反馈和原修正策略。首个成功范例只用商品预读和一次生成；资料不足时仍可在原权限和剩余预算内补读来源。若该配置的合法分支尚未接通，暂不对该配置启用 ADK；已冻结请求不可动态换执行器。 |
| 同入口，精确 1／2 条项目卖点（含当前两条单来源变体） | 从已确认的条数及原冻结输出策略确定业务合同。固定预读一次，单次模型决策，非法候选不自动修复。 | PROPOSE 通过原校验后待审核；缺必要事实的 INTERRUPT 保留原任务暂停和有界补充信息能力。保留原剩余预算和明确授权；续跑不是框架隐式重试。两条单来源变体沿用原别名映射。 |

普通采集标题运行和专用标题试用是不同装配点，后者不能当作 A1 正常入口证据。固定版的业务暂停生命周期已有隔离证据（见 §5.5），A1 还须通过正常任务入口验证合法暂停和反馈，保留原预算耗尽、失效及禁止恢复的结果。#1781 已有标题规划跨模型证据可复用，精确条数和来源合同的跨模型切换仍归 #1781。整个 Issue 的跨模型验收按实际用途及证据记录。

分批顺序是候选实施安排，#1781 已交付首批模型无关规划，后续业务合同沿其原范围推进。#1795 负责通用 Runtime 及现有内容执行接线，#1781 负责模型能力/协议/用途资格与任务级治理，#1783 负责有界上下文；业务输出字段、合法参数、证据与审核采用由原领域 owner 持有。模型业务解耦的共同原则见 [AI Capability §5–7](domains/ai/ai-capability-platform.md)，不由模型接入工作自行定义业务合同。一个用户结果一个主要 PR；迁移各切片的公共文件由唯一 Writer 串行处理。市场调研完整业务能力、其他平台开放与图片商业化不是本批统一前置。

### 5.3 目标接线与保留合同

```text
现有业务入口 / Workbench ExecutionPort
  -> 原应用装配（可信 Request、Definition、AgentConfig、Authorizer）
  -> 原 Agent Store / claim + exact revision（唯一执行权）
  -> Integration 的 ADK 适配（Runner + ChatModelAgent + Handlers）
       -> 现有 GovernedModel / AI Capability / RouteConfig -> Eino Model / provider
       -> 已绑定 Commerce Tool Gateway -> 原 Service/Query ports
       -> 原 Validator / DomainValidator（纯业务验证）
       -> 原 Store.Commit（状态与 checkpoint 同一 CAS）
  -> 原 Review / 领域结果 owner -> 用户审核与采用
```

领域接口及原有 Request/Binding/ContentSelection、ModelInput/ModelResult、Observation、Record、ToolRef 等仍是业务合同；[实际接口](../../internal/agent/contracts.go) 与 [现有执行](../../internal/integration/agent/eino/runtime.go) 为基线。ADK DTO、事件及 checkpoint codec 仅留 Integration。Application 不持供应商差异或新领域规则。typed Action/ModelResult 是运行边界上的可信解析结果，不要求所有模型在 wire 上逐字生成该内部形状；具体已冻结解码器和发送合同保持有效，改变表示时按原设计准入验证等价内容、来源、调用身份及失败终态。普通标题/卖点生成不为证明 Runtime 能力强行增加 planner、工具循环或额外调用；已有合格资料可完全不调用模型。

| 现责任 | ADK 复用方式（候选） | 不变量 |
| --- | --- | --- |
| 现通用 Graph 的节点调度/循环/停止 | ChatModelAgent/Runner 承担生成循环与事件消费，Handlers 承担必要适配；移除由旧 Graph 重复负责的通用编排 | 显式限制 MaxIterations、按原实际 Steps/ModelCalls/预算/期限/结果执行；不能无限迭代 |
| 固定业务预读/输入构造 | 现有授权商品/来源预读 + GenModelInput/Handler，避免模型先付费选择已知工具 | 预读仍产生原真实工具观察与审计；不得伪造 ToolCall；已披露来源和准确版本保留 |
| Quote/Decide | 现 GovernedModel 到 ADK BaseModel 的窄桥接；Generate 由原受治理接口完成。以可信 ModelInput 及原 Quote 执行，不把 ADK 自由消息作为调用资格 | SDK 事件只是投影；保留原完整 ModelResult、InvocationID、ObservedUsage、已知/未知、结构化 Action 与来源，非模型文本自报 |
| ToolGateway | 仅将已准入的绑定工具通过 ADK 原生工具机制暴露；现有文本 Action 到 native tool loop 的桥接需专门验证 | 不直接访问 DB、外部平台、文件系统；工具名/参数不可信，原 Registry/权限/限额/审计及真实执行证据保留，不冒充 provider native call |
| 上下文 / Skill | 保留真实冻结资料与许可；可复用 ADK Handler/Middleware 承载通用处理 | 模型看到的证据和 Validator 实际引用一致；不摘要权威事实，不引入未授权的付费总结、任意脚本或宿主目录 |
| 结果 | 按原 typed Action 执行原纯校验，再按现有重试或终态规则结束调度并交接 Review/DomainProposal | 不能由模型、ADK final message 或结束事件决定采用、付款、刊登或业务成功 |
| Checkpoint / Resume | Runner checkpoint 通过原 Store 原子提交；具体接口见 §5.5 | 单一持久 owner、原 claim/CAS、旧冻结合同、原调用身份/UNKNOWN 不变 |

A1 使用非流式 Runner。固定预读由应用已批准的工具合同执行，模型不需要选择这次读取。单次决策候选把一次 ChatModelAgent 生成设为 1，获准的多次显式决策由有界 ADK 生命周期调度。不得把这一配置当作整次业务运行只有一次调用的授权或限制。`Steps`、`ModelCalls`、报价及 deadline 继续使用原约束。A1 标题可以借 ChatModelAgent 的原生工具循环进行合法补读，子 Agent 的生成上限必须容纳原合同允许的决策。外层只按已确认的反馈或原可修正校验结果继续，耗用始终由同一原预算约束。不得将所有标题、卖点或其他商品内容统一压成单次调用。未获准不得使用 ADK ModelRetryConfig、ModelFailoverConfig、隐式结构修复、摘要或自动切换渠道。适配器的 Stream/WithTools 等接口按该已准入能力明确支持或拒绝，不提供绕过受治理调用的默认实现。

**A1 标题补读来源。** 固定 canonical pre-read 保持应用拥有的原网关调用。模型经原受治理解码器返回的 `Action.Kind=tool` 只在等于 A1 已授权的 `product.source-evidence.inspect@v2.0.0` 时映射到一个静态注册的 ADK 工具。重复要求固定预读、未知工具/版本或不在该次许可范围的引用按原工具拒绝语义停止。ADK 工具调用只做框架调度，网关的真实工具、参数、企业/成员、商品版本与业务任务均从原冻结 Binding 和当前授权得到。原前置 guard、步数、截止时间、原 step 派生 CallID、审计、状态大小和只读限制继续适用。审计或来源读取失败时停止后续生成；成功时将原审计观察追加到 typed History，让下次 Quote/Decide 消费它。SDK 的工具回执不作为商品证据、供应商直接调用或独立计量。精确条数卖点仍使用原禁止工具请求的合同。

固定版隔离验证中，按同一标题请求的原固定读样本、原 ToolRef、工具网关与 Validator 接口替身完成原生来源补读。成功路径有一次来源读取、两次受治理调用替身和一次校验；第二次调用持有前次原调用身份及带审计来源观察。错误工具版本、读前撤权、审计失败均停止后续模型调用。该验证未将实际 HTTP 与 Tool Registry/审计存储接通。

### 5.4 模型、工具、预算与业务结果

1. 首次或恢复进入时按原 Authorizer、精确 Request/Scope/fingerprint、配置/技能/商品版本、当前项目停止 fence 核对；Store.Claim 确认成功后才可执行。重复/冲突/claim 结果不明只读取原记录，不启动 Runner。
2. 调用前复用原 guard、Quote、Usage.Reserve、稳定 step/call ID、Invocation identity、真实调用 owner 的预留与单次派发；保留现 [steps.go](../../internal/integration/agent/eino/steps.go) 的语义，不复制费用公式或依赖 ADK 事件计算费用。新任务使用同一业务合同，型号仅通过 #1781 已准入配置改变。
3. 已知无发送且原预留关闭确认时按原 no-send 路径；已知用量但结构/事实校验失败只结算已发生用量、不采用；响应丢失、缺/矛盾用量、原派发/提交待核实仍由 AI Capability/Resource 原 invocation 判断，保留身份及预留，不自动重试。取消、timeout、Runner error 或 event iterator 结束均不构成未发送证明。
4. 模型 Action、工具请求、外部内容与反馈是不可信数据；域校验只用可确定结构、数值、来源、版本和授权；不加入自由文本关键词穷举或第二模型互验。固定预读与后续工具只暴露真实已授权字段。保留原审计、候选 hash、失败诊断与 Review 幂等键，审核/采用不等于继续 Agent 推理。
5. 运行绝对 deadline、step/model/token/cost、2 MiB Record 上限及原模型输出上限继续有效；SDK 产生的额外消息、事件与 blob 均计入相应边界。不得因序列化/压缩丢失已发生调用引用；禁止把原响应正文、密钥或未授权资料放入日志。ADK 取消后须等待原执行可确认的收尾/持久结果，不启动脱离 deadline 的额外付费操作。
6. 每次已准入派发在本次 claim 的私有桥接内保留完整 `ModelResult` 与错误，对应一次确定的 invocation。该对象不从 ADK 文本反解，也不靠消息次数补记。事件可投影结构化建议或暂停信号；迭代器失败、取消、重复和缺事件时仍按原类型化派发结果确定用量和 UNKNOWN。需要跨运行保存的调用引用、审查输入和预算进入原 Record，不能靠进程内桥接或自由文本重建。以已知结算后出现 SDK 错误和派发后响应未知两个目标回归核对。

### 5.5 持久化、checkpoint、原子恢复与切换设计

原 [Store](../../internal/agent/contracts.go#L343-L359) 是唯一 run/control/checkpoint 权威；原配置 guard 与 [ClaimInTransaction](../../internal/integration/persistence/agent/store.go) 的 claim/项目停止检查继续串行化。ADK 的独立 CheckPointStore 不能直接成为新的业务库、授权事实或完成证明。

候选方案：借鉴现 Compose run-local checkpoint buffer，为每次已 claim 的运行提供有界 ADK CheckPointStore 适配，按准确 run identity 读取该记录已提交的框架 blob；仅在该次受限执行中暂存 SDK 的 checkpoint 写入。SDK event/interrupt 不是持久回执。完整 drain 与终态判定后，复用原 Store.Commit 在原 claimed revision 的同一 CAS 中提交控制字段、已发生调用引用和完整 checkpoint；只有确切提交成功且无未决 dispatch 才向消费者返回 Interrupted。Checkpoint 失败、超限、丢 ACK、取消中间状态按原合同停止/查原记录；不回退到旧 checkpoint 重发。Resume 先按原身份、精确 revision、反馈大小、授权、预算及原 deadline 取得唯一执行权，再用匹配版本 blob 调 ADK Resume；不从用户 session/模型消息建立新的恢复凭据。

固定版 [Runner 事件处理](https://github.com/cloudwego/eino/blob/v0.9.21/adk/runner.go#L264-L337) 对取消或业务中断先尝试 `Set`。保存失败会先发出错误事件，随后仍发出原取消或中断事件。恢复时 `Get` 返回本次 claim 读到的旧 blob，旧字节存在不代表本次 `Set` 成功。本版的这条 ChatModelAgent Runner 路径未要求 `Delete`，完成状态及 blob 清理由原 CAS 负责。仅当读完事件、收到合法业务中断、当前 run ID/claimed revision 对应的新暂存确认成功、无未决调用且原 CAS 确认时，才发布可恢复状态。失败保留调用事实，按原止损合同保存或回读，不把旧 blob 提升成新的可恢复版本。

Windows / Go 1.26.5 / Eino v0.9.21 的隔离 Spike 在缓存 postgres:16-alpine 上使用真实 Agent Store。固定版 ChatModelAgent 原生工具创建中断，原 CAS 写入后通过新 PG 连接读回同一 blob。原键只读、过期 revision 被拒，显式恢复可完成。第二次中断注入 `Set` 失败时，确实同时收到错误和中断事件，旧 blob 仍可读，原 Store 按停止结果提交且未再调用模型替身。该 probe 使用合成工具和模型，按调用方未使用第一次提交回复模拟回读，不是网络丢 ACK 注入。取消时原账本和 typed ModelResult 的组合收尾、真实业务 API/AgentConfig/Review 仍待验证。

**业务暂停候选。** 固定版 ChatModelAgent 在独立的结束节点执行 `AfterAgent`。当该次受治理的 typed Action 要求补齐资料时，由 Handler 在这一节点使用 SDK 的 `compose.StatefulInterrupt` 保存暂停。无需合成工具调用，也无需登记 Commerce Tool。Runner 完成原暂停节点后，由单子 Agent 的有界 `adk.LoopAgent` 继续已有合同允许的下一次决策。每次生成仍经原 guard、Quote 和剩余额度，后续 ModelInput 由原 Record、真实观察与本次授权反馈构造。明确恢复前不给桥接注入反馈，也不进入下一次生成。区分授权者提交原合同允许的空反馈和从未授权恢复。结构化候选通过原 Validator 时才用 SDK 的退出动作结束有效生成，之后按原 Review 规则交接。校验失败按原策略停止或在批准的剩余修正次数内将原校验意见交给下一轮。SDK 留存的消息不直接进入供应商请求。调度达到上限时按原预算与业务终态判定，禁止把循环结束当成成功。SDK 消息、退出事件和已显示的建议都不给予执行或采用权限。

隔离实测将合成受治理接口返回的 `Action.Kind=interrupt` 交给上述 Handler。JSON 重读业务 State 并重建 Runner 后，仅 SDK Resume 不追加调用；带已授权标记的原反馈和明确空反馈均保留原合同，可继续下一次受治理调用。第一条调用身份、模拟用量和历史保留，下一步使用同一 Run 的新 step ID。第二次报价超剩余预算时未再次调用；首个 PROPOSE 经原校验接口替身判为有效时提前结束，全程一次调用。该证据使用原接口替身、内存 checkpoint 暂存与重新构造，未模拟进程重启。原 PostgreSQL/CAS 已在上段的独立 SDK 中断用例验证，两个结果不能替代正常业务入口、项目停止与授权、账本和审核的组合回归。

**历史：A1 执行版本候选（现行以 §5.5.2 为准）。** 以下版本表、试用开关及过渡规则仅记录已退出的迁移阶段，不得用于新接纳或旧 Compose 恢复。使用 `agent.Request` 的服务端可选执行版本（带 `json:",omitzero"`），只支持缺省的原 Compose 与明确的首个 ADK 版本。版本随原 [AgentConfig 快照 Prepare](../../internal/integration/persistence/agentconfig/snapshot.go) 进入已受 digest 保护的 Request JSON。Workbench 在确认时已将同一 Request 保存至 BusinessTask，任务可能先于 Run 写入。原 [Guard](../../internal/integration/persistence/agentconfig/guard.go) 比较启动请求与冻结快照，原 Run 再存同一 Request 及不透明 checkpoint。选择器读取这一字段分派已冻结请求；新版本同时声明对应精确 checkpoint 格式。版本未知、声明与 blob 不匹配或执行器不可用时按原失败/保留状态返回。模型 profile、权限、调用身份和业务选择继续用原合同。无需在 Workbench 加第二个选择字段、增加数据库列或把版本传给模型。

| 现有时点 | 版本与回读规则 |
| --- | --- |
| 仅有规划建议，尚未确认、也未建立原配置快照 | 建立执行请求时由已批准的入口策略选择。原建议的资格、价格、范围、确认和后续权限检查照旧。 |
| 已有配置快照（包括尚未建 Run 或确认响应丢失） | 在现有 Prepare 事务中，原作用域与键命中时先校验原输入指纹，直接使用原快照的执行版本。新建才选择切换策略的值，并以原事务刚确定的 ModeSnapshot 把 A1 限在 ModeDefault。该服务端选择同原预算一样属于冻结输出，不进入公共重试指纹。原模式、绑定及模型核验保持原样。 |
| 已有 Workbench BusinessTask 或 Run | 使用原任务/Run 的 Request 和原配置快照核验，先匹配原键、作用域与载荷，再按适用的原 claim/CAS 处理。缺字段是原 Compose，旧 JSON/摘要应逐字节保持，旧 blob 只至原格式执行器。已有 pending、正在执行及 UNKNOWN 各自继续原回读或恢复规则。 |
| 切换或回退部署 | 新建快照可切换获准入口；一个已冻结请求保持同一版本。关闭新 ADK 接纳后，原 ADK 任务仍用同版本回读/恢复，或在原合同许可时暂停，不能回退为 Compose 重发。放量前验证运行中所有实际消费进程均能识别两个值。 |

当时应用通过 `productAgent.projectContentADK` 接纳 A1，缺省为 `false`。仅在所有实际消费者均识别两个版本的部署中启用。回退时将此项设为 `false`，并保留可读回、可恢复已冻结 ADK 任务的应用版本。

原快照/任务/运行的 Request 摘要可用这一可选字段绑定新版本；已有摘要不重算、不回填、不补写执行版本。隔离序列化 Probe 使用现有 Request 样本验证缺省字段逐字节保持原请求 JSON 和样本哈希，显式版本改变摘要。业务提案、配置快照、确认、任务及 Store 的组合回归仍需覆盖已有配置快照但无 Run、原键异载荷、旧任务直接读取/显式恢复、新旧版本同时部署、回退和未知格式拒绝。在消费者可安全处理已冻结请求且无旧执行依赖后按退役条件移除过渡路径。

过渡仅用于原冻结任务及未迁移的明确消费者，不得新增 Compose 通用能力分支。每个切片列出正常入口、已切换新任务、原记录读回、原待核实核对、回滚范围和所需旧路径。停止新 ADK admission 的回退只影响尚未建立的任务；已冻结 ADK 任务仍按原合同处理，必要时只读/暂停并保留恢复能力，不降级为 Compose 重发。原路径退役需证明全部适用消费者已迁移、无依赖原执行器的有效未完任务或原合同允许的明确处理方案、原历史/账本读回保持。只删除重复通用编排，不机械删除 Eino Compose 内部依赖或独立业务所需机制。

#### A2、B、C 同批接入设计

用户确定 A2、B、C 在同一交付批次完成。设计核对基线为 A1 候选 `c9a037dd0f90a109ab18eb03db6bb2664d8208cc`，主线 `5d8d6ff700a668664a22a7e6bcdbc6aec4be766f`。从生产构造点确认共有 11 个装配，范围如下。新运行仍绑定原注册 Agent、调用方、组织、输入版本和审核 owner。新业务动作、真实模型或平台调用、实际实例切换与现存任务处置不属于本批。

| 范围 | 原装配进入 ADK 的结果 | 原权限、校验与边界 |
| --- | --- | --- |
| A2 | 采集标题、专用试用的受限与固定两组，普通商品内容、百炼固定预读内容及单次商品描述。原入口按相同条件选择同一业务装配。 | 普通标题/内容保留有界工具与原反馈、原修正次数及采用权限。专用试用按原逐次准入、证据与配额，固定组仍只有一笔模型调用。商品描述的硬限制与无自动修复继续有效。选择脚本的方法先走原 Skill 许可和清单限制，由原已有沙箱调用一次，再校验；脚本不能被模型当作工具要求，不准在现合同中断后重跑。 |
| B | 刊登资料、市场研究、选品、经营诊断。公开查询、Owner 事实及业务审核入口保持原样。 | 每个注册 Agent 独立限定既有只读/计算 ToolRef，原 DomainValidator 验证结构、已观察证据及所绑定版本。市场研究的供应商意图、候选类目与诊断事实仍由原 owner 负责授权与应用。没有新外部写入、调研源、平台或模型用途。 |
| C | 自有商品整理和单图视觉意见。两者复用通用 ADK 调度及原保守结果合同。 | 两者依旧只能调用模型一次，不能用工具循环追问、恢复模型或重试无效输出。整理没有动态工具，继续保留原持久输入；视觉按原配置完成固定预读、原图片绑定与用量核计，只传原已授权单图。结果继续交原 DomainValidator。ImageAgent 生图、素材处理和刊登/调度的业务 workflow 不在切换范围。 |

**合同与注入。** 沿用 ProductAgent 的应用装配，切换阶段曾用清单开关控制接纳，现行 ADK-only 接纳见 §5.5.2。由原 AgentConfig Store 装配一次并注入现有消费者的 Prepare。明确注册的当前 8 个运行合同（标题、商品内容、刊登资料、研究、选品、诊断、商品整理、单图分析）均在原 Prepare 事务读取旧键、完成原模式与业务校验后，对新快照冻结 `eino-adk-v2`。生图与素材单独使用原 Prepare 入口，无 ADK 版本。当前应用缺少某个既有消费者的资格时，仍由该消费者原入口拒绝。A1 冻结的 ADK v1 继续由原版本执行，新请求按当前 ADK v2 合同冻结。旧键及缺字段 JSON/摘要不改写；读取 Guard 仍逐字段比对冻结请求和当前许可。

**框架及状态。** 同一 ADK 执行器根据冻结版本选用稳定的 Agent 名、工具别名及 checkpoint 头，v1 拓扑和读取保持现状。v2 固定预读首先完成装配声明的零到两项原已授权工具；多次预读谓词、History 及审计沿用现有步骤。SDK 原生工具仅注册原 Definition 中本装配允许且未用于固定预读的精确只读/计算引用。模型的 typed Action 只匹配这些内部名字，SDK 调用接受空参数，真实绑定、工具入参、step ID、审计及权限仍由原网关得出。脚本调用只在已有候选与原动作允许运行时发生，复用其原唯一回执与禁止 Resume 规则。可修正候选、明确反馈、单次合同、预算与现有停止行为沿用原步骤，由 SDK 循环或退出。v2 checkpoint 只在原成功 claim 后读取，同一次原 CAS 提交 terminal 状态或暂停与 blob；未知版本/格式、无授权、过期、并发和未决调用按原合同拒绝或回读。仍由原账本判定 UNKNOWN，事件失败不授权重发。

**编排与治理的实现分工。** [ADK 适配器](../../internal/integration/agent/eino/adk.go) 用 Runner 调度执行和恢复，ChatModelAgent 调用原受治理模型并调度原生工具，LoopAgent 按原校验结果继续或退出。适配器把业务 Action 转为原生工具调用或中断，并在 `WithTools` 和生成收到的 SDK 选项中核对同一组注册名称。名称在已冻结 SDK 格式中保持稳定。工具固定接受 `{}`，原网关从可信 Binding 取得真实入参。SDK 消息只作调度之用，原业务 State 生成供应商请求及历史。固定预读、报价、计量、权限、校验、脚本回执和提交仍复用原步骤。自建 Compose Graph 已退出当前源码执行路径。共享步骤载荷保留原字段，保持现有 ADK checkpoint 与大小约束。

**迁移与核验。** 旧冻结快照可能无 Run，且可能依赖旧格式继续原键恢复。新冻结走 ADK；旧 Compose 记录只按 §5.5.2 的历史边界处理。实际部署前核对运行进程和需继续的旧任务。既有 ADK 任务按原版本恢复。每个表项复用当前正常 API、隔离 PostgreSQL 与供应商 fixture 回归，核对实际冻结版本及结果；补最小动态工具/多固定预读/脚本或单次合同回归，复用 A1 已覆盖的 CAS、管控、计量与人工审核证据，针对 v1/v2 兼容和有差异路径单独验证。跨模型卖点合同沿 #1781 的准入证据。

### 5.5.1 自有商品标题 · 固定资料后单次生成（#1795）

**Independent Architecture · IMPLEMENTATION_READY，独立复核绑定 [设计提交 16b066b2](https://github.com/henryxu1008/shuomi-ai-commerce/commit/16b066b2f82d4eca0af8f03b8ceb29b7330c89b3)。** 依据 [用户确认的按需规划方向](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)、[原单次 HTTP 隔离证据](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795#issuecomment-7528408997) 与 [#1781 的现有消费边界](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781#issuecomment-7528346496)。

商品运营人员从自有商品详情确认标题语言和商品版本。按 §5.5.2 的 ADK-only 接纳，对默认人工审核、仅标题、无模板／知识库／技能／脚本的**新请求**，直接准备建议。精确复用原内容入口和审核。项目、Chat、含自由需求、其它字段或模式仍走各自原合同；本切片不处理卖点、自动采用或平台刊登。

- **准备和冻结。** HTTP 继续使用原商品 Binding、版本及来源发布引用、企业/成员实时权限、内容字段与用户确认。原 AgentConfig 在同一 Prepare 事务优先读回原键及验证原指纹。仅当全新快照满足适用条件、该事务确定的执行模式为默认人工审核时，冻结独立的 ADK 固定预读执行版本及一次模型调用上限。复用已有 `Request.RuntimeVersion` 和 JSON 摘要，不新增表、列、执行事实 owner 或指纹字段。旧快照即使尚无 Run，也保持原版本和额度。新快照版本选择只影响新请求；已冻结版本的执行与读取不依赖后续接纳开关。
- **执行。** 按冻结版本调用同一个 Eino v0.9.21 ADK Runner 和现有 `SingleCallReadOnly` 执行方式。原 Gateway 用同一可信 Binding 读取 `product.canonical.inspect` 与 `product.source-evidence.inspect`，两个有限只读操作皆须成功且可审计。可信观察进入原 State；面向模型的动作约束明确要求根据已读资料提出一个标题建议，沿原格式与校验器，禁止再次选工具或凑出未提供的事实。模型提示投影只随新冻结执行策略生效，原已冻结请求保持原输入与引用。通过 Validator 才允许进入原人工审核，人工采用前不改变商品。
- **费用与授权。** 任务没有前一笔模型规划，复用当前该 Run 的原费用与输入限额，唯一收窄项为模型调用次数。沿 AI Capability 的 `Quote/Decide`、完整资料进入后的最终报价、当前权限检查、Resource 原预留/结算及当前 Guard 验证。预算不足时零发送；仅在已确定是任务费用上限时给出对应提示，不替代企业余额或成员额度错误。资料不完整、撤权、无效候选走原拒绝语义。没有额外模型修复或 fallback；已观察无效仍按原用量结算，已发结果不明仍保留原 invocation 和预留。
- **恢复与发布。** 原 Run Store 唯一持有 claim/CAS、原请求和回执；同键同输入只返回原结果，同键异输入按原规则拒绝。新单次版本只提供原键回读，无生成恢复再次发送；已冻结 ADK v1/v2 按各自版本执行；旧 Compose 仅按 §5.5.2 回读与核查，不开始或恢复。升级前核对实际消费进程能识别已冻结 ADK 版本；退役接纳开关不得重新引入。
- **验收。** 复用现有 HTTP/PostgreSQL/供应商替身。核对零规划、两原审计读、一次真实传输边界上的模拟生成、手工审核前版本未变、费用拒绝零发送、同键零重复、旧无 Run 快照及旧 Run 保持原执行、未决调用不重发。用原 UI 错误文案显示已确定的费用限制。真实供应商、实例变更及业务验收另以获准的当前实证核对。

#### 自有商品标题的来源诊断输入（#1795）

**Independent Architecture · IMPLEMENTATION_READY，独立复核绑定设计 blob `fef019bf627cab63bafcad6117624b5fbb9f7853`。** 依据 [35444 同商品实测及离线对照](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795#issuecomment-7529450457)。商品运营人员仍从原详情选择标题语言，在原人工审核中决定采用。新生成把模型无需使用的来源追溯元数据留在审计记录中，减少输入。正式费用改善以现有 Qwen 同商品实测记账为准，当前仅有模型替身和输入字节对照。

- **版本和范围。** 原 AgentConfig 同一 Prepare 事务先读原键，再按第 5.5.1 节的全部原接纳条件为新请求冻结固定预读第二版（`eino-adk-fixed-read-v2`），沿用一次调用和默认人工审核。沿用 §5.5.2 的统一 ADK 接纳；此前 35444 独立标题试用控制已列入退役清单。旧键返回原版、摘要和额度，涵盖尚无 Run 的 v1 快照。项目、卖点、自由需求、其他模式和带附加资料的请求继续各自原路径。无新表、列、编排器、平台资格或供应商特例。
- **模型输入。** 仅在 v2 中，沿原 Eino v0.9.21 Runner 和 `SingleCallReadOnly`。两项原工具仍先成功完成并保留完整原审计。原商品观察及可引用来源原样进入模型。对第二项来源观察核对已记审计、已执行的精确工具及其 `requested_reference` 与被冻结的商品、版本和发布标识一致；按同一类型化投影派生公开诊断（告警、缺失字段、诊断是否完整）。已采用标题后，顶层来源发布可以指向更早的原发布；绑定校验始终读取 `requested_reference`。无权限、无审计、损坏、错绑定或无法完整投影直接停止，沿原发前失败路径。来源历史、哈希、追溯标识仍由原状态和审计读取。保持原标题语言、响应结构、来源校验和人工审核，输出不新增语义判定机制。
- **治理及回退。** 建 Run 前沿用原空输入最低费用检查。两项审计完成后，在原受治理模型的单一输入投影中生成最终报价与发送内容，同一冻结版本用于 Quote/Decide 和 wire，沿用授权、费用上限、账本、幂等键、CAS、原未决调用及所有者。v1 模型仍收到原输入。两种版本复用同一个固定预读执行器、审计和既有结果读取入口；两种版本均不从反馈续发，也不追加修复调用。停止接纳后，兼容版本仍处理原键和待审核。仅当已停止新版本写入、核对无 v2 快照（含未建 Run）及 Run 后，才可回退到不认识 v2 的二进制。
- **验证。** 用原 HTTP、专用 PostgreSQL 和供应商替身核对：v1 原模型请求、v2 留下诊断且不发历史链、两项审计、语言、合法来源、一次生成和人工待审；覆盖初始发布和经人工采用的发布，商品、商品版本、发布标识错绑、缺失审计和超预算时零发送，已有诊断保留其不完整标志；同键同输入、异输入、旧快照无 Run、禁止续发和其它模式回归。复用 #1781 的计量结果及 #1783 的事实 owner；本次未修改这些公共合同。候选合入与部署各沿明确范围。真实费用与标题质量使用同一个合成商品和市场语言，一次另获授权的试跑，保留实际 Token、账本花费和待审结果。

### 5.5.2 Product Agent 只执行 ADK（#1795）

**Independent Architecture · IMPLEMENTATION_READY。** 独立复核签收设计 `671b47954819b9d2a74a007c3fa8c85e79a94adc`。用户确认全量迁移并撤销旧执行兼容。运营人员通过原八类已获准入口提交、查询和审核。[35444 切换与历史回读](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795#issuecomment-7543808771)与[删除自建 Compose 的隔离试验](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795#issuecomment-7543986130)提供现行证据。现有 ADK 运行版本继续使用各自已冻结的识别名、checkpoint 和输入合同。

- **配置、装配、作用域。** 移除 `productAgent.unifiedTextAgentADK`、`projectContentADK` 及对应的 BFF / AgentConfig 接纳标志。已启用 ProductAgent 的部署在原 AgentConfig Prepare 为当前八类合法新请求冻结 ADK v2，原直接标题条件仍选择固定预读 ADK v2。未注册的执行版本拒绝冻结。资格、组织、身份、权限、审核和预算均由原 owner 验证，其他生图和 Temporal 工作流继续原入口。实际升级前按目标实例核对并严格预检清单。清单移除上述两个旧开关，35444 的保留版本还须移除本地试用字段 `productAgent.directOwnTitleADK`。严格清单拒绝退役字段；继续按既有模块配置装配。
- **执行与历史。** 删除自建 Compose Graph 的组装、执行与回退。在创建工作台任务之前，原 Prepare 按原键、作用域、成员和指纹核对快照；有效 ADK 快照按原版本返回。Compose 快照若被要求准备或执行，拒绝推进，Run 层也在 Claim 前拒绝空运行版本。旧快照和结果原地保存，原 GET、人工审核和已发生调用核查按既有权限与事实回复；旧 Compose 不提供开始或继续入口。市场研究、选品和经营诊断由原结果投影标明能否继续；包含这些接口的后端和工作台使用同一候选配对发布。原已过期 Running 的保护性停止仍由同一 owner 按原 CAS 完成，该动作无模型派发。实际升级前核对可继续的旧任务与在途调用。不转换 checkpoint、重新申请预算或重发调用。保留 ADK 使用的 Eino 原生中断接口与既有共享载荷判界。
- **故障与验证。** 同键异输入继续按原指纹冲突，原 CAS 保留，已派发 UNKNOWN 从原 Run 和账本读取。估算卖点保留受管理项目、成员、预读、预算与审批门槛；快照已存在但尚未建任务时，ADK 原键沿当前合同继续确认。验证覆盖八类正常入口、旧 Compose 拒绝、ADK 冻结重用、旧结果只读与零额外派发。公网发布、实例清单修改、付费调用及预留处置另循授权。

**后续复用与清理边界。** 不得以状态标记、SDK `compose.StatefulInterrupt` / `GetInterruptState` 或共享载荷的残留为由重建旧编排器，也不机械删除 SDK 所需接口。清理共享步骤状态前核对现行 ADK checkpoint、大小约束与实际消费者，只移除确证无用的重复逻辑。原生能力验收以真实执行链及受治理输入为依据，而不是注册 middleware 或改变 SDK 消息即视为完成；与 #1783 共用上下文证据，保留报价、发送、权限、业务事实与原账本一致性。普通确定性服务和 Temporal 持久工作流无需迁入 ADK，不为形式上的编排增加模型调用。

### 5.6 实施与验收

A1 首先以实际项目商品步骤 HTTP/应用装配，使用隔离 PostgreSQL、原 IAM/AgentConfig、Store、Resource 和 Review 接口及供应商 fixture。用典型有效标题和两种卖点条数验证默认人工审核模式的一次预读/一次合规生成；另验证合法来源补读、暂停/原反馈、无结果与 UNKNOWN。原已批准的其他模式验证仍走原路径，权限与采用行为保持原样。#1781/#1798 的受管配置证据用于其已经验证的用途；卖点条数和来源的通用合同收敛继续归 #1781。之后 A2/B/C 按实际能力逐批完成。

| 验证维度 | 必须给出的证据 |
| --- | --- |
| 原生执行 | 正常入口实际进入 ADK；原生生成循环/事件负责通用执行，旧 Compose 不作为 A1 内部执行器；无非必要模型调用 |
| 业务结果 | 标题/卖点 1、2 条等当前合法合同；准确来源、语言、字段、结构与实际 pending Review；人工采用前无事实写入；对照原结果，不把测试样本固化成一般限制 |
| 模型可替换 | 复用 #1781 的受管配置及同合同两模型验收，配置化新增兼容型号不改业务 Agent；不支持用途、撤权、额度不足在发送前拒绝 |
| 安全与计费 | 同键/异载荷、并发 claim、一次真实 fixture send、no-send、known-invalid、UNKNOWN 保留/恢复、原预算与 Resource 实际隔离账本、不二次派发；原用户/企业/项目/商品版本/Skill 权限 |
| Checkpoint | SDK fixed-tag 测试 + 原 PG/CAS 集成；中断保存、ACK 丢失、超限/取消、并发 Resume、过期/撤权、项目停止 fence、旧格式/旧键回读，全部按原合同。仅跑 SDK 单测不视为通过 |
| 动态工具/其他消费者 | 按批覆盖准确工具选择、审计、native loop、DomainValidator、脚本/视觉约束及原人工流程；保留固定比较路径，不扩大业务功能 |
| 收敛与退役 | 当前消费者清单逐项证明原生 ADK，列出替换的旧通用编排与保留 owner；旧冻结/未决任务和历史读回可验证；没有长期双通用 Runtime |

复用既有 #47/#132、#1781、#1795 POC 和原集成测试证据。真实模型质量/费用、实际实例和用户验收另列；缺证据为 NOT_RUN/UNKNOWN，不预签。独立架构复核已解除 A1 的来源补读和人工审核模式两个开工阻塞。上表的正常项目入口、账本和审核组合仍须在实施后验证。禁止无授权真实付费、部署、库变更、合并或关闭 Issue。独立图片/Shopify 工作不等待本迁移。


### 5.7 历史选型记录（仅追溯，不再决定目标）

原 Go 优先候选、Google ADK Go 对照及 fake 验证安排见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L397-L409)。现行目标为 Eino ADK v0.9.21；不再以历史比较或短期 PoC 结果重新选择框架。领域合同保持框架无关，原 checkpoint/权限/费用及幂等不由 SDK 默认实现证明。

## 6. 实施顺序与解锁条件

原 #131/#132、#130/#134 及 C1/C2/C3 分批实施顺序、缺口和历史开工/解锁条件见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L411-L434)。它们不是当前待办列表，#134 工程关闭与 #132 产品试点/评测分别判断。当前实际执行顺序查 [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)、[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) 及对应业务 Issue；不恢复已替代的独立 propose Tool、旧单供应商入口或重复平台。新增资金规则、provider 行为或产品范围须沿原准入。

## 7. 验证与交付

TDD 使用现有测试工具，不另建 runner/人工验收 session 平台。

- #131：fake model + fake tools 完整走一遍读取/动态选择/提案/拒绝/两次修复/人工审核；
  每个预算维度单独耗尽，断言耗尽后零新增调用；未知用量与不同币种拒绝后续 dispatch。
- 权限/绑定：跨组织、撤权、修改 product/version、write 工具、重复 call、并发 resume、
  checkpoint/定义/策略冲突均不能继续；审计失败保留原状态，不能覆盖 Result。
- 恢复：真实接线增量再验证 start/restart/CAS 与模型已 dispatch 后丢响应；同一次付费
  调用至多由原调用 owner 判定/恢复，不以单元替身通过冒充持久执行保证。
- Product：坏字段/不存在证据/patch 变化重验失败、不重调模型的纯验证；readiness 不当
  patch validator；人工审核仍必须 accept/edit/revalidate/显式 Apply。
- 产品交接：当前入口、启动步骤、实际保存方式、可用/未开放功能；保留 #132 对照指标。

当前文档不附执行 PASS。fake 验证、真实 PG、真实 IAM/provider、UI 试用、产品验收分别
记录在 PR，缺少实际执行保留 NOT_RUN。独立 Reviewer 检查真实差异，最终用户验收仍由
用户或其指定验证者完成；作者不得因代码评审或 CI 绿色自行宣布可上线。

Legacy decision: RETIRE（设计约束，不在本文件中删除代码）。
Reusable behavior: 当前 Catalog/Source/Asset/review/proposal 与 #133 的合格合同。
Current owner: 各原领域 owner；Agent 仅推理运行状态。
Cutover/deletion condition: 新消费者从开始即不依赖旧 Task/tenantbridge；无双协议或旧数据迁移。


## 8. 当前最小接口与复现

**原 Compose 冻结合同及共用接口。** 2026-09 原实现与复现命令见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L459-L493)；当前执行适配及版本接纳以 §5 为准。以下保留共用接口、原 Store 与原请求恢复义务。原调用和旧版本不得因新 ADK 或新模型配置而重新解释、自动重发或改写历史。

消费者通过 `einoruntime.New(Config)` 注入原 Definition、工具、Authorizer、GovernedModel、ToolGateway、Validator、Store，调用 Start；Resume 使用同一 Request、准确 revision 及至多 8 KiB 的不可信反馈，不改变冻结绑定或代表人工批准。真实 OTel TraceID 沿当前上下文，不伪造；调用引用绑定 run/step。Store 原子 claim/CAS；原受治理计量、未准入 metered Tool 拒绝与 C1 直接返回 typed Candidate 的规则保持，不能制造未发生的 ToolRef/审计。具体旧 ModelCalls、预算及证据约束见原固定合同；新调用按原用途配置。

```text
go test -race ./internal/agent ./internal/integration/agent/eino -count=1
```

原 fake 验证与 §8.2 隔离 PG 证据不代表真实 IAM/provider 或产品验收；不将测试替身作为生产配置。

### 8.1 当前领域消费者接口

`reviewproposal.ValidateCandidate(ctx, authorizedRequest, candidate)` 复用原提案规则，
重新检查字段、来源证据与当前冻结策略，返回 Proposal/Validation；无 generator、写入或
模型调用。原 `Propose` 也调用同一入口，避免建立第二份规则。

`review.Service.CreateFromCandidate(ctx, idempotencyKey, CandidateInput)` 接收 exact
Product key/version、publication、`title-review-v1` 与候选。它重新读取当前授权范围内的
Catalog/SRC-1 并纯校验，再使用既有 Review UoW 保存 pending。完整候选进入幂等
fingerprint，同键不同候选冲突；来源绑定、policy 或 evidence 不符不写入。不接受上游
valid 标记，不调用旧生成器，不自动 accept/Apply。HTTP 消费者见 §8.5。

必要的领域回归为 `go test -race ./internal/product/review/proposal ./internal/product/review -count=1`。
使用现有 `ISSUE382_TEST_DSN` 的隔离 PostgreSQL fixture，可以执行
`go test -race ./internal/app/httpapi -run '^TestProductAgentReview|^TestProductReview' -count=1`。
前者不证明真实数据库，后者须提供任务专用数据库且不得把缺 DSN 的 SKIP 报为 PASS。

### 8.2 单一持久运行 owner

`agentpersistence.InstallSchema(db)` 是显式空安装入口，创建 `product_agent_runs` 和仅存安全调用摘要的 `product_agent_tool_calls`；
`New(db)` 不执行自动 schema 变更。控制字段与包含 opaque checkpoint 的完整 Record
作为一行提交，数据库与编码层均限制 2 MiB，不引入第二个 checkpoint 数据源。

Start 用 `(org, actor, context kind/ID, key)` 唯一约束只授予一个执行者；相同请求读取已有
运行，不同 fingerprint/Request 冲突。Resume 仅接受 INTERRUPTED 的准确 revision，
持有行锁并 CAS 切换为 Running，保留原预算、deadline 和 checkpoint；Commit 同样 CAS
保存完整结果并递增 revision。RUNNING、终态、提交失败或响应丢失均不自动再执行模型。
Store 不是授权来源，调用方仍须先执行运行合同中的 fresh 授权。

使用任务专用 `ISSUE382_TEST_DSN`：

```text
go test -race ./internal/integration/persistence/agent -count=1
go test -race ./internal/integration/agent/eino -run '^TestPostgresRuntime' -count=1
```

验证包括并发 Start/Resume 单一执行权、错误绑定/过期 revision、取消/超大 checkpoint
不产生部分写入，以及新 Store/数据库连接下实际 Eino checkpoint 恢复和未决模型不重发。
这证明持久适配与运行合同组合，不声称实际进程崩溃演练或真实 provider 恢复验收。


### 8.3 GRSAI 文本传输与开放前义务

原 GRSAI 首个冻结传输的 SDK、route、128/256 KiB wire 限制、64 KiB Action、`stream:false`、重放防护、完整 usage 及开放前义务详见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L535-L554)。其准确冻结版本仍适用原约束；不得把 GRSAI、旧 SDK 或原窗口/价格写成新模型的通用要求。现行协议与资格沿 [Eino 准入](domains/ai/eino-model-admission.md)、[企业共享模型](enterprise-shared-model-configuration.md) 与实际用途合同；不绕过有界传输、不将缺失 usage 当零、不因凭据存在自动开放。

### 8.4 首个文本调用组合边界

原 GRSAI gemini-2.5-flash 的窗口/参考价格及前置全窗口预留是原冻结首片，见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L558-L566)。现行参考估算、平台扣点与自有渠道用量按各自后续批准合同。下列原证据投影、唯一派发及恢复边界保持；具体限额与计量按准确冻结版本，不将原八次模型调用或 128 KiB wire 数值推广至其他用途。

工具的原始授权输出继续完整保留在受限的持久 History。标题消费者为模型输入生成
`title-evidence-v1` 视图：单次证据按 JSON 字符串转义后的 6 KiB 预算保留完整字段，
优先当前绑定、来源 ID、标题、品牌及相关商品事实。超限字段整体省略，不截断字符串或
把省略解释成缺失；`omitted_fields` 明示未知，`original_sha256` 绑定完整原结果。
小输出原样进入 prompt；该视图不改变共享 Tool 合同、审计、事实 owner 或确定性校验。
当前最多八次模型调用的证据、反馈和元数据仍需通过 128 KiB 最终 wire 上限；事实不足
时只能保留不确定性/中断，不允许以模型补造。前端沿相同结果结构和 128 KiB 整体响应
上限读取，不能另设更小的数组/字符串门槛把后端已接纳的候选变成未知结果。

现有 AI invocation ledger 增加单次原子 dispatch claim：只有唯一插入成功者可继续，
事务/响应未知不授予执行权。随后从现有 Commercial owner 预留额度，成功后才发送一次
文本请求。预留失败记录明确未发送的终态；终态记录失败保持未决，禁止重试 provider。
调用成功/结构化输出错误均只按完整 provider usage 交给既有结算 owner；输出错误使用
现有 usage_observed_failed 的 Product Agent 专用 operation 白名单，不扩展其它失败计费。
未知 usage/结果/账本错误保留原预留并停止；不创建重试器、补偿平台或第二账本。

该组合复用当前 Organization credential resolver 和运行前/每步 fresh 授权，报价不接受
浏览器或模型提交的组织、route、价格或预算。Agent 结果只进入现有 CreateFromCandidate
重新读取/校验并保存 pending，人工 accept/edit/Apply 仍由原 Review owner 控制。

### 8.5 采集详情到人工审核的运行入口

原采集标题开关、allowlist、GRSAI `AdmittedRoute`/`BoundEvidence` 为原接纳合同，详见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/product-agent-runtime-contract.md#L590-L594)；现行版本选择及资格按 §5 与相应模型合同。不得以全局密钥、任意 route 或未授权额度兜底。

已发布 1688 采集详情的四个端点为 `POST .../{operation}/product-agent/runs`、
`GET .../{operation}/product-agent/runs/{requestKey}`、`POST .../{requestKey}/resume`、
`POST .../{requestKey}/review`。前缀为 `/api/v1/workbench/sourcing/1688/acquisitions`。
Start body 必须显式选择 `targetPlatform`（`shein`、`temu` 或 `amazon`），仅用于当前
精确素材库存范围，不声明平台发布规则已评估。缺失或未知平台拒绝；同 key 改平台冲突。
GET/Resume/Review 从持久运行恢复原平台，不允许在续跑时覆盖。其它请求只接受空 body
或准确 revision/feedback，产品版本、来源发布、工具参数、预算、
模型和组织身份均从服务器的当前 owner 取得。每次访问、步骤与实际模型发送前重新确认
当前成员权限；浏览器和模型不能设置这些边界。

Review 提交再次确定性校验，并返回既有 proposal ID。原 Review GET、人工 decision 和
Apply 端点复用原 owner/权限；仅挂载四个当前审核路由，旧生成 POST 已退休。页面在
采集详情内显示建议、证据、置信度、未解决项和调用摘要，通过原人工审核页面继续。
请求编号保留在 URL；刷新后明确读取原运行，未知结果不自动重新调用模型。

运行池、HTTP/BFF 有界等待、启停和用户操作见
[Product Agent 试用交接](../operations/product-agent-trial.md)。隔离组合测试使用真实
PostgreSQL owner、真实 Eino/SDK 和隔离模型响应，不能替代真实 GRSAI 或 #47 对照评测。
