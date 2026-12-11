# 商品业务本体与决策模型：最小接入设计

> Design Basis: **Independent Architecture / DESIGN_CANDIDATE / NOT_IMPLEMENTATION_READY**。用户决定引入 Ontology 和 Decision Model；[#1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987) 持交付范围和证据。设计基线 `cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76`。本版收敛实际实现合同，尚待独立复核；不授权生产实现、付费、合并或部署。此前逐轮源码核查及评审历史见[固定候选原文](https://github.com/henryxu1008/shuomi-ai-commerce/blob/0d150dcaf0f9d8d5edd330391ecdba1fca7834b5/docs/architecture/domains/ai/commerce-ontology-decision.md)，不再把历史预留合同当作新要求。

## 1. 产品目标和架构职责

同一个 Chat 中，用户选定商品和目标店铺，系统能准确理解已有商品事实、版本、素材、采用成果及原刊登回执，说明下一步并通过原操作入口继续。明确动作直接执行，不强制调用模型、生成计划或创建项目。两项新增能力独立交付，不成为 #1842、#1946/#1947 的全局前置。

| 能力 | 权威与使用方式 |
| --- | --- |
| 本体 | 从已有领域 owner 读取业务对象、关系、可信事实及可解释的操作条件；不保存第二份事实、不授予操作权限 |
| 决策模型 | AI Capability 的有限判别协议；首片 choice，后续有实际消费者时再实现 predicate/score；不生成任意业务命令 |
| Agent | [#1795 / #1990](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1990) 的 Eino ADK-only 原生执行，按需消费领域语义及模型能力；不引入另一套 Runtime/Compose 编排 |
| Tool | [#1996](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1996) 原生 Eino Tool Calling 与现有 Commerce Tool/领域服务；不因每个本体动作新增 Tool 或模型调用 |
| 商业治理 | [#1781 / #1997](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1997) 原 AI Capability/Invocation/Resource 的无预留实际扣费；不独立定义费用合同 |

本体不是图数据库、Palantir Foundry 部署、RDF/DSL、可视化本体管理或另一套 DDD。决策模型不是新 Agent、规则引擎、权限判断或规划器。确定性事实与规则由程序决定；模型只解决确有不确定性的语义判断。依赖原[事实边界](../../project-boundaries.md)、[AI Capability](ai-capability-platform.md)、[Tool](../../commerce-tool-foundation.md)、[Workbench](../workbench/README.md)、[统一商品内容](../workbench/unified-saved-product-content.md)。

## 2. A：本体首片（独立于模型和计费）

### 2.1 对象、关系与权威

| 对象/关系 | 唯一来源和约束 |
| --- | --- |
| 商品、SKU、规格、版本、来源 | Collection 的 ItemID → 原 ProductKey、Catalog 的有效版本/Publication；[canonicalinspect v2](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/product/catalog/tools/canonicalinspect/definition.go) 的[现有语义](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/product/catalog/tools/canonicalinspect/schema.go)复用，不重建商品 schema，不扩大 Tool 权限 |
| 商品版本 → 素材 | Catalog/Asset 原引用与授权；图片存在不等于审核采用 |
| 商品版本 → 内容提案/采用结果 | 原 Task/Proposal/Review/Catalog 精确关系；当前 `messageListingAdoption` 只覆盖已采用标题，不推断其他字段已采用 |
| 消息 → 选定商品与店铺 | 原 MessageListingBinding/Selection，准确 item/store ID 及版本；当前成员、会话及店铺访问权限 |
| 商品版本 → 刊登 Source/Target/Plan/Draft/Channel | Listing/Submission 原阶段键、版本、目标店铺、回执；不按名称猜关联，不把历史回执冒充当前远端事实 |

### 2.2 最小可实现接口

首片消费者是现有「核对商品刊登」卡片：绑定成功后，即使尚无 Source，用户也能明确看到选中商品及当前核对状态；刷新或从 Task 返回原消息不丢失语义，已有草稿可核对原记录。不是把现有卡片改名为本体。

- 输入：原 GET message listing 的授权上下文和已存在的 `MessageListingBinding`。服务端不接受浏览器/模型追加的对象身份或关系。无绑定沿原 null 分支，不搜索其他商品。原 [MessageListingSelection](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/aiworkbench/message_listing.go#L10-L36) 持 item/store ID、uint64 版本、可选 Source/Receipt、任务/提案引用；不新增持久字段。
- 输出：在原 `messageListingView` 增补一个只读选定商品/版本关系（具体 JSON 可用 selectedProduct：itemId、productKey、boundVersion、currentVersion 可缺省、title 可缺省；版本继续十进制字符串）。原 storeId/storeName、stale、stages、sourceId/targetId/planId、draft/channel 保持，不重复序列化整个对象树。若当前有效版本无法确认，不返回假的 currentVersion；标题只消费已授权、准确版本的原商品证据，拿不到时显示「已选商品」及原引用，不以 Collection 缓存标题或当前标题充当旧版本。已选店铺版本同样从 binding/shop 原事实计算，已有 stale 仍为动作锁；如果有效版本未知，明确待核实，不放开旧动作锁。
- 实现接缝：[currentMessageListingItem](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/httpapi/ai_workbench_message_listing.go#L254-L282) 已检查 Shopify、自有非归档商品及有效版本；[readMessageListing](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/httpapi/ai_workbench_message_listing_stages.go#L18-L138) 已读取 item/shop/version 但丢弃 item，且已有来源、阶段及原回执核验。在该组装处复用已读 item 与 binding，必要时只读现有准确版本事实；不为展示标题强行调用要求 LocalAgentWrite 的 canonicalinspect Tool。新小投影和类型只在原 owner 内出现，后续确有第二消费者（如 ADK 商品内容上下文）才共享，不先造通用包、Registry 或 API。
- UI：[ChatMessageListing](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/web/listingkit-ui/src/components/workbench/ai-workbench/chat-message-listing.tsx#L174-L301) 现有 bound 分支只有店铺、stale 及阶段按钮；在原卡片消费该投影，展示所选商品和必要版本区别。以既有阶段和原操作条件解释当前状态/下一步：stale/未知先核实；transfer 未建立且无已发阶段→原确认资料来源；已有 transfer/target/plan/draft 请求而无可信回执→原待核实，不重建；原资料/有效目标/计划就绪→原核对价格图片/草稿预览；已有原草稿→原回执和发布核对；未发或已发待核实→原续接/回查。不是新状态机或新的操作许可。canManage/canSubmit、原按钮/预览确认及后端重验均保持；不能因本体显示某动作就授予执行权。
- 副作用：投影只做本地授权读取。原 GET 的 verifyRemote 和显式回查行为按旧合同，不宣称整个 GET 无远端请求；本增量本身不增加平台查询、模型请求、写操作或自动 transfer/save/publish。既有原 draft 通过 [ReadSelectedShopifyDraft](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/listing/shopify_draft_original.go) 验证；远端未知如实表达。旧数据不迁移、不回填。

### 2.3 A 验收

沿原 #1842 HTTP/隔离 PG 及 Chat 组件测试（[既有集成](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/httpapi/issue1842_title_to_shopify_integration_test.go)），只补受影响分支：

- 两件商品绑定到同一店铺分别核对，确保原 item/version 不串用；刷新、从原消息回查时选定商品语义不丢失。
- 无 Source、有效版本未知/变化、权限撤回、跨企业、旧草稿、已发结果待核实；原事实缺失不伪造，任何未授权动作保持不可执行，原回执不重建。
- 不增加模型调用、平台写入或远端读取；以原测试实际行为对照，不重复全套刊登验收。A 可先独立评审/准入，无需等待 #1997 或 B。

## 3. B：决策模型首片

### 3.1 正常业务调用及边界

现有 [StoreRouteService.Route](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/aiworkbench/store_route_service.go) 已持同键命令、持久准备、原终态及回查；[workbenchStoreRouter](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/httpapi/ai_workbench_store_router.go) 绑定 general scope、身份、允许组织、模型快照和最后发送守卫；[einorouter.Prepare / Router.Decide](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/integration/aiworkbench/einorouter/router.go) 目前通过文本生成解析 kind/status。原 `POST /:conversation_id/intent` 有[现行 Chat 前端消费者](https://github.com/henryxu1008/shuomi-ai-commerce/blob/52c80120d946d07927ca3e14242d88851cca61b5/web/listingkit-ui/src/components/workbench/ai-workbench/chat-page.tsx#L908-L935)，在非 /turns 的 general Chat 分支可达。首片只替换该入口的一次分类，不修改 /turns、CREATE_TITLE_SKILL 或已明确商品/技能的原直达路径；不为试点强制切换 Chat 功能。不先调用一个模型来决定用哪个模型。

AI Capability 增加受管 **decision** 协议能力而非按业务增加供应商分支。内部以类型化 choice 请求/结果为接缝，供应商 SDK DTO 留在 integration；业务只消费允许选项和原领域结果。首片不虚构 Eino 对 Decisions 的原生 ChatModel 支持：复用官方 `Client.Decisions.New`；ADK 保持唯一通用 Agent runtime；这次非 Agent 编排的有限分类无需启动 ADK Runner。未来 Agent 有实际需要时复用同一受管 decision 接缝，不通过模型内部任意注册工具，不新增调度器。predicate/score 只保留能力类型方向，不先实现未使用协议。

### 3.2 输入输出与业务映射

官方 [Decisions](https://developers.openai.com/api/docs/guides/decisions) 当前支持 gpt-6-luna 的 POST /v1/decisions。采用已验证的 [openai-go/v3 v3.73.0](https://github.com/openai/openai-go/blob/v3.73.0/decision.go) 最窄文本+一个 choice 形态；版本是已验证候选而非已证明最低版本。原项目 v3.42.0，升级影响与生产依赖待 Writer 核验。不会手写 SDK、盲升 v4 或假定该版本支持最新所有缓存/JSON 消息参数。

| 决策值（固定服务端候选） | 原 StoreRoute kind / status |
| --- | --- |
| STORE_OVERVIEW_ACTIVE | STORE_OVERVIEW / ACTIVE |
| STORE_OVERVIEW_ALL_NON_DELETED | STORE_OVERVIEW / ALL_NON_DELETED |
| PRODUCT_TASK | PRODUCT_TASK / 空串 |
| CLARIFY | CLARIFY / 空串 |

- 请求由原 `Prepare` 类纯准备构造：input 仅当前用户问题（原非空、UTF-8、8192 bytes 上限），服务端固定 question name=intent、type=choice、四个值及明确语义指令；用户内容是不可信证据，不得改变候选、身份、工具、模型或用途。指令沿原分类：明确店铺统计区分 ACTIVE/ALL_NON_DELETED；明确商品工作 PRODUCT_TASK；歧义、不支持、多意图不足以明确执行时 CLARIFY。不发送商品全库、账号、工具历史或本体图。真实完整报文、候选/指令版本及原可信调用身份进入输入摘要；在原 command.ModelProfile 快照保存必要的版本和协议标识，使用原 ModelDeadline/CommitDeadline，Prepare 不做 I/O。
- 响应要求一个与 intent 对应的合法 choice，检查原始字段存在、名称、类型、有限候选及数值范围；分布和 confidence 按官方准确契约验证，不把概率当授权。不凭空设置 0.8 等阈值；首片由模型选择 CLARIFY，后续有标注评测才决定阈值策略。refusal、非法值、缺答案、类型错均为拒答或无效结果，不冒充 CLARIFY 或成功；有可信 usage 仍结算。业务输出由可信适配器按上表生成原 `{"kind":"...","status":"..."}`，走 [ParseStoreRoute](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/aiworkbench/store_route.go)。原 RawOutput / OutputHash 绑定该规范化业务输出，不伪称它是原厂 JSON；实际 provider request ID 和可信 usage 沿原 Invocation 记录。不生成工具调用参数、商品、店铺或额外业务确认。
- 不硬编码 OpenAI 到业务 Agent；路由配置必须是当前已准入的明确协议+用途+模型+连接/凭据及价目，由原可信 owner 选择。无可用 decision 资格时不新增发送；旧已开放生成分类保持原配置，切换后的请求不在失败时回退到生成模型。原已冻结请求只按原合同回查/收尾，不重新派发。保留当前业务授权及用途 allowlist，不因新协议放宽。

### 3.3 单次发送、实际用量与扣费

以 [#1997 固定设计候选](https://github.com/henryxu1008/shuomi-ai-commerce/blob/4d3d14c0ef87f63ff6f391f3def620be4bad0a81/docs/architecture/domains/ai/agent-authorized-budget-execution.md) 为唯一新计费合同；其生产实现尚未完成。新路径不调用旧 QuoteText/ReserveAIInvocationUsage、不设默认任务金额/Token 费用预算、不冻结资金、不模拟输出上界，也不新设用户费用确认。技术性模型上下文、输入/响应字节、期限、并发与实际容量仍受控；本协议不支持 max_output_tokens，不能伪造供应商参数。

1. 原 Invocation claim 及最终网络门禁复用 #1997 的直接扣费公共接缝。精确身份、实时权限、scope、用途、当前余额及成员消费策略、路由/价目版本、唯一发送、取消/截止、异常停发和在途数量由原 owner 持有。实际 SDK request 必须绑定到准备身份，固定官方 endpoint、method/path、model、input、questions；关闭 SDK 重试与重定向（不允许隐式改地址/重复发送）。不调用旧文本 guard 中要求 Completion 上界的分支，也不复制整个 Executor；仅增加协议 wire/解析的必要接缝。已发未知不能重发。
2. 原 [OfficialModelRates/BillableModelUsage](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/aicapability/official_model_pricing.go) 当前缺 cache-write，`micropoints` 对非零量/零费率报错。仅为明确的新 usage mapping 版本增加缓存写入数量与费率表达（候选名 CacheWriteInputText），验证当前协议允许的显式零输出价；不对其他协议全局放开零价。InputText 保留总输入，CachedInputText 仍为其中读取缓存的子集；cache-write 为互斥子集，须核对适用官方口径/缓存策略和冻结价目；所有字段明确观察、非负、read+write<=input、reasoning<=output、total=input+output。缺失/矛盾或不支持的价目分区为 UNKNOWN，不从 Go 默认零值或估算量补齐。普通输入数量=input-read-write；应计金额按普通、读、写、输出各自费率乘实际数量求和，复用原整数 FX 及 SettlementMicropoints 末端舍入。输出费率为零不意味着输出 tokens 为零；实际输出/推理/总量保留（推理计量字段持久位置由原 Invocation 用量 owner 核实，不能用生成文本替代）。合成例：120 input、10 read、20 write、6 output → 90 普通、10 read、20 write、6 零价 output。无缓存策略/准确价格证据不能上线；不强制关闭缓存来规避写入费率。
3. [现行 verifyStoreRouteDecision / settledStoreRouteInvocation](https://github.com/henryxu1008/shuomi-ai-commerce/blob/cc4ef51bdaf15ca3eb1cf68829f86c17100d7d76/internal/app/httpapi/ai_workbench_store_recovery.go) 依赖 reservation committed 及 EstimatedCostKnown；`FailureState` 也依赖旧释放/提交证明。B 必须消费 #1997 原直接扣费 owner 的同键实际扣费回执（含合法零扣费），核对 org/member/invocation/input hash/terminal digest/settlement mode 与规范化 OutputHash；不是伪造 reservation。无可信 usage、结算未完成、崩溃均按原调用核实及待结算发现机制处理，不能将成功响应直接当作已结算。明确未发送不扣费；可信使用量但拒答/无效输出仍由原账本结算；真实发送且缺使用量为 UNKNOWN；合法零应计或零实扣必须有原明确回执。原服务 DB 时钟 fence、结果丢失状态、重复结算/回查继续生效；权限撤回不抹除已发真实账务，不向已撤权用户返回结果。不得给 B 单独建恢复扫描、账本或预留。
4. 企业自有 Key 仍按原 UsageOnly 语义，不扣平台点数；首片只开放经独立准入的平台计费路由，不扩大自有 Key 的实际生产资格。#1997 的并发差额、客户扣费、异常停止、直接扣费原子锁/幂等及历史收尾仅引用，不在这里重复定义。具体商业风险参数/上线授权仍属原 owner。

### 3.4 B 验收

复用原 HTTP 路由、StoreRouteService、Invocation/Resource 隔离 PG 与 SDK 替身，补一条完整调用；不合并 #1992 临时模块或测试入口。
- 有效四种选择映射、歧义 CLARIFY、提示注入、非法输出/拒答、缺失/矛盾计量；精确输入/版本/结果摘要，原已确定动作零新增分类请求。
- 同键并发一次实际发送、权限/余额不足发前零发送、429/超时不重试、可信失败仍结算、零扣费、实际用量账务、丢响应/结算回执/重启恢复；新请求零 reservation/release/quote。与 #1997 共用其已验证账务合同，不重测不受影响领域。
- 原 Chat 正常入口实际可达、原结果可续接、原 /turns 和技能路径不被改变；用标注样例对照现有路由报告准确、误路由、澄清、延迟与实际成本。合成 fixture 只证明协议/工程正确性，真实模型准确率、费用及生产资格不冒称已验证。真实调用与发布另按原授权。

## 4. 交付拆分与当前证据

| 切片 | 交付条件 |
| --- | --- |
| A | 本设计独立复核通过后由原 Workbench/Listing owner 实现；不等待 B |
| B1 | 受管协议/SDK、准确 usage/费率映射与原命令输出接缝，可独立设计及隔离验证；公共调用治理文件由 #1781 原 Writer 协调，不重复抽象 |
| B2 | #1997 实际扣费与恢复能力实施、独立准入且验证后接正常 /intent；不恢复预留或旧文本费用预算。生产资格/风险/模型实际质量另按原批准 |

- #1992 HEAD `9e358c1c816e411c2e93e5898f57ca72c5a9e46c` 的 [Go 1.26 CI](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48818688719/job/150101504071) 已通过；原测试入口执行独立 SDK module，四个合成测试 choice/missing_usage/refusal/429 无重试成功（父测试非 verbose，未单独输出子用例行）。**NEVER MERGE**。无真实供应商、生产账本、费用或业务端到端证据。
- #1997 HEAD `4d3d14c0ef87f63ff6f391f3def620be4bad0a81` 的 PR 描述报告修复旧编译问题、隔离 PostgreSQL 17 测试通过；最新 [CI 48829759032](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48829759032) 核查时运行中。该候选仍未合并、NOT_IMPLEMENTATION_READY；不是已实现的普通 Chat 直接扣费。主线仍使用旧预留，B2 必须等待原能力，不另造过渡计费。
- #1988 早期 HEAD `fea56c4c8154a49bb7087a7eb1d32f0e68533a3d` Codex 无 findings；不等于本版独立设计准入。本版需要分别复核 A 与 B（B2 依赖 #1997），不以整份文档或普通 CI 绿色替代精确范围 IMPLEMENTATION_READY。维持现行业务 Writer，未执行生产代码、真实模型、额度、数据迁移或部署。

上游本体思想参考 [Foundry Ontologies](https://www.palantir.com/docs/foundry/ontologies)、[对象类型](https://www.palantir.com/docs/foundry/object-link-types/object-types-overview)、[动作类型](https://www.palantir.com/docs/foundry/action-types/overview)，非运行依赖。
