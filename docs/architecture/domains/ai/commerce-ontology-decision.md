# 商品业务本体与决策模型：最小接入候选

> Design Basis: **Independent Architecture / DESIGN_CANDIDATE / NOT_IMPLEMENTATION_READY**。2026-12-11 用户决定引入两种能力；[执行候选 #1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987) 持范围、证据及评审。基线 `594417ff1fe64d85dd58c7675391e4403bfc7868`。此文不是生产实现或付费授权。现有 [路线图 #1859](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1859)、#1842、#1946/#1947、#1781/#1795 的 Writer 和批准范围不变。

## 当前计费设计校准（2026-12-12，优先于下方历史核查）

用户确认已改变计费方式。[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) 与 [#1997 固定候选](https://github.com/henryxu1008/shuomi-ai-commerce/blob/49114a841e14d62acc43719a3432597d1baf2106/docs/architecture/domains/ai/agent-authorized-budget-execution.md) 为新消费设计的唯一权威：新请求无资金预留、强制任务费用预算、报价/费用确认。下文涉及原 Quote、Reserve、任务预算及输出计费硬上界的段落是对旧实现的历史核查，不是 Decisions 的新建设要求。

- A 是本地业务语义读取，不产生模型调用或消费，不受新计费实现进度阻塞。
- B 仅接现有正常 general Chat `/intent` 的一次有限选择，复用原业务权限、命令、Invocation 唯一身份、幂等与结果回查；发送前只走 #1997 的账户/成员实时消费准入、模型能力、限流及原最终网络门禁。冻结准确协议、用途、版本、请求摘要、结算方式和适用价目，不冻结资金、不要求估算费用。技术容量、请求/响应大小、截止时间和固定候选数仍是执行限制，不是费用预算；Decisions 不支持的 max_output_tokens 不伪造、不拿来要求虚假计费上界。
- 协议适配只补实际可观察用量与对应费率：普通 input = input_total - cached_read - cache_write（须按准确供应商口径证实互斥），缓存读写分别计价；输出/推理/总量保留实际记录，输出费率为零。沿原整数/汇率及舍入规则计算应计点数；缺失或不一致的真实计量保持 UNKNOWN，不从 SDK 默认零值补齐、不从拒答推定免费。不使用 reference text totals 代替真实分区，不另造计费 owner。原 Resource 按 #1997 的同一直接扣费及恢复合同处理客户实际扣费、差额、合法零扣费回执和并发，不在本设计重复定义资金规则。
- 当前主线 cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76 仍使用旧 Executor/Resource 预留；#1997 HEAD 49114a841e14d62acc43719a3432597d1baf2106 是未合并设计+隔离测试，Codex 无 findings 但 [CI 48827668162](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48827668162) 失败，新增 `model_actual_debit_spike_test.go:4:2` 的 context import 未使用，Backend Checks 构建失败；不能把这次 Spike 当作已验证的新扣费能力。不接管 #1997 原 Writer；B 的生产实现依赖原实际扣费接缝独立准入与验证，B 的协议设计/离线验证与 A 可独立推进。既有已发送调用只按原记录收尾。

## 用户结果与选择

在正常硕米 Chat 中针对已保存商品发起内容或 Shopify 刊登操作，准确理解商品及已有成果，提示真实缺项或下一步，沿原审核、草稿和回查入口继续。采用 Palantir 的对象/关系/动作语义思想，但不部署 Foundry、不建设图数据库。采用 OpenAI Decisions 的有限选项判别能力，但不是新 Agent 或业务规则引擎。两项独立可用；确定操作不调用决策模型。首片范围是普通会话、已授权自有商品及现有 Shopify 刊登能力；不是第二平台上线。普通内容与项目共享原业务能力不变。

## 业务本体：原领域事实的轻量语义投影

| 对象/关系 | 原权威与动作 |
| --- | --- |
| 商品、版本、来源、SKU 与规格 | Catalog/Collection/SRC 的准确 ProductKey/版本/来源；读取、核对必要事实 |
| 商品 → 素材 | 原 Asset 与商品版本的引用；现有图片能力 |
| 商品版本 → 提案、审核、采用版本 | Review/Catalog 的准确关系与人工采用 |
| 店铺 → 平台绑定 | Store/Marketplace 的当前授权、店铺身份与版本；规则查询 |
| 商品版本 → 刊登目标、草稿与提交回执 → 店铺 | Listing/Submission 原准确关联、确认、结果及 UNKNOWN 回查 |

依赖 [事实边界](../../project-boundaries.md)、[Tool 合同](../../commerce-tool-foundation.md)、[Workbench](../workbench/README.md)、[统一商品内容](../workbench/unified-saved-product-content.md) 和原 Listing/Marketplace 合同。Application 通过现有窄读取端口构成必要的业务对象、关系及可用操作视图。优先复用准确类型和原 schema；只有实际消费缺口才补代码拥有的薄描述。未知/不适用/撤权/不可读按原 owner 表达，不从名称或模型猜关联，不把整库复制到模型上下文。操作候选从当前已开放能力及服务端可信 scope 形成；当前可见不代表授权发送或写入。原 owner 重验版本、关系、实时授权及业务确认，任何写入、发布、审核、点数和回查仍走原入口。无新存储、图索引、通用 DSL、动态 Registry、跨租户查询或本体管理页面。

## 决策能力：替换已有有限分类

实际 [einorouter/router.go](https://github.com/henryxu1008/shuomi-ai-commerce/blob/594417ff1fe64d85dd58c7675391e4403bfc7868/internal/integration/aiworkbench/einorouter/router.go) 的 PrepareChat / Router.Decide 通过 GovernedText 生成 JSON kind/status；[Chat Turn](https://github.com/henryxu1008/shuomi-ai-commerce/blob/594417ff1fe64d85dd58c7675391e4403bfc7868/internal/app/httpapi/ai_workbench_chat_turn.go) Admit/Decide 冻结 envelope、profile、quote、InputHash、Invocation 和实际预算，且部分技能创作共享同一计价/任务余量。不能把新 API 当作同一种 ChatModel 或直接改型号。现有 `go.mod` 为 Eino v0.9.21、openai-go/v3 v3.42.0；正式支持 Decisions 的最小 Go SDK 固定版本、许可、编译与依赖风险待核实。先复用官方 SDK；不为此全仓升 v4、手写传输 SDK 或另建发送器。

- 首个协议能力是 **choice**；将已有 PRODUCT_TASK / CLARIFY / STORE_OVERVIEW 的 ACTIVE、ALL_NON_DELETED 映射为固定允许项，经原 typed StoreRoute/ParseDecision 等等价业务校验。CREATE_TITLE_SKILL 仍须准确 creator、CreatorOnly 和现有下游共享预算条件。首片仅选能证明不涉及技能创作及混合计价的正常独立意图入口；不得因试点禁用原技能功能。若无法从现有入口可靠区分范围，暂停该接缝，不扩大功能。已明确操作直接沿原能力，不能增加分类调用；不强制本体和模型同时执行。
- 服务端冻结准确用途、渠道/凭据/协议/模型、完整输入与 question/候选、阈值版本及原调用身份。模型只提供选择与不确定性，不能选商品/店铺身份、模型、预算或调用参数。无效、歧义或低置信度经原安全澄清路径；阈值需要标注样例校准，概率不是实际准确率或权限。验证答案名、类型、合法选项、分布/范围及原 scope。后续实际需要才接 predicate/score，不能用模型替代利润、权限、平台确定规则。
- AI Capability 持原资格、发送和可信用量；Resource 持原实际扣费、回执及恢复。**新请求以 #1781 / [#1997](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1997) 的无预留直接扣费候选为唯一计费设计依据**，不接入旧 Quote/Reserve、不新增默认任务费用预算或专用风险账本。原同键冲突、最后权限、一发、超时/UNKNOWN、已发回查保持；关闭 SDK 隐式重试，不自动调用生成模型兜底。新协议经明确配置发布资格，原冻结请求按原合同收尾，不增加兼容重派。#1997 未实施前不开放 Decisions 生产派发。
- 参考 [AI Capability](ai-capability-platform.md)、[Eino 准入](eino-model-admission.md)、[授权内执行](agent-authorized-budget-execution.md)、[跨阶段预算](workbench-task-model-budget.md)、[企业自有用量](enterprise-owned-model-usage.md)。当前仅设计；真实容量、费用、资格与质量未核验。

## 最小验证与停止点

A. 使用原 HTTP/隔离 PG 和真实领域读取验证两件合成商品：准确版本、SKU、素材、采用结果、店铺与既有草稿；缺项、权限撤回、版本变化、跨租户、关联缺失和原草稿续接按原合同；明确业务零额外模型调用。若原读取已满足则不引入额外公共本体结构。

B. 以原正常分类入口和既有测试，对照现有生成路由及官方 SDK 隔离传输；验证固定选择、歧义、多意图、注入、越权候选、非法答案、权限撤回、并发同键一次派发、超时未知/用量错误、原结算与恢复。用标注样例分别报告正确、错误路由、澄清比例和延迟/费用指标；替身仅证明工程合同，不证明真实质量或实际节省。资格、可信计量、准确价目、原实际扣费及异常停发策略未成立即不开放；不以缺少默认任务预算或预留为拒绝依据。禁止新验收平台、真实调用、数据库迁移、实例/密钥/额度或店铺操作。独立评审确认最小接缝及准入后再派实现，现行交付继续，不以本候选为全局前置。

## 首轮接缝核查（2026-12-11）

前批七个治理 PR 已合入，核查基线 `52c80120d946d07927ca3e14242d88851cca61b5`。本节是只读源码/上游接口证据，不签发实现准入。

### A. 本体先复用已有商品刊登视图

- [currentMessageListingItem / messageListingAdoption](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/app/httpapi/ai_workbench_message_listing.go#L254-L302) 已核对当前 Shopify 店铺身份、原 Collection 自有商品、有效版本、原 proposal/task/message、已 Apply 的 Review、商品及原运行键。已采用标题的专用关联不能扩大解释为任意字段或其他平台均已支持。
- [readMessageListing](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/app/httpapi/ai_workbench_message_listing_stages.go#L18-L138) 已持准确 message selection、Source/Target/Plan、原阶段键、草稿及 Channel 结果；分开 version stale、not ready、原请求待核实。现有读取中的 verifyRemote 分支可能访问外部平台，不作为首片无外发本体读取的隐含能力。
- [Listing Application.Source](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/app/listing/application.go#L74-L122) 已提供真实商品快照、原图与 adopted 内容；只有准确 Source 引用及原授权时读取。QueryRules/Inventory 继续各自原权限和真实依赖，不将平台规则检查冒充离线事实。
- 首片具体选择：从已有明确选定商品和店铺、已存在的原 message binding 开始，组合原本地读取的版本化事实。先复用现有 Listing view/SourceDetail、已准入任务结果及明确 action 条件；不因本体概念新建 `internal/ontology`、独立 API、存储、Tool 或跨域通用关系查询。无 Source/Receipt 只能标未建立或未知，不主动 transfer/create、扫全库、补造关联或访问店铺。不能满足原有查询的实际缺口再设计最薄读取投影。首个验收沿原正常 Chat 商品刊登读取路径，验证不同商品/版本、撤权与待核实、已有草稿不重建；真实外部规则/回读及写操作另行授权。现有代码已覆盖的路径只记录证据，不重复实现。

### B. Decisions SDK 与实际协议边界

- 当前项目 Go 1.26.0 / openai-go/v3 v3.42.0。实际核对官方 [v3.73.0/client.go](https://github.com/openai/openai-go/blob/v3.73.0/client.go)、[decision.go](https://github.com/openai/openai-go/blob/v3.73.0/decision.go)（blob `db4d66674ce0c56986bd99ac3f69f879b816db69`）及 [go.mod](https://github.com/openai/openai-go/blob/v3.73.0/go.mod)：已有 `Client.Decisions.New`、typed question/answer union、refusal、字段存在性与 RawJSON、input/output/total、cache read/write 及 reasoning usage；Go 1.25 最低要求。此为已找到的候选版本，不是已证明最低合适版本或可直接升级。
- v3.73.0 的 DecisionNewParams（L625–649）只有 input/model/questions/safety_identifier，注释的消息形状较窄；当前[官方指南](https://developers.openai.com/api/docs/guides/decisions)与[接口参考](https://developers.openai.com/api/reference/resources/decisions/methods/create)已描述 developer/system、input_json、tool context 和 cache 控制。不能拿新文档直接假定旧 SDK 已支持。首片仅需要受限文本证据 + 一个服务端 choice question；用其准确已支持类型，真实序列化、请求 URL、原受控 client、拒绝/无效响应与 retry=0 仍需离线证明。若必须禁用默认缓存或使用新消息形状才可满足安全/计费合同，则核对同 v3 后续版本实际接口并比较影响；不自动升级 v4，不用手写 SDK 绕开。
- API 计费是不同维度：当前官方普通输入 $0.10/百万 Token、输出不计价；cache read/write 各有费率，均包含在 input_tokens 内，区域及长上下文另有规则。实际 output/total/reasoning 仍是用量事实，不写零 Token。首片资格与估算/预留需证明 raw 字段存在、非负、一致、read/write 分类不重复、精确价目和实际发送范围。未查清现有计价类型及容量、缓存风险前，不冻结费率或宣布可付费；缺使用量保留原 UNKNOWN，不从 refusal 推定免费。当前未运行 SDK 编译、网络调用或实际扣费。
- 下一小步：核对真实 AI Capability 引用的 usage/价格及原受控 transport，确定能否安全复用现行分类入口和原任务预算。先检查现有 `Prepare` 店铺独立意图与 `PrepareChat`（技能共享预算）的真实调用者；不能在自由输入前假设没有技能意图。优先选择实际可达且无技能共享预算的原入口作为单一 choice 对照，不增加一次新分类来判断是否使用 Decisions。没有合适范围则停在设计。形成完整最小实现合同后才进行独立 Architecture Review。

## 第二轮：独立分类接缝与计量差异（2026-12-11）

基线仍为 `52c80120d946d07927ca3e14242d88851cca61b5`。本轮只读核查，未编译 SDK 或调用服务。

- **首个独立分类入口。** [ai_workbench_routes.go L555](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/app/httpapi/ai_workbench_routes.go#L555) 注册原 POST `/:conversation_id/intent`；[workbenchStoreRouter](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/app/httpapi/ai_workbench_store_router.go) 的 Authorize/Admit/Decide 使用准确 general scope、成员、组织 allowlist、OperationAIWorkbenchStoreRoute、原 snapshot/Quote/InputHash；`einorouter.Prepare` 的原三类结果映射四个合法 choice：STORE_OVERVIEW_ACTIVE、STORE_OVERVIEW_ALL_NON_DELETED、PRODUCT_TASK、CLARIFY。先核对其当前浏览器正常消费者，不能只证明 HTTP 注册就宣告用户可达；不先改 `/turns` 的技能创作共享预算。没有实际消费者则不复活旧入口，只在 #1987 中选择其他现行独立分类。
- [StoreRouteService.Route](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/aiworkbench/store_route_service.go#L35-L120) 已持原命令重放、持久准备、结果核验、失败/未决恢复。新协议只替换同一分类的模型实现；原命令、Invocation ID、原业务结果、发送前 guard 及结算证明保持。原 `gatedStoreRouteText` 通过 `Executor.GenerateWithGates` 二次权限和 dispatch 核对，不允许绕开。
- [Executor](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/integration/aicapability/einomodel/executor.go#L303-L641) 现有 QuoteText、GuardConfig、NewGuardedClient、原 SDK component、usage 与终态结算；严格文本检查有 MaximumOutputTokens 与 completion bound。Decisions 请求无 max_output_tokens，不能照搬可强制输出限制或用输出免费证明 Token 预算满足。需要同一精确用途的可信容量/计量证明及适用风险合同；无证明即停在离线，不降低任务限额守卫。适配接缝优先复用原调用治理的公共段，只有 SDK request/answer、协议校验与准确计量差异分支。不把有限决策伪装成 ChatModel 或第二个通用 Executor。实际是否需从现有 executor 提取局部公共函数待 POC，不预建抽象。
- [OfficialModelRates / BillableModelUsage](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/aicapability/official_model_pricing.go#L36-L216) 已有 input、cached input、output 等维度，但没有 cache-write；参考文本价格合同和 cnyTextRates 要求正输出费率。[ModelProfile](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/internal/aicapability/governed_text.go#L85-L179) 也依赖既有文本报价/上界。严禁将 output 费率伪填为正值或输出量填零、将 cache write 混为普通 input、借 UsageOnly 逃避实际收费。新用途按独立版本的计价形状验证，尽量复用原整数价格/FX、预留、Invocation 和 Resource，不新建账本。
- [官方 Decisions](https://developers.openai.com/api/docs/guides/decisions) 明确普通输入 $0.10/百万 Token，输出免费；cache read/write 采用 [Luna 公开价](https://developers.openai.com/api/docs/models/gpt-6-luna)（标准普通档读 $0.01、写 $0.125/百万 Token，其他缓存时长、地区、长上下文等按准确请求核对）。两种缓存计数包含于 input 总量。若 SDK/资格明确允许关闭缓存且实际报文可证、原 usage 证明 read/write 为零，首个非缓存协议可只补输入计价与免费输出的精确合法表达；否则不得跳过写入维度，独立评估新计量字段与原账本 schema。零价输出仍须保存可信实际 output/total/reasoning，校验非负、子集与总量一致。拒答或非法答案有可信用量仍按原失败结算，缺失/矛盾用量或发送未明保持 UNKNOWN；不自动重发。官方价目只是技术依据，非客户价发布或风险批准。
- 真实 POC 停点：当前会话可用容器 Go 1.23.2，未发现缓存 OpenAI SDK，而候选 SDK Go >=1.25、项目 Go 1.26.0。无法声称已编译或执行受控 SDK。后续用现有项目 Go 1.26 的隔离工作区/CI，锁定官方 v3 SDK（先核实最小兼容版本、许可和模块升级范围），通过 httptest 检验一个 choice 的完整 request、usage/refusal、retry=0、原 guard/账本/权限/重放。仅合成证据，不发送真实用户数据或付费请求。若需修改公共价格/预算/发送合同，先完成精确最小增量及独立复核，再授权 Writer；不动已有消费者。当前仍 NOT_IMPLEMENTATION_READY。

## 本体首片的具体交付（2026-12-11）

主线核查 `936cde6fb51e6144d61bcf33296666a7ba4d7cce`。A 与 B 可分别独立复核/实施，不能因 B 的 SDK/价格阻碍而等待 A。A 的目标不是将现有页面或 Tool 改名为本体，而是让同一消息的商品、版本、素材、目标店铺、采用成果、原刊登及可继续动作具有统一、受授权的业务语义，供 Chat 当前业务结果和以后有实际需要的模型上下文消费。

- **复用既有 Product 语义。** [canonicalinspect.Definition](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/product/catalog/tools/canonicalinspect/definition.go) 已是 `product.canonical.inspect/v2.0.0`（只读、准确版本、原权限），[Schema](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/product/catalog/tools/canonicalinspect/schema.go) 已表达商品/变体/图片/价格/来源/审核提示。[workbenchCanonicalInspection](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/app/httpapi/ai_workbench_content_preflight.go#L45-L65) 按 fresh identity、准确 binding 和现有 Catalog 投影读取。内容与 [Listing 材料披露](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/listing/materials/inspection.go#L77-L118) 已复用它。不新增第二 Product Schema、Tool 或将此 Tool 权限扩大给普通会话。图片存在不等于已批准素材，原 Asset owner 仍独立。
- **实际最小缺口。** [ChatMessageListing](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/web/listingkit-ui/src/components/workbench/ai-workbench/chat-message-listing.tsx#L112-L301) 目前分别读取原消息关系、商品来源与目标，并在页面判断阶段和下一操作；[原 messageListingView](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/app/httpapi/ai_workbench_message_listing_stages.go#L18-L138) 已关联原事实，但不是面向其他消费者的统一语义。首片以用户已经绑定商品、Shopify 店铺的消息为唯一输入；在现有 Workbench 组装处复用绑定/当前版本读取/已有本地 receipt，构成最薄的业务对象关系及已知下一步投影。先消费于原刊登卡片的「当前资料/下一步」；不新增入口、事实源、动态动作注册或跨域接口框架。不为没有消费者的抽象派工。未来模型仅在同一已有授权/用途真正需要该语义时复用；本片不发模型请求。
- **语义边界。** 以原 ItemID、ProductKey、准确 CatalogVersion/PublicationID、StoreID/StoreVersion、Source/Target/Plan/Receipt 及有效关系为依据；这些是引用，不保存另一份事实。事实与状态仅报告可读、已证实缺项、待核实、版本变化；缺权限或关系冲突继续原失败。无源不创建 transfer；有原草稿可查原记录但不得自动 publish。无可信价格/必需规则时只说需要核对，不推断全部就绪。下一步只能表达原入口及仍需核对/确认的条件，不构造新的执行许可或命令。已知本地回执区分其观察时间与当前远端状态。现有 [ReadSelectedShopifyDraft](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/app/listing/shopify_draft_original.go) 验证原 Source/Target/receipt；不能把普通 GET 或任意调用链当成全本地读取保证。显式复用无远端访问的已验证分支，未取得当前远端结果标待核实。原 `preflightMessageListingStage` 的价格、SKU、权限、确认及写入守卫不改。
- **可验证的交付。** 复用 [TestUnifiedSavedProductContentHTTPTitleToShopify](https://github.com/henryxu1008/shuomi-ai-commerce/blob/936cde6fb51e6144d61bcf33296666a7ba4d7cce/internal/app/httpapi/issue1842_title_to_shopify_integration_test.go#L363-L394) 与原 Chat 组件测试：同一商品/店铺在原消息显示准确版本、真实缺项、原草稿引用与可继续的原入口；刷新不新建草稿。对照不同商品、失效版本、撤权及待核实，不跨用引用或凭可见性授权。新增投影读取的模型调用、平台写入与非用户要求的远端查询均为零。既有真实规则及回查仍由原用户操作触发；不重复整个 #1842 端到端验收或添加第二 test runner。若现有消费者已可复用同一表达，则仅补实际缺失的表达/测试，不新建结构。此 A 切片待独立架构复核，非已验收或生产变更。

## 上游依据

- [OpenAI Decisions](https://developers.openai.com/api/docs/guides/decisions)：当前 gpt-6-luna，POST /v1/decisions，三类问题及概率/置信信息；官方价目仅参考，不是本系统发布价。
- [OpenAI Go SDK](https://github.com/openai/openai-go)：正式组件版本待锁定验证。
- [Foundry Ontologies](https://www.palantir.com/docs/foundry/ontologies)、[Object types](https://www.palantir.com/docs/foundry/object-link-types/object-types-overview)、[Action types](https://www.palantir.com/docs/foundry/action-types/overview)：业务对象、关系与受控动作的设计参考，不是本项目运行依赖。

## 第五轮：SDK 证据收敛与 A 独立评审候选（2026-12-12）

- B 的 SDK 离线 POC 已完成：[不可合并的 Spike #1992](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1992) HEAD `9e358c1c816e411c2e93e5898f57ca72c5a9e46c`，[CI 48818688719 / Architecture Contract Guards](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48818688719/job/150101504071) 成功。日志证明 checkout 为该 HEAD 与主线 `936cde6fb51e6144d61bcf33296666a7ba4d7cce` 的合并检出、Go 1.26.0、`go test ./tests/... -count=1` 成功（107.496s）。原测试入口 `TestIssue1987OfflineDecisionsSDKSpike` 无 skip，调用独立模块 `go test -mod=mod -count=1 -v ./...`，任何非零退出即失败。由此证明 SDK v3.73.0 四个合成用例（choice、missing_usage、refusal、429 无重试）通过；父测试非 verbose，日志未单独输出子用例行。无实际供应商请求、真实凭据、扣费或业务路由/账本验证。该 Spike 不得合并，不再重复运行以获取同类证据。前述 NOT_RUN 为历史记录。
- B 保留 NOT_IMPLEMENTATION_READY：SDK 协议可用不等于生产准入。原 cache-write、零输出费率、无强制输出上界、主模块依赖影响及可计量/恢复接缝仍需解决。不因 SDK 成功自动启用模型或新风险合同。
- A 的第一交付具体定位为原「核对商品刊登」卡片在绑定商品后、尚未 transfer 或已有历史草稿时，能明确看到所选商品/版本、当前核对状态及原下一步。源码 `readMessageListing` 已读取当前 item/shop/version 但丢弃 item；UI bound 分支先显示店铺，未有 Source 时只提供确认资料来源，缺少绑定商品的明确展示。候选在原 read model 补所缺语义：已授权的原绑定引用、绑定版本及当前有效版本的关系、可证实的商品展示字段；无准确版本的标题证据则不填标题，不把 Collection 缓存标题冒充指定版本内容。以原 stages/receipt/权限约束解释下一步和未核实，不另造动作枚举或保存流程；原目标/价格/素材继续由各 owner 读取，当前无证据不得宣告缺失或就绪。stale 时不得把当前版本数据标为历史版本，已选原回执仍按原规则读取。既有 GET 远端回查行为保持，语义投影本身不得新增远端调用、模型调用或写入。只在原 Workbench 卡片消费，不建通用本体服务。
- A 单独申请 Architecture Review：依据上述范围及原 #1842 验收，用不同商品、stale/撤权、已有草稿、无 Source 验证绑定关系与结果，确认原权限和实际副作用均未改变。A 仍为 DESIGN_CANDIDATE / NOT_IMPLEMENTATION_READY，独立 Reviewer 须明确给出结论及适用设计 HEAD；B 不阻塞 A 的评审，不随 A 自动准入。此次仅设计收敛，不授权生产实现、合并或部署。
