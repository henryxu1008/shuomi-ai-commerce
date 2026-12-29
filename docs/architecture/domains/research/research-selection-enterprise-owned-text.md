# Research／Selection：企业自有文本受限接线

- Design ID：`RESEARCH-SELECTION-OWNED-TEXT-37544-v1.0`。
- Design Basis：**Independent Architecture**。
- 当前稿状态：原 R1 及后续严格输出裁定均只覆盖本地实施与合成隔离验证；本次对齐稿仍是 Draft，尚未独立复核，不扩展原授权。
- 授权设计者：Henry 指定的原产品／架构顾问。
- 适用组合：37544 原单企业受限组合；新入口默认关闭。
- 原源码核定基线：[`44398b3b655cfe480a168543ac40189295d566a5`](https://github.com/henryxu1008/shuomi-ai-commerce/tree/44398b3b655cfe480a168543ac40189295d566a5)。本地实施依据为未公开的 `59407dbd0f2e70217f21f751fe28d2814684b253`；本设计不发布该提交或其应用差异。
- 评审来源：Henry 在本线程转述原独立评审者 `install_review` 的 R1 回执；评审对象是本 Design ID 的上一版会话原文及本地 `59407dbd` 实际源码，不是本次登记后生成的文档提交。回执无公开链接。准确登记 commit／blob、设计 PR 和执行 Issue 互引记录在该 PR／Issue。

> **2026-12-16 对齐说明。** 按现行逐用途选模修订 §3.3，并在 §3.4 记录已裁定的研究／选品严格输出及版本边界。§8 保留原 R1 的历史证据；它不代表已评审本次改动。#2078 本地合成验收与现场可用分开，应用代码不随本稿发布。

> [#2547 的当前决定](../ai/platform-model-channels.md#按业务继承规划文字技能与决策模型2547) 替代本稿中只允许固定自有 Mini 的范围。原两阶段的业务输入、证据、确认、权限、预算与恢复约束继续适用。

## 1. 产品决定、范围与交付结果

Henry 已确认按顺序推进：既有自有商品的 2–5 件无模型事实比较；真实 Amazon 采集环境准备但保持执行关闭并先模拟；企业自有模型的研究和选品接入；独立评审及隔离验证通过后，分别开展另行授权的真实采集和 AI 试用。本设计仅承接第三项。

Henry 对本稿最新授权为：“允许登记设计和 Issue，应用改动先留本地，仅做隔离验证”。本次仓库写入只包含独立设计文档、必要阅读索引、设计草稿 PR 与唯一执行 Issue。设计 PR 不合并；应用提交、凭据和业务资料不对外发布。不访问实例，不改现场配置，不调用业务模型或平台，不预留、不扣费，不授予真实来源、模型、店铺、合并或部署权限。

本地 Research／Selection prepare、execution、`governed_text.go` 与领域实现和上述公开基线一致，来源为用户已核实的补证；本地额外的 `ContentImageConfigurationOnly` 及企业图片依赖按该补证纳入本设计。R1 回执说明 Reviewer 已直接核对本地源码；设计登记者没有据此声称自己访问了实例或本地未公开源码。

### Product Outcome / Scope

在准确的单企业受限组合中，让两个已有消费者通过企业现有官方 OpenAI 文本连接，完成合成隔离的准备、明确开始、原运行、建议展示和按原键恢复：

| 消费者 | 输入与结果 | 保留范围 |
| --- | --- | --- |
| `product.selection.agent` | 当前有权的 2–5 件已保存商品，输出事实比较及有引用的建议 | 原 Collection／Catalog 和 `product.selection.inspect`；不写商品、不采用、不刊登 |
| `product.research.agent` | 原研究项目中准确选中的 2–5 件合法来源及观察，输出市场证据分析建议 | 原 Project／Research／Sources 核验；人工 review／decide 独立 |

两者仍是不同消费者。独立选品比较保存的商品事实；Research 还绑定项目、候选、选定观察及来源证据。不得用文案 profile 或给旧 prompt 拼研究 JSON 替代新用途资格。

### Out of Scope

真实供应商／模型调用、新凭据、新供应商、兼容渠道新用途、视觉输入、自主发现商品、采集执行、Research 来源扩展、供应商审核、经营评估新消费者、商品修改、图片生成及 Shopify 写入。平台新调用／计费开放不在本片；已有平台记录按其冻结合同保全和回查。

第 1 项无模型事实 UI 沿 [#2076](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2076)／[PR #2077](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2077) 与原 [#680](https://github.com/henryxu1008/shuomi-ai-commerce/issues/680) 独立交付，不等待本片，也不借其入口扩大 AI 目录或权限。基础安装仍归 [#2069](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2069)／[设计 PR #2070](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2070)／[实施 PR #2071](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2071)，不混入模型接线，不重做安装 R1。Chat 新品 [#2074](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2074)／[PR #2075](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2075) 独立，不修改。

## 2. Design Basis 与现有缺口

沿 [AGENTS](../../../../AGENTS.md)、[Issue 驱动开发 §3.1](../../../engineering/issue-driven-development.md#31-派工前设计准入)、[目标架构](../../project-target-architecture.md) 与 [事实边界](../../project-boundaries.md)。本片新增受限组合的模型用途准入，并补一处准备恢复合同，因此使用独立增量设计；不重新设计研究、选品、共享模型或计费体系。

原 owner 合同：

- [选品对比](product-selection-comparison-agent.md)：原 Selection definition、准确引用、事实比较、显式开始和建议。
- [Research 最小领域](market-research-selection.md)及[研究证据分析](market-research-evidence-analysis-v1.md)：项目、来源、观察、建议、人工决定与恢复。
- [企业自有渠道只记录用量](../ai/enterprise-owned-model-usage.md)：厂商费用归企业、无点数账务、真实用量及 UNKNOWN。
- [业务用途选模](../ai/platform-model-channels.md#业务用途选模)与[企业共享模型配置](../../enterprise-shared-model-configuration.md)：企业类别默认、已有的逐用途指定、准确资格、凭据与用途。
- [原 Agent Runtime](../../product-agent-runtime-contract.md)：复用现行 Eino ADK、Run／Guard／checkpoint，不引入新 Runner 或 Compose fallback。

本稿只补以下接缝，原合同中的来源、业务权限、版本、人工决定、运行及冻结安全规则继续适用：

以下四项记录原基线缺口，不代表当前主线仍缺少全部能力。

1. **受限装配。** 原基线 `ContentOnly` 校验拒绝 Research／Selection 静态策略；配置目录受 content-only 限制。本地企业图片依赖 `ContentImageConfigurationOnly`，不能通过删除这两个守卫整体开放功能。见[配置校验](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/runtime/currentapplication/product_agent.go#L155-L230)和[应用守卫](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/product_agent_application.go#L167-L175)。
2. **官方企业文本用途。** 现有 Mini 用途列表没有 Research／Selection；managed binding 必须给每个开放 scope 找到准确 bounded Mini anchor。不能以企业连接能生成文案推定新用途合格。见[用途白名单](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/aicapability/einomodel/route.go#L416-L463)和[模板构造](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/aicapability/routeconfig/managed_definitions.go#L49-L85)。
3. **prepare 金额投影。** 两消费者在原准备持久化后无条件调用 `MaximumCost()`。合法 usage_only 没有费率和币种，因此可能准备已存在但 HTTP 响应失败，不能清键重来。见[Selection](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/product_selection_routes.go#L145-L153)、[Research](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/market_research_analysis_routes.go#L235-L240)和[原准备事务](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/persistence/agentconfig/snapshot.go#L341-L449)。
4. **底层可复用。** Snapshot 已冻结执行 profile，Run 已有 UsageOnly 技术预算分支，Invocation 已承认 Research／Selection 的企业自付文本身份；不需重建执行器、用量账本或准备状态表。见[预算](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/agent/budget.go#L43-L94)和[Invocation](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/aicapability/store/gorm_invocation_recorder.go#L560-L626)。

## 3. 最小受限组合与用途资格

### 3.1 服务端单企业准入

[#2494](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2494) 仅按[多企业共用工作台](../workbench/organization-agent-configuration.md#12-多企业共用工作台时的准入)的准入结论替代本文单企业部署数量限制。多企业共用时，仍需明确开启原受限组合，每家都须各有准确的调研和选品两份用途策略，全部与原企业名单一一对应。缺少、错配或越界即拒绝装配。各自企业的启用、来源授权、官方自有文本连接、资格、用量、冻结与恢复继续执行本节及后续条款。正式环境的单企业试用范围不变。

在原配置 owner 增加一项默认关闭的明确受限组合准入；具体字段名沿原命名，业务含义固定：

- 只允许现有唯一获准企业，范围与 Product Agent／AIWorkbench 一致。
- 保留 `ContentOnly`、本地 `ContentImageConfigurationOnly` 及企业图片原依赖。
- 仅额外允许原 Research、Selection 两个 definition／operation；其他策略仍受原限制，不能放开诊断、资料、视觉、商品整理或自主任务。
- 目录、直接调用、Configure、Prepare、Start、Resume 的新派发服从同一准入；不能只隐藏菜单。
- AgentConfig 仍分别管理两个智能体的启用、配置和模式；组合开关不自动激活。
- 关闭新准入停止新增准备和派发；原键准备、Run 历史仍按当前身份及全部来源授权回读；无模型事实比较不依赖该开关。

保留 Product Agent 的 content-only 构建路径，不为这两个消费者构建完整 Product Agent。Research／Selection 已在原应用装配中分别构造，并复用 parent 的配置、Run Store、授权器与执行资源。见[Selection 构造](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/product_selection_application.go#L40-L96)、[Research 构造](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/market_research_application.go#L43-L99)。

### 3.2 只补官方企业自付的准确两个用途

新增用途校验必须是窄分支：`OpenAIMiniTextAdapterPolicy`、`BillingMode=usage_only`、`product.research.decision` 或 `product.selection.decision`，并保持各自原 prompt、输出 schema、Agent／context 身份、准确型号、官方 endpoint、用量映射、纯文本协议和技术上限。

不得直接在现有官方／compatible 共用的 OR 列表末尾增加两用途，从而同时扩大兼容渠道或平台计费。每个新用途沿原 manifest／目录提供有界用途模板与可追溯版本；模板只声明输入、输出及上限，不取代当前数据库模型选择，不借文案 prompt/schema 冒充研究资格。

静态元数据校验与应用构建校验同步按模式处理：只有本片两个准确 usage_only 用途按原 shape、技术上限和用途身份校验，不调用金额计算，不要求自付 profile 币种等于通用 Limits 币种。其他用途及原平台模式保留既有检查。不得伪造正费率、参考价或汇率。

使用原固定 `QuoteText` 分支；本片不设置新动态 Mini allocation、不扩动态预算用途、不改走另一个模型协议绕过守卫；§3.4 只在原 adapter 内增加两用途的有版本映射。

### 3.3 跟随企业默认与逐用途资格

按 [#2095](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2095) 的[现行选模规则](../ai/platform-model-channels.md#业务用途选模)：研究、选品首次试点都跟随企业文本类别默认，但不是全系统只能共用一个模型。若已有有效的逐用途设置，沿现有 owner 解析；不强制恢复其他用途的已指定模型，不新增模型设置页、存储或第二套选模优先级。

- 复用 `CurrentTextPolicies` 与原用途 resolver：按企业和准确 operation 读取最终有效选择，核对该用途的官方协议、企业自付、绑定与连接归属、冻结 profile。仅模型名相同、客户端指定路由或 billingMode 均不构成授权。
- 类别默认仍遵守原类别资格规则；不能把默认选项的资格放宽，也不能把一个用途的准入套给另一个。服务端只在原业务装配开启且对应资格有效时允许新派发。某用途失效不改写其他用途的配置；仍合格的 Chat／文案继续使用各自有效配置，不回落到静态策略、文案通道或另一个供应商。
- 保留 §3.1 的单企业、默认关闭和分别启用约束。对于已提交的历史，按冻结事实与现有读取权限处理；未发请求的当前配置／冻结版本不匹配时拒绝，不放宽摘要检查。

### 3.4 两个用途的严格输出与版本边界

此前只要求供应商返回 JSON 对象：复测能解析 JSON，但实际 Action 解码仍失败，未生成建议。严格输出是另一项已裁定的增量，只在官方企业自付 Research／Selection 的原 Eino adapter 内生效，不改变业务 Action 结构或普通 Chat／文案的映射。

- 使用各用途独立的严格 JSON Schema。供应商外壳只有 `action`，校验后解包为原 Action。第一阶段只允许原工具动作或中止；同一 Run 的获准工具回执经校验后，才允许输出建议或中止。不能仅凭对话轮次或模型声明跨阶段；错误阶段、额外字段、其他用途 payload 或无权限的候选／引用必须拒绝。待核实项为必填数组，可为空；无推荐沿原领域语义，不伪造 ID 或把失败变成成功。
- 冻结新的 `AdapterPolicyVersion`；不因为供应商外壳变化抬升未变的业务 `OutputSchemaVersion`。旧未发送准备若版本不匹配，拒绝旧准备并要求用户走原准备流程，不自动迁移或发送。已发送、终态及 UNKNOWN 回执按原冻结版本回读、不重发；保持原次数上限，不用宽松解码、额外格式修复调用或更换供应商兜底。
- 输出合法只说明可交给业务校验和人工审阅；证据、权限、来源和使用量仍由原 owner 核验。

## 4. Owner、调用路径与持久化

| 事实／职责 | 唯一 owner 与接线 |
| --- | --- |
| 商品、版本、publication、成员归属 | 原 Collection／Catalog／Source，由现有 Service／Query port 读取 |
| 项目、候选、观察选择、人工决定 | 原 Project Center／Research；不复制来源事实或运行结果 |
| 模型选择、企业连接、用途资格 | 原共享模型配置／routeconfig／credential owner |
| 启用、模式、准备和冻结 profile | 原 AgentConfig Store／Guard |
| Run、工具观察、建议、停止和恢复 | 原 Agent／Eino ADK／Run Store |
| 原始调用、可信用量和 UNKNOWN | 原 Invocation owner |
| HTTP／BFF／页面 | 原消费者投影，不建立第二结果或恢复事实 |

contract → implementation → injection → consumer：上述原领域读取端口 → 两个原 Inspector／AgentTextModel → currentapplication 原 ProductAgent 依赖及唯一 ProductAgentDB → 原 Research／Selection HTTP、BFF、页面。用途和金额投影的窄改动在原所属层完成，不把业务规则搬进新的协调器。

继续使用唯一 ProductAgentDB 及原受限角色；Selection 准备读取来自原 `agent_configuration.start_snapshots`。依据已核结构，预计无新增表、列、角色或跨库事务。实现隔离验证应证明原结构及授权足够，不把这一设计判断写成现场 schema 已验证，也不要求先改现场库才能动笔。

Snapshot 继续冻结原请求／模式／profile／绑定并保留原 fingerprint。Research 完整冻结 payload 仍受 **8192 字节**上限，不能塞入完整披露、截断身份或扩共享限制。实际观察与建议继续在原 Run 保存。原事务锁、Claim、CAS 和唯一身份继续仲裁。

若实施证据证明必须新增持久化事实或改变 owner，向授权设计者报告准确缺口，只暂停受影响路径；不能临时加表、迁移或自动安装。

Legacy decision：**N/A**。消费现行 owner；不做迁移、回填、旧包装、fallback、双读双写或第二事实源。现有有效记录按其原冻结身份和合同保全，不因当前选择企业自有渠道而重标历史。

## 5. usage_only、技术限制与显示

企业直接承担厂商费用；硕米只记录可信用量与调用状态。自有路径不调用商业 reserve／charge／release，不预留、扣减、释放、退款或补扣 AI 点数，不依赖点数余额、成员点数余量、参考价或汇率。业务权限、用途资格、独立非点数配额、输入大小、tokens、调用次数、步骤、时限和并发继续生效。

通用 `Limits.Valid()` 的正金额及币种外形和原指纹保留，不全局改零；真正的企业自付 Quote／Invocation 沿原 UsageOnly 分支。通用 Limits 中未应用的金额不能展示成厂商报价或实际费用。技术 `agent.Usage.Reserve` 是 Run 内计数，不是商业资源预留。

两个消费者共享 parent 原 `BoundedAdmission`，不各建一份限流器；继续按企业与连接限制并发，避免扩成同一账号两份额度。见[原 admission](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/aicapability/einomodel/admission.go#L12-L59)。

prepare／Run DTO、BFF schema 和页面三层都从原冻结 Snapshot／Invocation profile 取 billingMode，不从当前配置、金额为零或有无商业预留推断：

| 情况 | 投影语义 |
| --- | --- |
| 企业自付准备 | 企业自有、不消耗硕米 AI 点数，展示原技术用量上限 |
| 金额、币种、参考价、点数估价 | 不适用；不是厂商免费、虚构零价或零金额账单 |
| 可信用量 | 展示已确认的原用量 |
| 明确未发送 | 未发送；不冒认发生供应商用量 |
| 回复／用量不明 | 用量待核实，不显示零或已预留点数 |
| 原平台历史 | 依该记录冻结合同读取，不被当前模型重解释 |

业务输出无效但可信用量存在，仍登记一次。只有可信协议明确为零才显示零；两调用仅一项用量已知时，不把另一项未知作零合计。无新增用量账本、点数事件或人工补录流程。

## 6. 准备、执行、权限与恢复

### 6.1 Research 复用；Selection 增加原快照窄读取

Research 保留现有原键优先 prepare、准备 GET、原 8192 字节上限和原只读方法。Selection 拟新增以下用途固定的接缝（本设计描述待实现能力）：

```text
GET /api/v1/workbench/product-selection/contexts/:context_id/preparations/:request_key
```

在原 AgentConfig Store 增加 `LoadSelectionPreparationByKey`，对齐[已有 Research receipt](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/persistence/agentconfig/research_receipt.go)及[snapshotView](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/persistence/agentconfig/snapshot.go#L105-L146)，不新增表、ID、状态机或恢复服务。

- 固定 Selection agent／context kind，绑定当前核实的 organization、actor、member、context 和原 request key。
- 验证 snapshot 行／payload／摘要／身份；披露前对全部原候选执行既有历史授权。
- 保留 AgentUse、LocalAgentWrite、CollectionRead 等原入口权限，不因 GET 或不扣点放宽。
- 返回原冻结公共输入与 prepared 投影，不返回凭据或内部模型上下文。浏览器核对原候选引用、goal、模式预期及请求身份，不能把 snapshotRef 与另一组当前选择混用，不用 JS JSON.stringify 重算 Go 摘要。
- 该 GET 不调用 Prepare、Run Claim、Invocation 或模型。

### 6.2 Selection prepare 先查原键

验证公共输入及当前身份后，先按原 namespace 查快照。存在时比较原规范化意图并授权读取，返回原冻结准备；不存在时才进入当前来源、profile 和原 Prepare。相同原键不同输入冲突，原事务继续仲裁。参考[Research prior-first prepare](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/app/httpapi/market_research_execution.go#L116-L164)，不以当前 profile 重新构造旧 fingerprint。

配置或来源变化不使已提交准备被误当不存在；新的 start 仍完整核对当前配置和来源。刷新／重开仅 GET，不自动 POST；GET 缺失不证明没有在途 POST。用户明确重试准备只能使用原键、原输入，由原事务仲裁，prepare 本身不派发模型。

权限拒绝、来源不可读、回执损坏不能统一当“无记录”并清键。已存在 Run、终态或 UNKNOWN 时按原 Run／Invocation 回查，不另起请求、不重发。

### 6.3 原派发和部分完成

继续沿：原准备 → 原 Run Claim → 原工具观察 → 原 Invocation Claim → 最后权限／来源／路由核验 → 一次供应商尝试 → 原用量及结果记录。

原 Claim 响应丢失按不确定处理；usage_only 只跳过商业账务，发送前授权和路由复核保留。见[原 Executor](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/integration/aicapability/einomodel/executor.go#L471-L595)。

- 第一调用完成后，来源、成员、模式或路由变化，第二调用停止。
- 首项可信用量保留，不因整项分析失败而抹去。
- 第二项已认领或结果 unknown，只核原记录，不能重派第二项或重做第一项。
- 尚未执行的动作能否继续，由原 Run 状态、resume 和 Guard 决定；本片不新增补发入口。
- GET 不派发模型；原 Run 超时收尾仍由原 owner 负责，不能借收尾发起新调用。

### 6.4 权限、版本、来源与建议

Configure／模式修改、AgentUse／LocalAgentWrite、Collection／项目读取及成员私有范围保持分离。任一候选不合法不能静默删除后继续。新执行要求当前版本、publication、revision，以及 Research 的选中 link／证据摘要匹配。

历史读取按原授权，不因同商品合法换版或人工决定推进 revision 一概隐藏旧不可变记录；撤权、归档、来源关系失效按原合同拒绝披露，不可披露不等于原运行不存在。见[Selection Inspect／AuthorizeHistory](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44398b3b655cfe480a168543ac40189295d566a5/internal/product/selection/inspection.go#L175-L236)。

Research 来源范围不变：own 商品用于原独立比较，不能改标为 Amazon 研究依据；Research 合成验收经原受信来源 fixture／模拟 Data Services 建立合法依据，不能冒充现场真实采集。

模型结果只是建议。程序验证结构、准确候选及引用来自实际 inspect 观察，不宣称商业判断正确；模型不写 review、decide、商品事实或刊登状态。`supplierReview=false` 不因本片改变。

## 7. 最小实施与验证

一个主要交付批次、一个 Writer、独立本地分支；本轮应用改动保留本地。三个自然提交边界如下，不机械拆 PR：

1. 原 currentapplication 配置、依赖注入、Agent 目录与官方文本用途准入：默认关闭，单企业、两个准确用途。
2. Research／Selection prepare、Run DTO、BFF／前端契约与页面；Selection 原快照读取及原键优先重放。
3. 原 HTTP／PostgreSQL／模拟 transport／UI 隔离验证，完成两消费者完整路径及原组合回归。

主要接缝为 `internal/app/runtime/currentapplication/{config,product_agent,model_route_pricing}.go`、`internal/app/httpapi/{current_application,agent_configuration_module,product_agent_application,market_research_application,product_selection_application}.go`、原 Research／Selection routes／execution、`internal/integration/aicapability/einomodel/route.go`、原 AgentConfig 持久读取和对应前端契约／页面。实际 diff 只覆盖必要接缝，不以清单要求修改所有文件。

不改 Research 来源、Data Services 采集、Shopify 权限、图片采用、商业账本或其他实例配置。不得直接推送本地未公开提交链；以后如另获应用发布授权，只提取经过核实的最小增量。

| 验证组 | 必须证明 |
| --- | --- |
| 受限组合 | 关闭保持原行为；开启仅指定企业和两个准确用途；目录及直调一致；原 Chat、文案、企业图片、Shopify 不退化 |
| 用途和选模 | 官方 usage_only 正例；compatible、平台、vision、错 prompt/schema、跨企业负例；默认与已有指定按原规则解析，选品失效不改写合格 Chat／文案的选择 |
| 严格输出与版本 | 两用途两阶段的实际序列化报文、同 Run 已核实观察、严格解包和引用负例；旧未发拒绝版本失配、旧已发按原版本读取、UNKNOWN 不重发 |
| prepare／执行 | 无价目、汇率、点数余额仍可完成合成流程；商业端口零调用，Invocation 正常记录 |
| 准备恢复 | 提交后丢响应原键找回；同键并发唯一、异输入冲突；GET 缺失后迟到 POST 安全；重开不 POST |
| 权限和版本 | 撤权／变更在下一派发前生效；未发陈旧准备拒绝；合法换版历史仍按原规则读 |
| 两调用／UNKNOWN | 首项成功、第二项失败／未认领／已认领不明分别处理；不重发、不丢已知用量、不把未知记零 |
| 结果／用量分离 | 成功、无效业务输出但可信用量、明确零、缺用量、终态写入不明均按原事实处理一次 |
| 并发和上限 | 共享原 connection admission；原 token、次数、步骤、时限、字节及 Research 8192 字节快照限制有效 |
| 页面和来源 | 原 own 独立比较、合法合成 Research 来源；事实与建议分开；人工决定独立；按冻结模式显示且无跨成员披露 |

以上是 IMPLEMENTATION_TEST，属于本片必须满足的实现验收，不是先操作现场才能开工的门槛，不新建测试平台。已通过且未变化的安装证据复用；仅验证新增组合及受影响旧能力。真实来源、当前现场模型资格、AI 建议质量、厂商费用与现场验收均未验证。

## 8. R1 处置与正式准入

### R1 回执与可追溯范围

Henry 在本线程提供的回执：原独立评审者 `install_review` 已逐项核对上一稿会话原文（未改）和本地 `59407dbd` 实际源码的四个增量边界，未发现设计级 BLOCKER，支持固化及仅实施与合成隔离准入。来源是本线程回执，没有公开链接；不得描述为该 Reviewer 已复核本次随后生成的文档 SHA、登记 PR、CI 或现场。

下表按原回执保留历史，不把当时的共享选择假设视为现行规则；该部分现以 §3.3 为准。四项原回执归类为 **IMPLEMENTATION_TEST**，不增加产品决定、架构轮次或开工门禁：

| R1 项 | 原方案中的实施义务 | 对应章节 |
| --- | --- | --- |
| ① 单企业与关闭行为 | 关闭开关时目录／直调／prepare／start／resume 的新派发一致禁用；原键准备／Run 历史按身份及全部来源授权回读。单企业只准官方 usage_only 两用途；跨企业、平台、compatible、vision 拒绝 | §3、§6 |
| ② 共享选择和陈旧冻结 | 原 R1 假定全部用途共用选择，该假定已被现行规则替代；资格变化时旧已发记录仍可回查，未发 start 拒绝陈旧冻结 | §3.3、§6 |
| ③ 两调用、用量和商业隔离 | 首项成功、第二项 unknown 保留已知／未知用量；无费率货币投影；商业 reserve／charge／release 零调用，区分技术 Usage.Reserve；DTO、BFF schema、页面三层按冻结 profile 取 billingMode | §5、§6.3、§7 |
| ④ Selection 原键恢复 | 先查旧键再核当前 profile；核身份、上下文、全部候选历史权限；覆盖异输入、并发、GET 缺失与迟到 POST、终态／UNKNOWN 不重发；保持 Research 原 8192 字节上限及只读方法 | §4、§6、§7 |

### 授权设计者裁定

**原裁定：仅应用代码本地开发与合成隔离验证。** 本次文档对齐不扩大原裁定。#2078 已取得本地合成 HTTP/PostgreSQL 流程、原请求恢复、模型配置隔离和模拟 UI 的测试证据；它不证明逐用途管理端的所有组合、真实供应商结果、现场版本、完整 CI 或准确增量的独立复核均已通过。

当前准入不要求先安装现场 schema、启用供应商或作真实调用来证明能否动笔。目录可见、资格通过、合成测试通过和真实可用是不同证据。实施准确版本、适用 CI、最终独立复核及 NOT_RUN 在执行 Issue／后续获准的实现交付中记录；不得把本设计 R1 冒充实现评审。

正式停止条件仅限实际增量需要扩大到其他企业／供应商／计费模式／视觉／来源，新增事实 owner／持久化或恢复机制，或无法在原边界保住现有能力。由原 owner 提供具体证据交授权设计者处理，只暂停受影响部分。不为本片重审安装 R1、不创建新通用框架。

应用远端发布、真实采集、业务模型、预算预留或扣费、凭据／现场配置、部署、Shopify 操作、合并及用户验收仍未授权。本次设计 PR 保持 Draft，执行 Issue 保持开放，不把隔离验收标记为现场交付完成。
