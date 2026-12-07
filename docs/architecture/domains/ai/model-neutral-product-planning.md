# 通过受管配置切换商品规划模型

状态 `Independent Architecture / IMPLEMENTATION_READY`，只覆盖本文首切片。独立复核两轮通过，[#1798](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1798) 已合并至 `10cb10165e8627b5d1bdbac89d9326927bfa8cfd`。原复核摘要及设计基线保留在[冻结设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/ai/model-neutral-product-planning.md#L3)。隔离 HTTP/PG 验收覆盖普通商品规划、已有项目 title-only 步骤、两种合成 GRSai 型号配置切换、Qwen 对照及原权限/回执/UNKNOWN；真实新合同试用、真实质量费用和用户验收仍 NOT_RUN。基线 [45dd7c5d](https://github.com/henryxu1008/shuomi-ai-commerce/commit/45dd7c5d577557c6a8fc89cb8decb763925318e2)。

## 产品决定与范围

[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) 要求已有协议和能力的兼容文本模型通过受管配置、核验、用途准入接入。首切片面向有权限的运营，用企业所选且已准入的文本模型在普通自有商品会话和项目当前商品步骤获得可确认方案或明确澄清。跨模型的项目路径以现有 title-only 当前步骤为首个明确场景，复用已有确认和执行入口。既有要求精确条数的项目卖点仍用当前批准路径。复用现行选商品、语言、字段、项目状态与人工确认流程。项目发模型之前以当前步骤授权、已选业务字段、执行模式和实际执行 profile 判断用途。首切片只为结构化已选的 title-only 项目步骤开放通用规划；卖点等未接通的项目字段仅能使用已获准的现有路径，缺乏合格执行用途时在规划报价和发送前拒绝。业务准入不扫描自由文本来猜条数或改字段。若文字和选择不符，模型可提澄清，程序继续锁定所选字段，用户确认才进入执行。依赖 [AI Capability 平台](ai-capability-platform.md)、[原千问冻结合同](bailian-product-planning-policy.md)、[领域事实归属](../../project-boundaries.md)、[商品 Agent 运行合同](../../product-agent-runtime-contract.md)和[执行前检查](../workbench/product-content-execution-preflight.md)。

首切片只改两条规划路径所需的公共选择、冻结和 Responses 映射。#1761 商品生成、#1743 普通 Chat 生成新项目计划、#1735 模型试用、#1782 失败诊断与 #1783 上下文预检仍由原 owner 交付。卖点执行、技能草稿和项目计划的同根因属于后续增量；本文提供业务合同接缝。#1795 已由 Spike 转为用户明确要求的正式 ADK 迁移，与本首切片独立；迁移准入和实现以原 Runtime 合同及 #1800 为准，不由本合同放行。无需新网关、通用 Agent API、模型级业务分支、历史迁移、自动换模、第二账本、第二状态 owner、语义关键词扫描或业务写入。真实型号验证和试用分别授权。

## 当前事实与最小改造点

下表是原设计基线的耦合调查，不是合并后的未完成清单；当前已交付范围见文首 #1798，仍有独立后续增量的用途按 #1781 处理。

| 入口 | Workbench 业务事实 | 现有的供应商耦合 |
| --- | --- | --- |
| 普通商品规划 | 普通会话、无已选店铺、当前企业成员、已选择自有商品与发布版本、语言和字段。保留 #1783 对必需商品事实的输入与超限判断。 | `workbenchPlanner.admission` 先匹配百炼基础档，再选普通 v2/v3、完整事实投影和短回执解析。 |
| 项目商品步骤规划 | 除共同商品授权外，要核对原项目和当前步骤、执行模式、已授权历史。近期历史由用户显式选择，保存实际起始序号。形成提案前沿原卖点预检区分超限和已记账的规划费。 | Workbench 由执行模型的百炼卖点 prompt 开关近期历史和条数；短回执、条数、生成适配版本目前耦合。 |
| 目录、报价与发送 | 已有平台模型选择、按用途 profile、价格/配置证据、凭据、Eino 组件、估价、请求防重和用量。 | 当前 Responses 托管 OpenAI 与百炼在核验证据、注册/报价和实际适配还有各自的单型号限制；GRSai 已有多型号登记路径。底层组件、价目、报价和验证只要可复用即保留。 |

在项目中心打开**已有项目当前步骤**，用户发送 `POST /chat/conversations/{id}/messages`。步骤授权由 `checkProjectStepPlanning` 校验，`postMessage` 进入与普通商品相同的 `OperationAIWorkbenchChatPlan`，读取类别的已选模型；已有项目还须通过该步骤的原 mode 和可执行内容配置，内容消费者用 `OperationProductContentDecision`。隔离发布时，模型须在已开放的所有文本用途均具备资格，最小测试企业至少打开并配置上述两个目的。`OperationAIWorkbenchProjectPlan` 属于 #1743 在普通 Chat **创建新项目计划**的单独入口。只有该操作进入 `ReadProjectPlan` / `QualifyOptionalProjectPlan`；其 optionalScope 继续要求百炼 adapter、已核验 ShortTask 价格版本、该用途额度以及已发布的价目锚点。跨模型试验的项目步骤不能通过新项目计划路由或切换其模型来取证。35444 上已开放的限额和现有价格都由原资格继续约束。[项目步骤入口](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/app/httpapi/project_execution_integration_test.go#L174) · [路由操作选择](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/integration/aicapability/routeconfig/shared_catalog.go#L547) · [可选新项目计划资格](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/integration/aicapability/routeconfig/platform_responses.go#L320)

定位依据为 [Workbench 准入](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/app/httpapi/ai_workbench_application.go#L422)、[按用途资格](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/integration/aicapability/routeconfig/platform_responses.go#L280)和[协议型号限制](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/internal/integration/aicapability/einomodel/deepseek.go#L15)。现有 qwen-compatible、Gemini 和 Claude 隔离目录测试能为新 fixture 型号取得原生参考价；该测试未经过两条业务入口，也不证明托管 Responses 可以接受新型号。

## 合同、装配和消费者

1. **Workbench 持有规划用途和业务输入。** 复用 `TaskSelection`、`FrozenScope`、原商品快照投影和 `Decision` / `PlanTerminal`。从授权的会话与商品步骤推导普通无店铺或项目步骤用途、需要的字段和可用的历史范围。耗费报价前按现有 #1783 的受影响路径保护必需事实。仅在现有项目语义允许而且用户明确选择近期历史时采用后缀，确定性选择起点并冻结。模型不改变商品、语言、字段、项目步骤、权限或执行方式。规划只返回 `READY` 或 `CLARIFY`：非空可展示文本；`READY` 才能经现有门禁形成带明确业务目标的待确认方案；`CLARIFY` 不形成方案。保持现有布局、业务入口和审核行为。
2. **RouteConfig 持有选型、能力证据与用途资格。** 只沿现有 `SharedCatalog.QualifyModel` → `SharedTextReader.ReadPolicy` → 当前组织 `OrganizationRouteResolver` 注入。Workbench 传服务端已授权的有限用途，选路消费确切连接、凭据、端点和发布引用及经核验的协议输出形式、推理档、用量映射和更紧的用途限额。声明仅表达意图；现有部署侧受控 `PlatformTextEvidence` 及官方 OpenAI/百炼的对应证据增加有限的合同、实际输出模式和证据修订，绑定准确型号、连接、端点/凭据、用途与配置版本。管理发布表单只引用已经存在的可信核验，不接收用户自填能力。原业务准入决定能否开放。缺项或冲突拒绝，继承原类别对已开放消费者的完整资格校验。保留现存固定试用配置和历史版本；若增加配置化入路，通过同一个持有者核对注册、发布、正式价目、Wire ID 与厂家价目 ID 映射、端点、凭据、证据修订和请求/响应实际形状。开放新型号不能靠改通用 allowlist，不能根据名称识别能力或借用价目。首切片不开放新的厂商、端点类型或未验证的输出方式。
3. **AI Capability 与 Eino adapter 持有协议转换。** 复用固定 [Eino v0.9.21 BaseChatModel](https://github.com/cloudwego/eino/blob/v0.9.21/components/model/interface.go#L32-L71) 接口和已安装的 [openai-go v3.42.0 Responses SDK](https://github.com/openai/openai-go/tree/v3.42.0/responses)，许可证分别为 Apache-2.0 和 Apache-2.0。现有 `ResponseNewParams.Text` 与本地最终报文守卫足以表达及锁定有界 `json_schema`。首切片使用两路径共用的 `mode/text` 有界档，原生格式先用两侧均可表达的闭合对象、模式枚举及必要字符串，并在本地执行未承诺由供应商实施的限制。新合同不接收条数字段。官方 OpenAI Responses 默认不发 `text`；新用途只在明确核验并冻结这个能力后派生该映射。OpenAI、GRSai 保持精确基础 `AdapterPolicyVersion`、端点、价格和用量 mapper，百炼新组合只使用已经批准的非思考基础档和原适用边界。新格式由 RouteConfig 在当前用途、受控核验证据和基础档同时通过后按有限 `OutputSchemaVersion` / `PromptVersion` 组合绑定。报价和发包共同消费同一确定性映射及 schema bytes，复核实际输出格式与报价使用同一组合。旧百炼各派生版本继续原分派。旧回执按原协议解码；该档的字段、重复/未知字段、类型、模式约束、Unicode 长度和缺值由同一业务解码/校验守住。已验证的其他 wire 形式可经单独用途准入再接入，首切片没有隐式降级。Schema 与请求 framing 在同一 `QuoteText` 计入发包上界，实际 sender 核对相同编码、模型、推理、字节、截止时间和计量。Schema 从有限合同导出，调用者不传任意 schema 或 SDK 选项。工具、Compose、ADK、商品数据、Review、Resource、Invocation Store 与持久化 schema 继续由现有代码承接。
4. **参数跨业务边界。** 规划中的可选条数仅是待确认目标的一部分。项目卖点建议条数由用户确认后随原方案和原执行快照冻结，当前业务仅需明确的一条或两条。后续卖点合同收敛用同一结构表达条数，通过参数校验准确数量和来源；协议映射可以用经过核验的 schema 子集，但不能把参数拆成新型号策略。别名映射必须回原已授权观察来源，严禁杜撰来源。业务 Agent 保留语言/字段、输入、确定性约束和 `reviewproposal.Candidate`；实际文本语义与采用仍由人工确认。首切片沿原项目执行入口验证无需新条数参数的确认路径。要求精确条数的现有 Qwen 项目仍采用原规划与执行合同，保留确认、来源、适用预检和已发任务。后续若要让另一款模型支持这一用途，须先打通同一条数参数贯穿确认、正式执行和验证的合同，再开放对应规划用途。

## 写入、冻结、预算与恢复

Workbench 在会话事务外读取授权、目录和准确发布版本。原 `AppendUser` 在同一键及会话锁保护下选择历史并调用纯 `PlanPreparer`；输入、序号、不可变范围、路由 profile JSON、原 invocation ID、引用/哈希和 deadline 按现有命令写入。新命令只冻结获准的新 `PromptVersion`、`OutputSchemaVersion`、`AdapterPolicyVersion` 组合，继续使用现有 `ModelProfile.Digest`。只读解码时区分旧版与该批准组合，任何有限映射必须能从冻结版本确定重建。发布快照沿现有连接锁持有一个服务器绑定的可选合同标记。它解决部署证据撤销后被误判为旧档并付费发送的问题。没有可信证据时，已标记的模型失去资格，不能回落到旧合同。没有该标记的旧发布保持原语义，升级需要重新发布并由企业选择新发布引用。旧 JSON 空值省略，既有请求和哈希按原格式。旧命令不透过新目录改写协议或借当前默认选择改报文。

已保存回执先按原键、租户与成员授权回读。同键不同载荷按原指纹冲突；同键并发仍由原事务/调用 claim 防重。未发的冻结命令仅在原 profile、凭据、当前授权、业务状态和预算仍一致时可按原合同发送，模型或价格配置漂移正常阻止派发。切换仅作用于新命令。发过并已有权威终态的原调用按原账本/回执处理；不确定则由原 invocation/reconcile 路径保留预留并继续查原身份。没有从 UNKNOWN 重新发送、换模、按估算结算或凭失败文案释放预留的路径。已观测无效输出走原结算和脱敏反馈。报价、发包、预留、结算与任务进度各使用原 owner，复用现有原子 claim 和前后 guard，不新增事务协议。

当前风险限于错租户、越权、旧请求错模/重复发送、报文超过报价、用量错误归属和错误结果进入确认。由原身份及商品读权限、项目当前步骤和撤权前后守卫、同键回执、精确 profile/报价等值、按实际用量结算和原确认边界覆盖。连接身份、Key、正式发布与开通不能由浏览器或模型内容决定。

## 最小验证与 #1795 接缝

- **同一合同跨模型**。先复用 `TestChatContentTasksUseOriginalOwnersForMultipleSources` 的固定普通和项目入口、商品和用户身份，提供当前 Qwen4-Max 与官方 OpenAI Responses 隔离输出来比对原 `READY` → 待确认和 `CLARIFY`。同一合同版本、选定事实、状态和审核边界，独立 wire/usage fixture。保留现行 OpenAI 未指定格式的路径；新格式需独立验证发送和本地解码，直接复用已有 `TestOfficialResponsesUsesOneBoundedSendAndStandardTier` 与 `TestBailianResponsesExecutorSettlesFinalUsageOnce`。
- **仅配置接入新的合成型号**。选现有受管 Responses 路径的兼容协议 fixture，采用现有 GRSai 多型号证据路径和 `TestPlatformGRSaiTextSameChannelPublishesTwoModels` 注册、价目、发布、选型和实际 resolver fixture。为此前未登记的合成型号提供完全相同的 Wire ID 和厂家价目 ID、同一平台连接的参考价、确切用途和可审计核验。隔离企业最少具有 `ChatPlan` 和 `ProductContentDecision` 两个文本用途的有效锚点、正确预算，并用同一个已选发布引用覆盖两者；对第二个用途只复用现有内容合同。另加断言确认用于项目当前步骤的模型不会被带入 #1743 的可选新项目计划。再接 `TestChatContentTasksUseOriginalOwnersForMultipleSources` 的两条业务 HTTP 入口，项目复用 `project_execution_integration_test.go` 的 title-only 当前步骤、原确认和人工审核。普通入口用相同 title-only 对照，另沿 #1783 已有描述用例回归完整事实和输入超限。模拟供应商按新格式返回。不要仅靠新添测试假 resolver 证明配置化。配置 fixture 之外不得再加该型号的 Go 分支。对现行官方 OpenAI 和百炼的固定用途限制保持隔离，直到各自满足同样的证据与发送验证。若 GRSai 路径无法在原发布/选择中表达所需证据，说明具体缺口并先复用同一管理入口补最小公用映射；仅用 `NewCatalog` 或 mock resolver 证据不计为端到端验收。
- **旧命令和安全**。复用已有目录锚点、旧版报文/报价、普通完整事实及项目预检、期限、#1782 已知/未知用量回归。补最小对照确认错误用途/租户、撤权、过期或错误协议核验、Schema 篡改、不可执行的条数用途及额度不足在发包前拒绝；精确旧 hash 和旧字节仍可复建，切换时已发原键只回读，未发不换模发包。用原 HTTP/PG 与可测的假供应商，不用真实账户或模型费用。
- **#1795**。同一已授权商品的 `Binding`、`ContentSelection`、冻结语言/字段/条数，以及 `canonicalinspect` 商品观察进入 `GovernedModel.Quote/Decide`，输出 `reviewproposal.Candidate` 经原 `contentagent.Validator` 和 Review。标题和卖点分别只选一个字段，卖点一/两条共用业务数据形状。复用 `TestContentModelBindsFixedOperationAndFrozenSelection`、`TestShortProjectSellingPointsEnforceFrozenCount` 和 `TestContentValidatorUsesFrozenConfigurationAndActualObservedEvidence`。ADK 若调用测试替身，结果只说明受治理端口可桥接，不能据此替代正式调用、账本或审核事实。

基线定向回归及后续隔离 HTTP/PG、实际受管注册/发布/选择和供应商 fixture 验收见 [#1798](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1798)；已达到本首切片设计准入和合并条件。合成型号不是已获真实厂商资格的型号，#1781 的真实新合同验证、精确条数卖点等后续范围与用户验收仍未完成，不扩大原设计准入。
