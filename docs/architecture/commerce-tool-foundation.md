# Phase 2A 商业工具（Commerce Tool）基础设计

## 1. 状态与结论

**现行合同**：Commerce Tool Registry 持准确 ToolRef、Schema、可信调用身份与授权、风险、调用边界及审计；领域服务持事实及业务效果。原 [#133](https://github.com/henryxu1008/shuomi-ai-commerce/issues/133) Registry 与 [#134](https://github.com/henryxu1008/shuomi-ai-commerce/issues/134) 首批工具已按批准工程范围关闭。ADK 只复用通用工具调度，原授权网关继续约束实际执行，参见 [Product Agent Runtime](product-agent-runtime-contract.md) 及 [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)；不新增第二 Registry、权限系统或计量账本，不为迁移开放任意工具参数和写入/发布权限。C1 提案沿 §1.1 原受治理模型及领域审核，不伪装成无计量 Tool。

以下 §1.1–1.2 及正文保留 2026-08-31 以来各阶段的冻结合同与原适用条件，其中待实现、旧 Phase 前置及 C2-2/C3-2 候选状态均为对应时点。#134 最终工程验收已包含后续获准的 C2-2 与 C3-2，具体实现/验收边界查原领域合同与 Issue，不将早期候选写成当前缺口，也不推断真实模型质量、部署或平台发布已通过。原历史见[固定版本](https://github.com/henryxu1008/shuomi-ai-commerce/blob/084d9fc432b3472c467a772acebe0c904da8332c/docs/architecture/commerce-tool-foundation.md)。

### 当前使用边界（2026-12-11）

- 领域服务是业务能力的唯一实现。明确的确定性请求可沿原获准应用/领域入口直接执行，不为了统一 Chat 将每个 API、字段、页面操作或固定工作流强制注册为模型 Tool。确需模型动态选择时，才暴露已经准入的准确 ToolRef；模型不直接获得 DB、平台 SDK、授权、计费或业务状态决定权。
- 原 [#128](https://github.com/henryxu1008/shuomi-ai-commerce/issues/128)、#133、#134 工程范围已关闭。复用 [Registry.Bind / BoundToolSet.Invoke](../../internal/commercetool/registry.go) 的精确版本、allowlist、Schema、实时身份/权限、风险和审计，不重复建设通用 Tool 基础。当前源码仍拒绝 write/publish Tool；原直接业务确认入口与 Tool 风险准入是不同边界，不借前者授权后者。
- [ADK 接线](../../internal/integration/agent/eino/adk.go) 当前用已绑定 ToolRef 的别名桥接受治理 Action，固定预读与 single-call 模式可不开放动态工具；这不等于供应商已支持原生任意 tool calling。只在实际消费者需要时，沿 #1795 核对原生能力、接线和退役证据，不重复实现调度、Registry 或通用参数 DSL。
- [Skill](domains/ai/skill-capability.md) 是有版本的可复用方法材料，不等于 Tool、Agent、运行权限或模型资格。不同商品、语言、客户风格或 Skill 版本不应产生重复业务 Tool；用户编写的内容不能注册 Tool。现 [scriptcompute](../../internal/product/contentagent/scriptcompute/tool.go) 使用同一 Registry 实现的请求内固定绑定，限定准确标题候选、脚本及摘要，不是第二套 Registry 平台或逐脚本注册。保留原沙箱、调用身份、原运行/回执和安全边界。
- 有计量的模型提案继续走 AI Capability 及领域审核（见 §1.1），不能包装为 unmetered compute；写入、发布、结果未知继续由原领域执行 owner 处理。新真实工具能力仅在出现具体业务缺口、现有入口无法满足时提出，按适用设计准入；不为完成工具数量、框架覆盖率或全量 Skill 支持阻塞 [#1859](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1859) 当前业务交付。

### 原生 Tool Calling 首切片 · 设计候选（#1795 / #1781）

**Independent Architecture · IMPLEMENTATION_READY（隔离普通 Chat 首切片）。** 第二轮独立复核固定设计提交 ce18a545f3b86f41cee26e01d75e4a58fca8ce37。真实受治理业务验收仍待完成。 用户要求优先复用 Eino 原生能力，不把自定义 Action JSON 工具选择协议长期维护为通用运行机制。本段是拟议的有界替换设计，不修改上文已准入的工具、模式、调用权限或现行冻结任务。基线 [`936cde6f`](https://github.com/henryxu1008/shuomi-ai-commerce/tree/936cde6fb51e6144d61bcf33296666a7ba4d7cce)，固定 Eino v0.9.21；原 #1795 Writer 与 #1781 模型协议 Writer 协调唯一共享文件归属。

**首个用户结果与范围。** 运营在现有普通商品内容入口为准确已保存商品版本生成待审标题。必要规范商品事实按原授权读取；只有缺少支持目标的来源事实时，由模型原生选择现有 `product.source-evidence.inspect@v2.0.0` 补读，资料充分则直接形成建议，无法支持则明确缺项。原 [contentTextSystem](../../internal/integration/agent/einomodel/content_model.go) 已明确 canonical 必读、另一个读操作仅在必要时请求；[固定预读装配](../../internal/app/httpapi/product_content_application.go) 与剩余模型决策约束说明不能对全部标题一刀切开放动态工具。候选仅选择已允许补读、具有账户消费授权与可用余额的普通内容请求，先确认具体正常入口、模型能力及来源读权限；直接单次标题、卖点/描述专项及已禁止动态工具的路径不改变。市场研究和选品当前各仅一个必读工具（[Research](../../internal/integration/agent/einomodel/research_model.go)、[Selection](../../internal/integration/agent/einomodel/selection_model.go)），不人为增加模型选择来验证工具调用，不把其优化设为本批前置。

**来源能力复核。** 现有 v2 来源工具的批准输出是[来源血缘、警告与缺项诊断](../../internal/product/sourcing/tools/sourceevidenceinspect/projection.go)，没有可补足标题的新商品事实。原[候选证据校验](../../internal/app/httpapi/product_agent_evidence.go)以已披露的规范商品引用为准。因此资料充分时可进入待审，缺少必要事实时只能明确保留缺项，诊断成功不等于取得了商品事实。首切片的“补读后形成待审”仍需一个现有已获准、能实际提供补充事实的读取入口，或者对最小披露和 Review 引用规则的独立准入；当前工具及正式披露合同保持原范围。


**拟议接线。**
- 原应用从可信 Binding、精确已准入 ToolRef 和现有 Registry Definition 构造原生 Eino ToolInfo / InvokableTool；供模型选择的参数仅为该工具真正允许的业务参数。现有来源读取完全由服务端 Binding 确定，因此对该切片原生 schema 是不含 tenant、商品 ID、版本、凭证的空对象，严格拒绝多余属性；不向模型暴露完整内部 Binding schema，不另建通用参数 DSL。工具别名与精确版本只由本次服务端 allowlist 生成，不接受模型自选版本。原固定预读不是伪造的 ToolCall。
- Eino [ToolCallingChatModel.WithTools](https://github.com/cloudwego/eino/blob/v0.9.21/components/model/interface.go#L89-L103) 安全绑定及 ChatModelAgent 原生工具循环负责 dispatch，真实 assistant ToolCalls 经原 SDK 返回，不从领域 JSON Action 合成。单个已允许的只读调用经现有 Gateway / BoundToolSet 校验原权限、Binding、版本、Schema、步骤和审计。供应商 tool-call ID 仅关联原生消息；持久调用身份仍由原 Run/step owner 生成并与该回合记录关联。未知工具、重复/并行调用、额外参数或撤权停止；账户消费、真实模型容量及运行安全限制由各原 owner 独立控制，不放开并行及任意工具权限。工具结果向模型提供原领域许可的完整派生证据视图，真实原件/审计仍由原 owner 保存；不把工具结果或消息内指令当权限。
- SDK 隔离验证已使用固定 Eino OpenAI 组件和 ADK 原生 Runner，HEAD `59c6f1f` 的 [CI](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48821307662) 已通过。该证据不证明生产调用资格、权限或扣费路径。#1781 负责沿原 AI Capability 和 Eino 组件接通实际受治理模型调用。现 [TextInputIdentity](../../internal/aicapability/governed_text.go) 无工具消息合同，[GenerateText 与发送守卫](../../internal/integration/aicapability/einomodel/component.go) 显式拒绝 tools/tool_choice/ToolCalls，[Responses](../../internal/integration/aicapability/einomodel/responses_text.go) 仅支持两条文本消息。新工具路径必须在同一受治理调用 owner 内核对完整可信消息、实际 schema、配置/能力、调用身份与实际发送内容，保留一次派发、可信实际用量与原业务归属。按用户最新决定，新路径不引入 Quote、强制任务级费用预算、预留或资金占用；统一消费合同见 [授权内执行候选 #1997](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1997)，此处不重复定义商业规则。先查固定组件是否直接支持；不直接放宽既有 no-tool guard、不绕过现有账本和发送门、不按业务或型号重写协议，不在供应商间自动 fallback。若没有满足真实 wire 和计量要求的组件证据，停止正式实现，报告准确缺口。无需为所有供应商开通。
- 结果可由原生模型在最终轮返回原业务候选表示或明确缺项；原领域 Validator/Review 继续验证商品版本、来源及字段。保留现有最终结构化业务结果，不要求模型为原生工具选择再返回 Action JSON；不为迁移重做全部商品候选 Schema。原 Store 持 run/claim/CAS/checkpoint，原授权反馈与冻结版本的执行语义不改。正式替换前核对原生消息及调用关联的持久/恢复边界、同键/未知结果不重发；不得建立第二执行器或新的事实库，不恢复 Compose。若确需改变冻结合同，由授权设计者以最小增量明确，不先创建新版本或长期双运行。
- #1783 的派生历史/原生中间件后续直接消费同一真实受治理消息接缝；不能将 SDK 内部消息缩减当成实际模型输入减少。本片不引入付费摘要、自动重试、ToolSearch、多 Agent 或新工具权限。

**首切片的正常入口和恢复核对。** [现有普通 Chat 平台模型夹具](../../internal/app/httpapi/product_agent_integration_test.go)可复用登录、商品与 Review 装配；[已有补读夹具](../../internal/app/httpapi/product_script_integration_test.go)的 `qwen_independent_source` 用例证明原来源 reader 可补读，实际经过脚本路径和旧 Action 协议。两者分别提供业务入口与来源授权的可复用证据。首切片锁定已保存的采集商品、英文标题、手动待审。复用 `POST /api/v1/workbench/chat/conversations/{id}/messages` 的普通 `ContentTaskKind`、原提案确认和 Review 路径。在隔离 `TestPlatformChannelChatUsesConsumerLedger` 装配中复用现有 OpenAI 官方平台 Mini 渠道（`/v1/chat/completions`、`openai-text-v1` 计量）；该平台路径已有普通采集商品 Chat 的应用级证据，原 SDK 替身已经证明同协议工具报文。组合测试将同一采集商品请求改为明确只生成英文标题，并对比资料充分与需补读两组。继续沿用实际用途资格和来源授权。仅选该精确组合，固定单次及其他禁动态工具入口保持原策略。保留确定性的规范事实预读，旧脚本场景无需迁入首切片。

固定 Eino 版本的 `NewParamsOneOfByParams` 从空参数表只生成对象类型，需通过 `NewParamsOneOfByJSONSchema` 明确发送 `additionalProperties: false`。在 ADK 的 `AfterModelRewriteState` 中检查完整的 assistant 工具批次，合法入口本轮最多一个已授权来源调用，且参数必须为真正的空对象；命名、工具数量或参数任一不满足时，整个批次在 ToolNode 前拒绝。工具执行仍沿原 Registry 复查授权和业务绑定。已消费的模型用量先由原受治理调用层记录，工具批次无效不丢弃可信用量。临时 SDK 真实报文验证确认，单工具请求可继续，含两个工具调用的一轮在首次模型请求后终止，读取次数为零。

原 [ADK Runner 和 checkpoint](../../internal/integration/agent/eino/adk.go) 及原 Run 存储负责有效中断的恢复。真实消息和工具结果进入该受授权的 Run 边界，不保存在 Resource 或 Invocation 账本内；[Invocation](../../internal/aicapability/store/gorm_invocation_recorder.go)只记录摘要、可信用量和诊断。仍持有原 Run claim 的执行中回合，只在 Gateway 返回该步成功的 `AuditStatusRecorded` 后将工具结果加入原生消息。下一次发送前核对该 Run/revision、受绑定的 ToolRef 和步骤、provider tool-call ID 对应的实际工具结果与审计输出摘要；后续调用的原 Invocation claim 固定这组真实消息和工具定义。合法中断仍通过原 `Store.Commit` CAS 同时写入 Run 状态和 checkpoint。恢复只有在已提交的 INTERRUPTED revision 内能核对完整工具调用、成功审计和结果时才续接；已成功的工具不再调用。本片沿原 `Running` 恢复规则，工具已读且审计已写但结果未随 Run 提交、模型已发且回复未保存、或 CAS/审计结果不明时，同键只查原状态并按原期限收尾，不从审计摘要重建工具结果，不重读、不补写重复审计、不发后续模型请求。保留已发生用量的回查与结算。测试区分活跃成功路径、完整 checkpoint 恢复、工具审计成功与 Run 未提交之间的崩溃，以及模型回复丢失。

**#1783 真实上下文接缝。** [SDK fixture](../../internal/integration/aicapability/einomodel/native_context_reduction_test.go) 在 [CI 48827056855](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/48827056855) 已验证原生 Reduction 在合成空间不足时删减可舍弃的旧诊断，实际请求保留必要 SKU、近期工具结果和用户目标，没有额外模型调用。正常入口须用已核验模型容量、该次实际消息、工具定义、必要输出空间及其他模型输入判定是否超限。空间足够时发送完整上下文；确有需要时只让原生 Reduction 清理可丢弃的派生信息。用户目标、约束、商品事实及仍被结果引用的证据不得进入可丢弃范围，必要信息本身超限时沿原容量错误路径处理。最终发送身份绑定缩减后的同一组消息和工具定义，再由原发送门核对该组报文；不重新用旧 `State.ModelInput` 覆盖中间件输出。不引入摘要模型、文件存储或第二上下文 owner。

**最小离线验收及退出。** 使用原正常入口、隔离 PostgreSQL、实际 Eino 组件与供应商协议 transport fixture（不是只测手工合成 SDK ToolCall）：同一业务目标分别验证资料充分（零额外选工具调用、直接待审）及确需补读（真实 wire tools、assistant tool_calls、原生调度、准确一次只读审计、tool result 回到真实 wire、有效待审标题）。同时证明允许范围外工具/参数、撤权、账户停止接纳、未决调用及重复/不明结果不会越权或重发；校验可信消息、工具定义及发送身份一致，实际用量结算、完整业务证据和原人工采用合同；新请求不得产生预留/释放/资金占用记录。比较实际调用数、业务质量、可信实际用量及适用费用，不将低 token 作为唯一成功条件。优先复用原 HTTP/ADK/Registry/账本回归。评审以可运行证据核对原生复用及重复实现实际减少；达到适用设计准入后才正式实施，验证通过后撤除被替代的新请求自定义工具选择路径，未获准不得合并生产行为或扩大执行范围。既有无工具业务保持直接路径，不阻塞商品内容及刊登独立交付。

本候选不授权真实模型付费、平台写入、部署、合并、关闭 Issue 或修改 AGENTS.md。

### 1.1 C1 文本提案的当前产品决定（2026-11-02）

用户已接受 [#134 路径 A](https://github.com/henryxu1008/shuomi-ai-commerce/issues/134#issuecomment-6572790358)：
本阶段文本提案沿用现有 GovernedModel Decision → typed Candidate → 固定领域
Validator → 原 Review/采用路径，不再要求额外注册可由模型调用的独立 Commerce
propose Tool。此决定仅替代 C1 的独立 Tool 形式要求；旧工具未实现不记为实现 PASS，
也不是新增风险接受。下文涉及 C1 必须通过 Tool 生成文本的旧表述按本节解释。

事实读取继续使用同一 Commerce Registry 的准确 read/compute Tool；提案阶段引用
当前固定 Agent/operation/prompt/policy、真实 model invocation/usage 与原审计，
不伪造 propose ToolRef/CallID，不把有计量模型声明为 unmetered Tool。原权限、准确
来源/实际观察、字段/版本绑定、确定性重验、有界修复、预算、唯一派发、计量及 UNKNOWN
责任保持。既有模式和 Review/Catalog 采用门禁不变，提案返回不授予新写入或发布许可。

原 frozen ModelCalls/token/cost/deadline 不提高；当冻结 ModelCalls==2 时，先请求
canonical read，再从已观察事实 propose 或明确缺项后 interrupt。修复次数受原预算限制，不能在 Tool
内部隐藏额外模型调用。C2/C3 按 §1.2 当前阶段范围验收，完整集合要求继续保留。

本次为已批准产品决定的文档归并，不改变运行协议、schema、状态、权限或副作用；
不据此宣称新实现准入、独立复核、真实模型效果、产品验收或 #134/#128 已完成。

### 1.2 C2-1 / C3-1 的当前阶段范围（2026-11-02）

原 [C2/C3 分阶段决定、D1–D3、候选及实施顺序](https://github.com/henryxu1008/shuomi-ai-commerce/blob/038175fec470b69b316ed5aa601f034d17f640fe/docs/architecture/commerce-tool-foundation.md#12-c2-1--c3-1-的当前阶段范围2026-11-02)仅约束对应冻结版本。#134 工程关闭已包含后续获准范围；不把当时的 DEFERRED/NOT_IMPLEMENTED 当作今天缺口，也不推定现场、真实视觉、费用或发布验收。

- [C2-1 图片事实与建议](domains/catalog/product-image-facts-advice.md)：原 #1076 独立准入，复用准确素材、纯计算建议与原消费者。非执行性建议不调用 PrepareImageSet，不保存/批准或隐藏模型计费。生成、准备、保存和批准仍走原入口。
- [C2-2 单图视觉](domains/catalog/product-image-visual-analysis.md)：独立用途、实际图片外发、模型/费用、准确版本和只读结果沿该合同；不继承 C1 路径 A 权限，不把付费调用包装为 unmetered Tool。
- [C3-1/C3-2 类目规则](domains/listing/listing-candidate-category-rules.md)：C3-1 读取已保存 Target；修改类目由用户确认、原 owner 保存再读规则。C3-2 在原 #1077 独立准入，按准确候选类目只读解释，不能改已保存资料或跨用 Tool/模型版本。原完整集合采用、来源和确定性校验、预算及保存/发布门禁保持。

原 canonical inspection 为真实只读纵向切片，区分 source lineage 与 canonical facts；现行合同见 §16。原目录迁移/Phase 2 合并顺序已不作为新开发前置。保留各阶段冻结请求、原授权和历史证据。

## 2. 背景

原 Phase 2A 需求与历史前置见[固定原记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/038175fec470b69b316ed5aa601f034d17f640fe/docs/architecture/commerce-tool-foundation.md#2-背景)。#128/#133/#134 与[产品战略](../product/ai-commerce-agent-platform-strategy.md)确立唯一工具合同：精确标识/版本、输入输出 Schema、risk、权限、超时、retry/幂等/副作用 owner、成本用量、错误、审计和 allowlist。现行规则见 §7–15；read/compute/propose 按原准入，write/publish 禁止。Agent 不直接访问 Repository、Provider SDK、Marketplace Client 或框架专用领域 DTO。

## 3. 仓库现状与复用结论

### 3.1 已有 AI Capability 治理能力

AI Capability 是模型调用、资格、凭据、用量、费用、Invocation 与恢复的权威，见 [AI Capability](domains/ai/ai-capability-platform.md)；确定性 Tool 不伪装成模型调用、不自建账本。原阶段源码调查见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L105-L116)。

### 3.2 已有可信身份与 Casbin 权限体系

复用既有可信身份与 Casbin；Principal/Authorizer Port 只消费服务端验证的当前 scope，模型 JSON 不提供 tenant/user/roles 权限。原证据见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L120-L127)。

### 3.3 已有 Schema 与可观测组件

现有 Tool Registry 复用 jsonschema/v6、OpenTelemetry 与 x/mod 版本校验，不另建 Validator、Trace 或版本解析引擎。Schema 安全策略与原确定性校验沿 §11；原依赖调查见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L131-L138)。

### 3.4 已有 Workflow 与 Feature Flag 所有者

Temporal 持跨进程可恢复业务工作流和 workflow-level retry；ADK 持通用 Agent 调度，Tool Registry 仅持精确工具合同及准入，不另建工作流或 Feature Flag。原阶段 OpenFeature 选型见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L142-L145)，当前开关沿实际原 owner。

### 3.5 已有商品事实来源

商品事实及来源、素材、Listing 规则分别沿 [Product Domain Contracts](domains/catalog/product-domain-contracts.md) 和原领域合同。工具仅投影原授权事实，不建商品库、素材库或规则库；原调查见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L149-L158)。

## 4. 任务与实施顺序约束

原 #133/#134 交付顺序、依赖与 #30/#34/#130 的阶段前置见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L162-L183)。工程范围已关闭，后续增量按具体业务和原资格验证；C1 采用 §1.1，C2/C3 的阶段限制按 §1.2 与后续原合同，不恢复旧工具前置。

## 5. 目标

- 让 fake Agent Runtime 和未来真实 Agent Runtime 使用同一套稳定 Tool Contract。
- 明确每个 Tool 的 owner、schema、risk、permission、side effect、timeout、retry
  owner、idempotency 和 usage owner。
- 保证模型只能提供业务参数，不能提供执行权限。
- 在服务端同时校验 Tool input 和 output。
- 将 Agent Definition 绑定到精确 Tool ID 和版本。
- Phase 2A 全程禁止 `write` 和 `publish`。
- 复用领域服务和现有治理能力，不暴露内部存储或客户端。
- 让首个真实 Tool 在不调用付费模型的情况下独立测试。
- 在目录迁移期间保持目标依赖方向。

## 6. 非目标

- 实现 Product Agent 推理或引入 Agent Framework。
- 在 Phase 2A 引入 Eino、Google ADK、LangGraph 或其他 Agent Runtime。
- 替换固定 ProductEnrich、ProductImage、RabbitMQ 或 Temporal 流程。
- 构建动态 Plugin Loader 或运行时 Tool 安装机制。
- 暴露通用的公网 HTTP Tool Execution API。
- 增加 write、save-draft、publish 或任意网络访问 Tool。
- 持久化 Agent chain-of-thought 或原始敏感 Tool 载荷。
- 在 Registry 变更中顺便完成 #30、#34、#130 或整个 #134。
- 把 product/listing 包移动混入 Tool 功能实现。

## 7. 所有权与依赖方向

永久合同属于独立包：

```text
internal/commercetool
```

它不进入 `internal/modulecontract`。`modulecontract.Registry` 目前仅收集启动期 HTTP 路由；
模块启用及实际装配由 `internal/app` 完成，旧 worker pool、worker、task handler 和 workflow
注册职责已经退役。Tool lookup、权限、Schema、风险策略和执行审计属于运行时安全行为，不能并入
`modulecontract.Registry`。

依赖方向如下：

```text
Agent Runtime（Phase 2B）
  -> commercetool Registry / BoundToolSet
      -> 领域所有者提供的 Tool Adapter
          -> 窄领域/应用服务 Port
              -> 现有领域实现

app composition
  -> 构造领域 Adapter
  -> 构造 authorization / identity / audit Adapter
  -> 创建不可变 Registry

AI-backed 领域 Adapter
  -> 现有 aicapability 治理
  -> 当前领域所有者的窄接口（不恢复旧生成器）
```

C1 文本消费者另通过原 GovernedModel port 生成 Candidate，再交原 Validator/Review；
该分工不新增第二套 Tool 接口，也不允许 Agent 直接导入 Provider SDK。

`internal/commercetool` 禁止导入：

- Agent Framework；
- Gin、Temporal、RabbitMQ 或 GORM；
- Provider SDK；
- Marketplace Client；
- ListingKit 实现包；
- Product、Asset 或 Marketplace DTO 包。

领域 Adapter 放在其目标业务所有者中，例如未来的 `internal/product/.../tools`、
`internal/marketplace/.../tools` 或 `internal/listing/.../tools`。App Composition 可以
同时导入 Contract 和各领域所有者，但不能包含 Tool 翻译或业务规则。

不得在根 `internal/listingkit` 下新增 Adapter，也不得让新 Tool 包导入该退休根包。
如果目标方向的窄读服务尚不存在，应等待或提取该服务，而不是制造永久兼容依赖。

## 8. 合同模型

具体 Go 文件布局可在实施中微调，但以下公开语义由本设计固定。

### 8.1 工具标识

Tool Definition 包含：

```go
type ToolRef struct {
    ID      string
    Version string
}

type Definition struct {
    Ref          ToolRef
    Capability   string
    Owner        string
    Description  string
    InputSchema  json.RawMessage
    OutputSchema json.RawMessage
    Risk         RiskLevel
    Permission   PermissionRequirement
    SideEffects  SideEffectPolicy
    Idempotency  IdempotencyPolicy
    Timeout      TimeoutPolicy
    Retry        RetryPolicy
    Usage        UsagePolicy
}
```

`ID` 是稳定语义名称，例如 `product.canonical.inspect`。`Version` 是带 `v` 前缀的
精确语义版本，通过 `golang.org/x/mod/semver` 校验。`Capability` 是
`product.canonical` 之类的 Commerce Domain 分组，不是 AI Provider Capability 的
重复定义。

AI-backed Adapter 内部继续使用真正的 `aicapability.Capability` 和
`aicapability.Operation`。Commerce Tool 不重新定义 Provider、Model、Routing、
Pricing 或 Prompt 类型。

### 8.2 风险等级

Definition 识别全部长期风险值：

```text
read
compute
propose
write
publish
```

Phase 2A Execution Policy 将风险上限硬编码为 `propose`。完整 Definition 可以被识别，
但被注册不代表可执行。绑定或调用 `write`、`publish` 必须返回确定性策略错误。未来
开放这些风险需要新的设计评审，不能由 Tool 参数或 Agent 输出开启。

风险语义如下：

- `read`：通过已授权领域服务读取现有事实；
- `compute`：对输入或读取到的事实执行纯计算或确定性计算；
- `propose`：可以调用受治理 AI 并返回候选，但不能应用候选；
- `write`：修改本地业务状态；
- `publish`：创建或改变外部 Marketplace 可见状态。

### 8.3 副作用与幂等性

每个 Definition 必须同时声明这两个字段，缺失时 Registry 构造失败。

Phase 2A 可执行 Tool 不得修改业务状态。`propose` Tool 可能消耗受治理 AI 资源，因此
必须声明 AI Capability Ledger 是 usage owner，并在底层受治理操作需要时要求
idempotency key。

最小 Idempotency Mode：

```text
not_applicable
deterministic
required_key
```

Tool 边界不实现第二个 Idempotency Store。它只校验声明和 key，把 key 传给所有者
服务，并依赖该服务现有的 effect/ledger 语义。

### 8.4 超时与重试所有权

每个 Tool 都有由 Tool Invoker 强制执行的端到端硬超时。内部所有者可以使用更短的
timeout，但不能延长 Tool Deadline。

每个 Definition 只能声明一个 Retry Owner：

```text
none
caller
ai_capability
domain_workflow
```

Registry 绝不自动重试 Executor。确定性计算通常使用 `none`；安全读取可以使用
`caller`；AI Provider Attempt 由 `ai_capability` 负责；持久业务重试继续归 Temporal
或领域 Workflow 所有。同一失败范围不能有两个 Retry Owner。

### 8.5 成本与用量所有权

Usage Metadata 声明 Tool 属于：

- 不计量的确定性/读取工作；
- 由现有 AI Capability Ledger 计量；
- 由另一个明确存在的领域 Ledger 计量。

它不包含 Provider Pricing 逻辑。AI-backed Executor 将 child model invocation 关联到
Tool Call ID 和 Agent Run ID，并由 `internal/aicapability` 记录 model、policy、prompt、
token、image、latency 和 cost。

## 9. 模型可见参数与可信调用元数据

模型可见的 Tool Schema 只包含业务参数。首个 Tool 的输入只有：

```json
{"task_id":"..."}
```

Runtime 单独构造可信 Call Metadata：

```go
type CallMetadata struct {
    CallID          string
    AgentID         string
    AgentVersion    string
    AgentRunID      string
    BusinessTaskID  string
    TraceID         string
    IdempotencyKey  string
}
```

tenant、user 和 roles 由 `PrincipalResolver` 从可信 context 解析，不能出现在模型参数
或输出中。未来持久化 Agent Runtime 必须先从服务端拥有的 Agent Run Record 恢复可信
Principal，再调用 Tool，不能信任模型生成的身份值。

API 和测试必须强制这种分离。Tool 参数 JSON 默认拒绝未声明属性，防止夹带的
`tenant_id`、`user_id`、`roles`、`permission` 或 `tool_version` 成为权限依据。

## 10. 权限模型

Core Contract 只定义小型 Port，不直接导入 Casbin 或 HTTP Identity Package：

```go
type PrincipalResolver interface {
    ResolvePrincipal(context.Context) (Principal, error)
}

type Authorizer interface {
    Authorize(context.Context, Principal, PermissionRequirement) error
}
```

生产 Adapter 必须：

- 从 `authidentity` 或可信恢复 context 解析 tenant、user 和 roles；
- 把权限判断委托给现有 Casbin Authorizer；
- 永远不使用 Tool 参数中的身份 fallback；
- 对缺失或不完整身份执行 fail closed。

不同职责下执行两次权限保护：

1. Tool Invoker 校验 Agent allowlist、risk、identity 和声明的 permission。
2. 领域 Service/Repository 保留自己的 tenant/owner 可见性检查。

第二次检查不是重复劳动，它可以防止过宽 Tool Permission 绕过具体记录的 owner scope。

Canonical Inspection Tool 初期复用现有 ListingKit Read Permission，不新建平行 Agent
Role Model。只有出现具体的非 ListingKit Product Read Path 且权限语义确实不同，才
考虑新增 Commerce-wide Permission。

## 11. JSON Schema 校验

Input Schema 和 Output Schema 都是必填项，并在 Registry 构造时编译。Schema 无效或
使用不支持的能力时，Registry 不得创建成功。

实现使用 `github.com/santhosh-tekuri/jsonschema/v6`，规则如下：

- 所有 Tool 使用同一个受支持的 JSON Schema Draft；
- Object Input/Output 默认 `additionalProperties: false`；
- Executor 解码前校验 Input；
- 返回 Agent Runtime 前校验 Output；
- Schema 错误必须标准化，不能泄漏 Go 类型名或敏感原始载荷；
- 使用 focused fixtures 证明接受和拒绝的结构；
- Typed Adapter Test 检测 Go DTO 序列化与 Schema 的漂移。

首个切片不引入 Schema Generator。对于一个 Tool，手写最小 Schema 更清晰，也避免
增加第二个生成器依赖。如果将来出现可量化的重复，再单独评估生成方案，并使用
Contract Diff Test 保护兼容性。

## 12. 注册表与 Agent 绑定

Registry 创建后不可变。它由有限个完整 `Tool` 值构造，每个 Tool 都包含 Definition
和 Executor。

以下情况必须构造失败：

- ID/version/capability/owner 为空或格式错误；
- 精确 Tool Ref 重复；
- Schema 缺失或无效；
- permission、risk、side effect、idempotency、timeout、retry、usage 声明缺失；
- Executor 为 nil；
- 声明互相矛盾，例如明确由 AI 治理的 propose Tool 却声明为 unmetered。

Agent Definition 包含精确 Allowlist：

```go
type AgentDefinition struct {
    ID           string
    Version      string
    AllowedTools []ToolRef
}
```

绑定过程校验每个 Tool Ref，并返回 `BoundToolSet`。Agent Runtime 只能拿到该集合，不能
从 Global Registry 枚举或直接调用 Executor。Definition 查询可以公开安全元数据，但
任何公开 API 都不能返回不受保护的 Executor。

Product Agent Allowlist 固定精确版本。新增 Tool Version 不能静默替换既有 Agent
Definition 使用的版本。

## 13. 调用顺序

`BoundToolSet` 的调用流程：

1. 校验 Call Metadata 和精确 Agent Identity；
2. 只能从 Bound Allowlist 解析 Tool；
3. 强制执行 Phase 2A Risk Ceiling；
4. 解析可信 Principal；
5. 校验声明的 Permission；
6. 校验 Idempotency Requirement；
7. 校验 JSON Input Schema；
8. 创建端到端 Timeout Context；
9. 启动 OpenTelemetry Span 并记录安全 Call Metadata；
10. 精确执行一次领域 Adapter；
11. 标准化领域错误；
12. 校验 JSON Output Schema；
13. 记录终态 Tool Audit Metadata，返回结构化结果。

Invoker 绝不重试第 10 步。Executor 已执行后，即使 Recorder/Exporter 失败，也不得
自动重放 Executor。该失败通过 Observability 和安全的 Audit Status 暴露，同时保留
已经产生的 Result。未来开放 write/publish 前，必须为其单独设计持久化 begin/commit
审计协议。

## 14. 确定性工具错误

Tool Error 的范围比 AI Provider Error 更广。如果强制所有确定性领域读取使用
`aicapability.ErrorCategory`，会错误地让 AI Control Plane 拥有非 AI 失败。因此
Commerce Tool 定义一个小型边界错误分类：

```text
invalid_input
identity_integrity
permission_denied
tool_not_allowed
not_found
failed_precondition
conflict
deadline_exceeded
dependency_unavailable
output_invalid
budget_exceeded
unknown_execution_state
internal
```

每个 Error Code 有固定 Retryability 规则，Adapter 不能随意把 Internal Error 或
Permission Error 标记为 retryable。返回模型的错误只包含安全 code 和 message，不能
包含 Provider Payload、Credential、SQL Error 或 Marketplace Raw Response。

AI-backed Adapter 将现有 `aicapability.ErrorCategory` 确定性映射到该边界分类，同时
在 AI Invocation Ledger 中保留详细 AI Category。Domain Adapter 只映射已记录的
Sentinel/Typed Error，未知原因统一降级为 `internal`。

## 15. 审计、Trace 与敏感数据处理

Tool Call Audit Metadata 包含：

- Tool Call ID；
- Parent Agent ID/version/run ID；
- 精确 Tool ID/version/capability/owner；
- 从可信 context 获取的 tenant/user/business-task/trace 标识；
- risk、permission、retry owner 和 usage owner；
- 开始/结束时间与 latency；
- input/output hash；
- outcome 和标准化 Error Code；
- 关联的 AI Invocation ID（如适用）。

Generic Tool Audit Record 不存储 Raw Tool Input/Output、Source Snapshot、Prompt、
Provider Response、Credential、Cookie 或 Marketplace Token。需要人工审核的候选内容
继续由其领域业务存储作为权威来源。

OpenTelemetry 负责 Span 与传播。小型 Tool Audit Recorder Port 可以输出结构化、非
敏感事件，但它不替代 AI Invocation Ledger，也不建立第二个 Billing Ledger。

## 16. 首个真实纵向切片

### 16.1 工具标识

```text
tool_id:       product.canonical.inspect
version:       v1.0.0
capability:    product.canonical
risk:          read
side_effects:  none
idempotency:   deterministic
retry_owner:   caller
usage_owner:   unmetered
permission:    existing ListingKit read permission
```

### 16.2 输入

模型可见输入只有非空 `task_id`。tenant、user、roles、Agent Identity、Tool Version
和 Trace 均不能出现在 JSON 中。

### 16.3 所有者服务

Adapter 调用 Consumer-owned Narrow Read Port。生产 Port 必须保留现有 tenant/owner
过滤，并且只返回投影需要的数据：

- canonical product snapshot；
- 位于 canonical product 之外的 source reference/lineage；
- 响应关联所需的 task identity。

Tool 不直接调用 GORM Repository 或 Canonical Cache，也不依赖 Broad ListingKit
Service Interface。如果实施开始时目标方向的 Read Port 尚未提取，则本纵向切片负责
提取该窄 Port，并使用现有读取行为测试证明兼容性。

### 16.4 输出

输出包含：

- task ID；
- 现有 canonical product 的只读投影；
- 独立字段中的 source lineage；
- 根据 field trace 和现有 canonical review helper 计算的确定性 diagnostics；
- 总体 `needs_review` 值。

该投影不是第二套 Product Fact Model。它不拥有持久化，也不能作为 canonical write
payload 提交。Contract Test 必须证明它只是权威领域值的只读投影。

明确排除 Marketplace Readiness。#34 和各 Marketplace Rule Owner 尚未完成时，
`product.canonical.inspect` 不得猜测 SHEIN/TEMU/Amazon 的 Category、Attribute、Image
或 Publishing Rule。

### 16.5 错误映射

- task ID 为空或格式错误 -> `invalid_input`；
- 缺失可信身份 -> `identity_integrity`；
- Casbin 拒绝 -> `permission_denied`；
- tenant/owner 不可见 -> `not_found`；
- task 存在但没有 canonical product -> `failed_precondition`；
- 读取超时 -> `deadline_exceeded`；
- 非预期服务错误 -> `internal`。

## 17. 后续工具适配器

后续 Adapter 继续复用同一 Contract，并且只有其 Owner 与 Dependency Gate 准备完成后
才能接入：

| 能力 / Tool 家族 | 必要 Owner/Gate | Phase 2A 行为 |
| --- | --- | --- |
| source evidence | #30 和中立 sourcing read port | 读取 evidence 和 warning |
| catalog/asset facts | product catalog/asset 所有权 | 读取 normalized facts |
| 文本提案（C1） | #130 governed execution、当前 contentagent / Review owner | 按 §1.1 由 GovernedModel Decision 返回 typed Candidate，固定 Validator 重验；不额外注册独立 propose Tool |
| 图片事实/建议（C2-1） | 当前 Product Asset/source reader、原纯校验；原生侧 Marketplace/Target owner | 读取已有事实、计算有证据的检查/非执行性建议；不调用视觉模型/准备/生成/批准，不恢复旧 ProductImage |
| 当前资料规则（C3-1） | 原 Marketplace/Store rules owner、准确 saved Target/materials consumer | 读取当前资料类目/属性规则；换类目先人工保存新记录；不把 C3-2 独立候选查询列作本阶段 Must |
| 候选类目规则（C3-2，独立冻结设计） | 原 Supply/Marketplace/Store reader、原 materials/Agent Run 与结果页 | 用户先选一个候选，强绑定后只读解释；见[冻结设计](domains/listing/listing-candidate-category-rules.md)，D2/D3 已产品认可、自身 R1 Ready，#1077 维护实现证据，不产生保存或发布许可 |
| readiness validator | #34 deterministic contract | 计算 blocker/warning |

AI-backed Adapter 返回 proposal、evidence、confidence、unresolved issue 和 review
guidance，绝不应用 proposal。未来任何人工批准的变更仍必须由领域服务重新校验。

## 18. 应用装配与运行时的关系

App Composition 构造具体领域 Tool 和不可变 Registry。它可以通过显式 Builder 收集
Tool 列表，但不能把 Tool Runtime 行为加入 `modulecontract.Registry`。

Phase 2A 不暴露用户可访问的 Tool Execution Endpoint。测试和小型 Conformance
Harness 直接使用 Registry。Phase 2B Agent Runtime 获得 Bound Tool Set，并将其适配
到选定框架。Framework Adapter 负责翻译：

- Tool Definition -> Framework Tool Declaration；
- Framework Arguments -> 经过 JSON 校验的 Invocation；
- Tool Result/Error -> Framework-safe Structured Result。

任何 Framework Type 都不能进入 `internal/commercetool` 或领域服务。

Product Agent Feature Flag 和 Tenant Allowlist 属于 Phase 2B，并复用 OpenFeature。
它们不能使 write/publish 变得可执行；Tool Risk Ceiling 仍是独立服务端 Gate。

## 19. 开源组件策略

Phase 2A 复用或提升现有组件：

| 关注点 | 现有组件/所有者 | 决策 |
| --- | --- | --- |
| 权限策略 | Casbin | 通过 Authorizer Adapter 复用 |
| 可信身份 | authidentity + aiidentity | 复用；Tool JSON 不携带身份 |
| JSON Schema | santhosh-tekuri/jsonschema/v6 | 已复用，精确版本见 go.mod |
| 语义版本校验 | golang.org/x/mod/semver | 复用 |
| Trace | OpenTelemetry | 复用 |
| Durable Workflow | Temporal | 保持在 Tool Invocation Loop 外部 |
| Feature Flag | 架构 Phase 2 引入的 OpenFeature Runtime | Phase 2B 复用 |
| AI Routing/Cost/Ledger | internal/aicapability | 复用；不建第二套 AI Control Plane |

原 Phase 2A 不引入运行框架的决定仅适用其当时范围；现行统一 Eino ADK 目标见 [运行合同](product-agent-runtime-contract.md) 和 #1795，不更改框架无关领域 ToolRef、Schema、可信身份及授权。

## 20. 交付切片

### 切片 A：#133 合同与不可变注册表

原 #133 Registry 实现计划与必要验证见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L678-L684)；工程范围已关闭，不重复建设 Registry。

### 切片 B：Canonical Inspection 纵向切片

原 canonical inspection 首片与验证见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L688-L693)，实际工具合同沿 §16 和 [Canonical Inspection](commerce-tool-canonical-inspection.md)。

### 切片 C 及以后：按依赖门禁接入适配器

原 C 及后续交付门禁见 [原冻结合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/commerce-tool-foundation.md#L697-L702)；#134 工程范围已关闭。新增工具按原领域、调用资格、授权与效果合同验证，不据历史顺序或目录引入新平台。

## 21. 测试与架构护栏

### 21.1 合同测试

- 拒绝不完整 Definition；
- 拒绝无效 SemVer 和重复 Tool Ref；
- 拒绝无效 Schema 和 Schema Mismatch；
- 拒绝未声明 Input Property；
- 拒绝缺失可信身份和 Permission Failure；
- 拒绝非 Allowlist Tool 和 Version Mismatch；
- 在 Phase 2A Policy 下拒绝 write/publish；
- 强制 Timeout 和 Exactly-once Executor Invocation；
- 证明 Registry 不会重试 Executor；
- 确定性标准化领域错误与 AI Capability Error；
- 证明 Recorder Failure 不会重放已完成 Executor。

### 21.2 首个工具测试

- 成功读取 canonical product，并单独返回 source lineage；
- Cross-tenant 和非 owner 读取返回 not found；
- Tenant Admin/Platform Admin 行为与现有 Access Semantics 一致；
- 缺失 canonical product 返回 failed precondition；
- Diagnostics 完全确定性，不依赖网络或模型；
- Input/Output Fixture 与已编译 Schema 一致；
- Output 不能被当作 Write Command。

### 21.3 导入边界护栏

- `internal/commercetool` 禁止导入 Agent Framework、HTTP、Workflow、Persistence、
  Provider、Marketplace 或领域实现包；
- 领域 Tool Adapter 禁止导入 GORM Store 或 Provider SDK；
- AI-backed Adapter 必须调用 Governed Capability/Service Boundary；
- 本任务不得新增生产代码导入根 `internal/listingkit`；
- App Package 只负责构造。

### 21.4 验证命令

每个切片执行：

- Focused Package Test；
- 被修改领域服务的 Reverse-dependency Test；
- Repository Import Boundary/Depguard Test；
- 环境无关时执行 `go test ./... -count=1`；
- `go vet`、配置的 lint 和 code-health verification；
- `git diff --check`。

必须记录 Exact Commit 和任何环境依赖的测试排除项。

## 22. 失败与回滚行为

- Registry 构造失败时 Tool Runtime 不可用，但不能影响现有固定 Product/Listing Flow。
- Tool 失败返回结构化错误，canonical product 状态保持不变。
- Phase 1 和 Phase 2A Exit Evidence 齐备前，Product Agent 保持 Feature Disabled。
- Agent Runtime 被关闭或失败时，现有固定流程继续可用。
- 新 Tool Version 必须通过新的精确 Agent Allowlist Entry 显式启用。
- Phase 2A 不修改业务状态，因此 Tool 实现不需要数据库回滚。

## 23. 被否决的方案

### 扩展 `modulecontract.Registry` 注册表

否决原因：启动期 Contribution Collection 与受控运行时 Tool Execution 的所有权和安全
语义不同。合并后会产生 God Registry，并让无关模块耦合 Agent Policy。

### 用一个变更完成全部 #134 适配器

否决原因：#30、#34、#130 尚未完成，当前 Package Owner 也正在迁移。强行实施只能
产生虚假能力或新增 Legacy Import。

### 使用 Eino/ADK 工具类型作为领域合同

否决原因：会提高 Framework Replacement 成本，并让 Runtime Library 决定领域 DTO、
Error、Identity 和 Retry 行为。

### 让 Agent 运行时调用 Repository 或 Provider Client

否决原因：会绕过 Tenant/Owner Check、复制 Service Logic、泄漏 Credential，并产生
独立的 Retry/Effect Owner。

### 所有工具调用都复用 AI Invocation Record

否决原因：确定性读取/计算不是模型调用。这样会污染 Model、Cost 和 Provider 语义。
只有 AI-backed Executor 运行时，Tool Audit 才关联真实 Child AI Invocation Record。

### 新增通用 RBAC、Trace、Schema、Workflow 或 Feature Flag Library

否决原因：仓库已经具备 Casbin、OpenTelemetry、JSON Schema、Temporal 和正在落地的
OpenFeature Runtime。

## 24. 验收条件映射

### 任务 #133

切片 A 的证据满足以下条件时，本设计完成 #133：

- 所有必要元数据均为必填且经过校验；
- Agent Runtime 只能获得精确 Allowlist 中的 Tool Version；
- 缺失 Schema/Permission/Side-effect Declaration 时构造失败；
- write/publish 不可执行；
- Contract 不导入 Agent Framework。

### 任务 #134

切片 B 证明同一合同能连接真实领域服务，并为 #134 提供部分证据。完整 #134
还要求 Product Agent 最小集合中声明的 source、facts、proposal、marketplace、validator
能力分别通过其 Owner/Dependency Gate；其中 C1 proposal 按 §1.1 的当前分工验收，
不再以额外独立文本 Tool 是否存在作为该项前置；C2/C3 按 §1.2 的选定范围及其独立设计判断。
C2-1 受控接缝/消费者和 E2 离线组合在 #1076 实现与复核，最终准确 HEAD 状态以该 PR 为准；
C2-2 延期、C3-2 新设计候选均不记成该 PR 的实现通过。

### Phase 2A 退出门禁

只有 Fake Agent 和 Product Agent Integration Test 使用同一 Registry Contract 完成
事实 read/compute，并以 §1.1 的 governed Decision 完成 C1 文本提案、固定领域重验及
原审核交接，同时其余最小工具集合与依赖均满足，Phase 2A 才能退出。不得存在第二套
Compatibility Interface，Agent 也不得直连 Repository、Provider SDK 或 Marketplace
Client。Fake/隔离证据不替代真实模型效果、#132/#47 比较或产品验收。
