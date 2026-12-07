# 同一渠道添加多个企业文本模型

2026-12-04 · Independent Architecture · Responses 接口依据增量复核通过 · [#1723](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1723) · IMPLEMENTATION_READY（限隔离实现）

## 用户结果和依据

平台管理员在「平台模型与服务」保存一次 GRSai API Key，随后添加型号、核对用途和参考费率，向所选企业开放。企业管理员在「企业模型与服务」选择本企业可以使用的型号。此次确认的验收结果是先验证 `gpt-6.2-sol`，再由管理员在同一个已经运行的构建里配置 `gpt-6.1-sol`，两者能独立选择、计费和停用。

沿用[平台模型渠道](platform-model-channels.md)、[企业自有渠道用量规则](enterprise-owned-model-usage.md)和 [Eino 型号接入](eino-model-admission.md)。本批配置平台提供的普通文本渠道，按已有平台点数合同设计。首批的真实 Key、付费试验范围和开放企业是运行决定。本批不增加 Chat 独立选模、企业自有渠道的新模板、看图、生图、音视频、向量、工具或批量同步上游目录。

## 当前能力和供应商证据

本节保留 #1723 的原调查及 GRSai 协议证据边界，不代表当前代码仍只有 Mini 固定模板；隔离实装见末节，跨模型商品规划新合同见[模型无关商品规划](model-neutral-product-planning.md)与 #1798。

[现有渠道型号定义](../../../../internal/integration/aicapability/routeconfig/managed_definitions.go)从固定 Mini 模板生成，并且 [渠道发布](../../../../internal/aicapability/routeconfig/platform_channel.go)每条连接只存一个关联价目。其请求约束、用量和价格资格不能直接继承给 Sol。

GRSai 的目录列出首批两个型号。GRSai 的 Codex 配置明确用 `gpt-6.2-sol`、全球节点和 Responses 接口。其 Chat Completions OpenAPI 导出虽声明支持所有型号，但只公开了 `model`、`messages`、`stream`，文本成功样例用 Gemini，未说明是否遵守 `max_completion_tokens`。Responses 的公开说明同样未证实同步输出上限及首批两个型号的完整计量。OpenAI 直连文档显示两个 Sol 都不支持 Mini 现有的 `none` 推理档。这些是接口候选依据，实际限额与计量仍须按 GRSai 渠道取得证据。

[GRSai 型号目录](https://grsai.com/models) · [GRSai GPT-6.2 Sol 配置](https://qmy27nhsd9.apifox.cn/9409967m0) · [GRSai Chat Completions OpenAPI 导出](https://qmy27nhsd9.apifox.cn/452418916e0.md) · [GRSai Responses](https://qmy27nhsd9.apifox.cn/9731414m0) · [GPT-6.2 Sol](https://developers.openai.com/api/docs/models/gpt-6.2-sol) · [GPT-6.1 Sol](https://developers.openai.com/api/docs/models/gpt-6.1-sol)

首批选用 `POST https://grsaiapi.com/v1/responses`。GRSai 接口页明确指向 OpenAI 的 Responses 规范，足以作为隔离实现和模拟验证的接口依据。GRSai 配置示例点名 `gpt-6.2-sol`，目录确认两款 Sol 在售，`gpt-6.1-sol` 在该 GRSai 路由上的运行合同仍需验证。按一条 Responses 协议设计，原 Mini 的 Chat Completions 继续由现有组件负责。

当前仓库没有 Responses 组件，复用 [官方 Go SDK 的 Responses 服务](https://github.com/openai/openai-go) 与原执行器。使用 `responses.NewResponseService` 直接传入固定地址、单次受控 HTTP client、准确渠道 Key 及零重试，避免通用客户端自动引入 `OPENAI_*` 凭据、项目、组织和自定义头。序列化只允许准确型号、原系统约束、纯文本输入、受限输出、`reasoning.effort: medium`、`store: false` 和 `background: false`。非流式同步，无工具或历史会话。请求超限、字段变化、重定向或最终授权变化由原受控外发边界处理。

[OpenAI Responses 规范](https://developers.openai.com/api/reference/resources/responses/methods/create) · [推理输出与上限](https://developers.openai.com/api/docs/guides/reasoning)

## 一次渠道设置，多条型号配置

复用[平台现有的渠道设置](../../../../web/listingkit-ui/src/components/workbench/account/model-channel-configuration.tsx)的添加、轮换 Key、停用及回执流程。渠道条目将固定的「支持型号」改成可管理的型号列表。「添加型号」打开短表单，填写供应商型号，从已支持的用途/配置中选择，关联现有有效参考费率。保存草稿回到该渠道的型号列表。可在后续补齐费率或用途后选企业并开放。编辑失败保留可修正的输入，渠道 Key 不因编辑型号重新输入或显示。未知提交沿原操作编号查回执，已有版本变更时重新读取并显式提交。

平台页面展示「待核对」「可开放」「已开放」「已停用」和影响企业数。待核对时说明欠缺的条件，例如「尚未确认该型号可以按用量计费」。复用原价格维护入口和企业端切换对话框。企业只看到平台向自己开放且满足本企业用途的选项。已有选择保留其型号及来源显示，并复用停用或撤回提示。保存渠道和保存型号都不自动发出计费请求。联通及用量判定的证据由平台维护，管理界面不能通过勾选项绕过。

## 事实、权限与状态契约

| 事实 | 现有 owner 和接线 |
| --- | --- |
| 平台渠道与凭据 | `channelcredential` 的平台受控登记、权限和加密 Key。新渠道类型固定到 `https://grsaiapi.com/v1`，用固定供应商标识，与企业自有 GRSai 生图连接无关。后端识别可信 owner，浏览器不能提供地址、凭据 owner 或任意请求模板。 |
| 型号和开放 | `routeconfig` 的 `PlatformChannelScope(connection)`，在同一个 current/revision 中保存逐型号集合。按已注册的渠道类型严格区分新集合与现有 Mini 单型号载荷，禁止混合。 |
| 价目与点数 | 原价格、汇率和点数账本。平台供应商账户支付上游费用，消费企业承担既有参考价下的预留及结算。两款型号的价目按准确型号分别维护，哪怕数字相同。 |
| 用途、资格和执行 | 现有共享文本选模 → 平台发布、权限与价格资格 → 对应业务的模型定义 → 既有执行与最终外发门槛 → 原调用与点数记录。 |

型号集合使用当前全渠道修订号检查并发编辑，沿现有连接锁、发布命令指纹和回执。新引用使用独立前缀 `pmt-`，在前缀后拼接两段各 22 字符的 RFC 4648 无填充 base64url 编码，中间以点分隔，共 49 字符，符合现有 64 字符的引用上限。两段分别是 `uc-` 连接 UUID 和服务端用现有命令 ID 方法在该连接内生成的型号 UUID 的 16 字节表示。服务端拒绝非规范编码或错误版本，只读取对应连接的当前发布。目录、企业确认与发布锁共用同一解析器，新旧引用都锁定原连接。已有 `pm-` 引用仍按其原渠道类型解析。供应商型号保存为准确、区分大小写的不可变标识，连接内拒绝重复；更换上游型号须另加一项。

每项保存型号 ID、准确供应商型号、模型厂商及其价格型号、批准的接口配置与证据版本、价格 ID、已开放企业集合、型号执行版本、该型号的发布版本。新增、配置变化或原型号停用均只重算本项；实际变更的版本用本次发布修订生成，内容相同的项原样保留。执行版本只随该型号执行配置变化，发布版本还随其开放集合变化。型号引用含稳定 ID 与执行版本，资格摘要读取该项发布版本及实时凭据、价目和汇率版本。新增第二项时首项的选用引用及执行摘要不漂移。开放企业撤回后立即拒绝新执行。原引用的历史回读由原修订及调用记录负责，当前停用的型号无法借历史版本重新执行。

开通仍要求当前平台处于受信维护组织，具备现有平台管理及写权限；选择仍要求当前企业实时成员及配置权限。平台 Key 只由执行端解析，不进入企业投影、日志或回执。并发发布、切换和 Key 轮换沿现有连接锁及最后外发资格检查。已经发出的原请求按原冻结版本完成归属和结算，停用、撤回、改价或更换 Key 均不重新发送。

## 接口与计费的发布条件

- **请求和模型**　已批准接口配置对应一个确定路径、非流式同步文本、单结果、原用途系统约束和有界输入、输出、请求体、回包及 deadline。使用供方明确支持的字段和推理档。Responses 要求供应商遵守包含推理 token 在内的 `max_output_tokens`。管理员只能将准确型号关联到与它匹配、已有证据的配置，不能仅凭供应商目录或 HTTP 成功启用。
- **用途**　企业文本类别适用范围及全部当前已启用用途的资格按[平台渠道主合同](platform-model-channels.md)确定；本多型号增量对每个独立型号/发布引用核实真实协议、用途限额和适用价目。缺证据、超预算或不满足该用途输出合同不得开放；合成企业验收不能代替拟开放企业核验。
- **计量**　沿用 `reference-text-totals-v1`。Responses 从原始 JSON 的 `usage.input_tokens`、`usage.output_tokens` 及 `usage.total_tokens` 提取，字段须明确存在、为非负整数、在预留边界内且总和一致。推理 token 已含在输出总量中，`output_tokens_details.reasoning_tokens` 不重复计费；有分项时可核对它是否落在输出总量内。使用已确认的准确响应型号或受信的确切映射，不接收响应临时引入的别名。任一计量字段缺失或自相矛盾时，不按零用量、不重复派发，沿用原调用状态及恢复处理。
- **参考价与预算**　按照[当前批准的厂商参考价](eino-model-admission.md)继续估算企业点数。对两个首批型号使用 OpenAI 官方短上下文标准输入和输出价及已发布 FX，现有总量估算不应用缓存折扣。GRSai 公开价是平台向渠道支付的成本线索，单独区分，不能作为客户参考价冒充 OpenAI 来源。现有价目 owner 仅对新受控渠道扩大连接适用性，必须精确匹配平台连接、原型号、计量策略、厂商来源、区域和标准同步用途，发布及执行使用同一条精确查价条件。沿用用途费用上限和点数上限，分别核算受控通道成本与企业点数预留。超限时拒绝开放，不扩大既有预算，也不通过截断额度继续调用。
- **失败与恢复**　保存草稿可以先于供方核对。实际开放前，平台已保存有效 Key、已知且可执行的型号配置、有效价目和汇率、全部作用域资格及开放企业必需。调用开始后原键、原预留、当时的准确型号和价目必须保持可追溯。对完整回复继续执行原业务输出校验。`incomplete` 有可信用量时走现有「已观察用量但业务失败」分支，保留并结算已发生用量，内容不进入下游，即使部分正文看似完整。外发超时、响应缺失或无可靠用量时保留原状态机及未知结果，不自动重放、不自动换模型、不另建恢复任务。

## 验证与准入

1. 在一个构建、同一条渠道和一份合成 Key 下，经正常管理入口添加两个型号，分别开放。第二个型号操作不改变第一个的引用，原选用企业继续可使用第一项。
2. 分别校验两者请求的型号、规定字段、输出/输入预算与计量，验证各启用业务接收预期输出。储存稽核针对同名异渠道、不同报价、缺字段、超过限额、丢失响应、撤回与轮换。
3. 使用现有测试覆盖连接与型号的并发编辑、单项停用、跨企业隔离、旧 Mini 选择及原回执回读。最终执行正常必需检查，实机及费用记录单独验收。
4. 公开文档确定隔离实现的协议、参数和用量口径。隔离实现已获原准入，实装入口见末节；真实开放按原 Issue 和实际资格单独核验。真实开放时分别确认两个型号在 GRSai 的同步结果、确切返回型号、实际输出限制、完整用量和适用扣费；此前仅允许在隔离环境使用合成凭据和响应。当前真实调用、实扣、部署均为 NOT_RUN。

本稿沿用当前运行事实和所有者，不迁移现有记录。本批没有旧系统迁移或退役事项。正式业务代码须在执行 Issue 记录独立复核并达到 IMPLEMENTATION_READY 后开工。

### 第二轮复核记录（补充 Responses 公开依据前）

[原复核阶段](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/ai/configurable-text-models-design.md#L63-L67) 的 Backlog 状态已由后续隔离设计准入替代；49 字符型号引用及原 64 字符限制、参考价与渠道成本分离、准确真实协议/计量证明仍有效，不因此获得生产资格。

### 真实开放前需核对的事实

按 GRSai 全球节点上的 `gpt-6.2-sol` 与 `gpt-6.1-sol`，核对非流式纯文本请求的去密真实回包、实际输出上限（含推理）、触及上限状态、响应型号、请求标识及输入/输出/总用量。渠道费率和实扣须与现有平台侧参考点数区分。此处是实际开放所需证据，来源可以是适用的样例证据或获单独授权的验证。

### 离线验证记录

原 [引用、独立价目及结算原语隔离试验](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/ai/configurable-text-models-design.md#L73-L80) 与 [Responses SDK 模拟传输试验](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/ai/configurable-text-models-design.md#L82-L88) 分别通过；后者为临时 SDK v3.111.0、两个型号各 7 个合成用例，不是实际 GRSai 或完整业务账本证明。真实供应商、部署和用户验收仍按准确 Issue 证据，正式实装 SDK 见下文。保留缺失/矛盾/超限计量不能直接结算、一次发送及不重复计算推理用量等原安全边界。

### Responses 隔离验证记录

见上方固定历史链接；不将 SDK 试验依赖版本当作生产依赖。

### Responses 增量复核结论

独立复核在 `ab59f7189` 上核对当前设计与 14 个模拟用例，确认 Responses 公开规范足以解除隔离实现的接口依据阻塞。无新增阻塞。执行 Issue 记录实际范围与复核后，可以对隔离实现标记 IMPLEMENTATION_READY。

按现有发布和执行资格做验证。真实渠道默认不能外发，须由后端认可真实且匹配准确渠道和型号的证据。管理员保存草稿、选择型号、运行模拟测试或部署程序本身都不形成此资格。截断但有可信原始用量走现有已观察用量的业务失败分支；计量缺失、矛盾或超限保留原预留。真实渠道上限、响应身份和计费仍属于开放条件。

### 隔离实现接线

平台 GRSai 文本注册使用原 Run DB 准备命令的 `platform-grsai-text` 目标。此目标只在独立授权的库上扩展已知模板约束。未准备的环境不显示此渠道的创建选项。

`modelRoutePricing.platformTextEvidence` 是服务启动时读取的受信部署侧核验材料。记录同时匹配连接、准确型号、本次 Key 的版本和已覆盖的文本用途。源代码、软件默认配置、公开目录和前端表单均不携带任何真实型号的核验材料。更换 Key 后必须核对新版本。对两个已核对型号，管理员可在一个运行中的构建和一条渠道中分别配置价目与开放企业，第二个型号不改变首个的调用身份。

实装选用官方 Go SDK v3.42.0。当前请求需要的 Responses 字段及接口均可用，避开 v3.111.0 带来的无关 AWS 依赖升级。数据落在现有渠道发布修订及调用账本内。
