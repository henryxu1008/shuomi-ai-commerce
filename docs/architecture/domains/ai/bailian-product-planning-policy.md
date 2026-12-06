# Qwen4-Max 普通商品规划与项目步骤的执行策略

- 执行 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) · Independent Architecture · `NOT_READY`，待独立架构复核。
- 调查基线 `2840c76d677cca38ad70d0cc767b68b9675351b7`。关联 [#1735](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1735)、[#1761](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1761)、[#1783](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1783)。

## 用户结果与既有决定

企业成员在普通商品会话或项目的当前商品步骤提交需求后，沿原入口得到可确认的方案或澄清问题。两条路径对同一型号的固定回执使用同一份版本分类，避免目录、报价和发送各自解释同一版本。方案仍待人工确认，确认后才走已有商品内容任务与审核采用。

本切片只收敛四个既有商品规划版本的分类及调用方消费。范围依据 [Qwen4-Max 用途准入](bailian-qwen-purpose-admission.md)、[商品规划与技能输出](bailian-qwen-business-output.md)、[项目中心](../workbench/ai-workbench-project-center.md)及 [#126](https://github.com/henryxu1008/shuomi-ai-commerce/issues/126)、[#130](https://github.com/henryxu1008/shuomi-ai-commerce/issues/130) 的调用治理。适用原威胁边界：企业与成员隔离、选中商品及步骤权限、路由与凭据准确绑定、预算与发送守卫、同键仅认原调用。用户文本、历史、商品内容和模型输出均无权授予业务权限。继续由模型提出建议，程序校验结构、可确定的事实与来源约束，语义存疑由用户确认。

技能作者、已保存技能运行、项目计划创建、项目卖点的原路径作为边界对照。#1782 管失败信息，#1783 管商品输入取舍和更早的可执行性判断。模型或用途的新增与开放、调高额度、修改提示词或输入序列化、网关、自动换模及新增评审模型均超出本切片。#1735/#1761 的真实故障和验收仍由原负责人推进。当前设计工作限离线和架构复核。

## 当前用途与型号

| 入口 | 资格、格式与额度 | 业务归属 |
| --- | --- | --- |
| 普通商品会话规划，`qwen4-max` | 已准入非思考规划基础策略派生普通 v2。原普通 v1 对象含 `mode/assistant_text/goal_summary`。v2 固定 `mode/text`，文字 1–48 个 Unicode 码点。两版上限 2,400／400 Token，仍取更紧的原配置和预算。 | Workbench 校验普通范围、无店铺、所选商品版本、目标语言和字段。选有店铺或已准入配置较宽时沿原路径。 |
| 项目商品步骤规划，`qwen4-max` | 同一非思考基础策略派生项目 v2。项目 v1 与普通 v1 共用固定结构，项目 v2 与普通 v2 共用短回执和上限。 | Project Center 校验可进入的当前轮次、步骤及其版本。Workbench 仍冻结项目、选品与字段，保留项目名称、已有店铺背景和原商品身份。 |
| 技能草稿，`qwen4-max` | 窄非思考资格派生固定 JSON 对象，8,192／2,048；较宽的已准入策略沿原报文。运行已保存个人技能使用自身协议。 | Skill owner 维护原草稿、结构校验和人工保存。 |
| 项目英文卖点执行，`qwen4-max` | 已准入 medium，8,000／500；卖点、来源和待核实项采用各自数组。 | 原商品读取、Agent 事实校验和业务候选、人工采用、原步骤重跑各归现有 owner。 |
| 项目计划创建试用，`qwen4-max` | 独立试用资格及用途，非思考，`project_plan` 对象，4,096／1,024。 | 独立的项目计划草稿入口和授予范围。 |
| 官方 OpenAI Responses，`gpt-6.2-sol` | 已有平台渠道和各用途资格；普通 Responses 固定适配策略且 `service_tier=default`，上限取现有配置及用途证据。 | 对照真实已有适配器，继续由同一资格/报价 owner 校验，不引入千问短回执。 |

## 调用链与目录可达性

1. 静态目录由 `Config.modelRouteDefinitions` 组装用途锚点及显式绑定，经 `NewCatalog` 验证。平台渠道的 `PlatformChannels.resolveTextModel` 从用途锚点继承提示词合同和限额，以发布凭据、核验记录、当前价格和用途证据形成新的平台定义，覆盖适配版本为基础策略（符合短任务证据时为 `BailianShortBusinessPolicy`），不从锚点继承四个派生版本。之后 `SharedCatalog.qualifyDefinitions` 核查开启用途、价格和凭据，`SharedTextReader` 给出带路由修订的用途 Profile。
2. Workbench 的 `workbenchPlanner.admission` 先读基础 Profile，完成普通或当前步骤资格判断后传入服务端标记。既有 `OrganizationRouteResolver` 依企业、用途、非思考基础版本、限额和标记派生对应版本，新命令选 v2。准备请求及冻结命令时经 `einoplanner.Prepare` 生成原提示词、输入和报价，同时保留冻结范围、历史边界、商品选择和原 `ModelProfile`。
3. `workbenchPlanner.Decide` 按原冻结数据复算报价，核对商品、权限和项目门禁，经 `Executor.GenerateWithGates` 比较原报价、重新解析当前路由，核对账本预约和原调用身份。已有的 Responses 构造器和实际发送守卫共用固定格式。收到回执后，Workbench 继续使用原业务提示词、解析及方案生成；AI Capability、Resource 按原调用及用量结算。

静态不对称已用本地临时夹具验证。对相同合成 Profile，四版均通过正确用途的 `ValidRouteShape`，均不能借用技能用途；`NewCatalog` 仅显式拒绝普通 v2，另外三版的描述可进入静态目录。使用目录允许的静态连接 ID 时，`Catalog.Qualify` 会以该 ID 填充返回的 Profile，返回值过不了百炼要求注册连接的 `ValidRouteShape`。静态连接直接填平台注册 ID 时，四版均被 `NewCatalog` 拒绝。实际 `OrganizationRouteResolver` 另要求受管来源和平台凭据 owner。以上与平台发布只输出基础版本的源码核对一致，证据止于目录和运行门禁，未连接实际环境。四个版本字面量在当前仓库仅见代码常量及设计引用，未发现受版本管理的配置直接引用。

代码入口：[静态目录](../../../../internal/integration/aicapability/routeconfig/catalog.go) · [运行装配](../../../../internal/app/runtime/currentapplication/model_route_pricing.go) · [平台定义](../../../../internal/integration/aicapability/routeconfig/platform_responses.go) · [共享资格](../../../../internal/integration/aicapability/routeconfig/shared_catalog.go) · [路由解析](../../../../internal/integration/aicapability/einomodel/route.go) · [工作台接线](../../../../internal/app/httpapi/ai_workbench_application.go)。

## 最小设计

- 在现有 `aicapability` 的商品规划合同集中识别四个不可变版本。每个已知版本的分类给出普通或项目步骤、三字段或短回执、原固定格式。四版共用原规划用途与上限，沿用现有协议、型号、注册连接、用量映射和账单检查。未知策略只表示此分类没有命中，仍交给原用途自己的资格校验。分类由代码返回值提供，无配置副本和运行时注册。
- 静态目录按同一分类拒绝四个内部派生版本直接配置。平台发布继续产生原基础策略，在现有路由解析器中才按可信 Workbench 用途标记派生。派生仍只发生在指定的合格非思考基础路由内，普通配置较宽时维持既有行为。当前命令冻结后严格保留原适用版本；v1/v2 及普通/项目互不替换。短任务试用、技能和按字段派生的卖点路由继续用各自已有规则。
- 原 `QuoteText` 用分类核对普通/项目标记、规划用途及对应格式并维持互斥。Responses 适配器从同一分类取得原格式和范围，沿用现有固定参数、错误诊断、后端校验和实际传输防护。Workbench 只消费范围和回执代际来选原提示词、既有输入编码和解码器。普通/项目权限以及项目状态由原 owner 核对，分类值不赋予权限。现有依赖注入、`TextInputIdentity`、持久化表示和调用 API 保持原样。
- 静态目录拒绝旧的非准入描述会在启动校验时提前暴露配置错误。当前证据只覆盖仓库和合成夹具。未来启动候选若发现外部部署直接引用四个派生版本，应交当前配置 owner 核对原锚点和发布来源，再决定实际配置处理。设计不依赖重写保留实例，也不改变当前有效平台发布。

## 报价、冻结输入与 #1783

- 当前选型和硬限额以已按用途合格的 `ModelProfile` 为准，单看型号、版本分类或静态形状不能推断执行资格。Workbench 依实际范围和输入经 `Prepare` 获得准确的系统说明、提示词与冻结的 `TextInputIdentity`。非规划用途继续由各自现有 prepare/quote 路径提供输入。
- `QuoteText` 仍用该身份、冻结 Profile 的摘要、原系统说明与提示词的序列化信封生成 `InputHash`。这四版仍按模型可见的系统说明和提示词 UTF-8 字节、原固定格式字节及 1,024 余量估算输入；完整信封及格式另受请求字节上限约束。SDK 实际请求继续走更紧的守卫和原 128 字节余量。估算可用于判断所提供输入的上限与金额，不代表供应商实际用量，不给尚不可知的后续文本承诺精确点数。
- #1783 可以用已限定且重新获授权的候选输入，调用原准备/报价路径，比较 `ErrTextInputLimit` 及原成本上限；预检仍受派发时的资格、有效期、当前权限、配额和原账本约束。已冻结命令按原历史截止位置、版本、范围和选择重建；输入或身份变化走原新命令/确认处理。已存在记录按原键回读。等价验收比较完整 `TextQuote`、精确发送字节和原输入身份，不能只比较结构化格式名称或累计 Token。
- 商品、来源、目标语言和字段、原批准的商品版本及项目修订由各业务 owner 持有。#1783 可在其获批范围选择哪些信息进入新输入；四个现有版本的历史编码、提示词、摘要、价格版本、字节与 Token 上限均保留。

## 授权、状态、失败与恢复

原工作台同键按企业、actor 和会话回读，异载荷沿原冲突处理。待处理命令复用冻结的调用 ID、路由版本、输入哈希和期限；同一调用由原账本原子认领。发送前执行器再次校验当前企业/成员权限、有效配置、同一凭据与价格、原预算与并发准入。项目步骤使用已装配的当前轮次/版本门禁。权限撤回、步骤暂停/停止、范围变化、凭据轮换、价目变更、超限或报文不符仍按原入口拒绝发送，已经写入的明确未发送记录按现有规则处理预留。

一个获准请求仍最多一次实际交接，成功输出依原校验生成待确认方案。结构失败有可信用量时仍按原记录结算一次。超时、丢失应答或无法确认是否发送及用量仍由原 executor、Workbench 原命令回读及账本处理，保留原 UNKNOWN 和预留。取消、并发与重启不引入新的状态转移、事务、补偿或后台重发。未新增持久化、运行依赖或外部动作。Legacy decision 为 N/A，v1 仍是当前冻结请求事实。

## 离线证据与实现验收

- 原会话已执行 `TestBailianProjectPlanPilotFreezesPurposeAndPrice` 与 `TestEinoSharedCatalogNativeReferencePriceUsesTheSameQualificationOwner`。复用为试用用途隔离和共享资格 owner 的证据。当前 main 另通过 `TestBailianProjectStepFitsPlanningBudgetWithExistingMessages`、`TestBailianBusinessPlanningFitsTwoMessagesAtExistingLimit`、`TestBailianBriefProjectStepDecisions`、`TestBailianResponsesExecutorSettlesFinalUsageOnce`，以及上文不联网的临时目录夹具。
- 实施先用既有目录夹具捕获三个版本误入静态目录的回归，核对四版只可按原条件内部派生。复用现有普通/项目、v1/v2、Responses 及 OpenAI 对照夹具，覆盖完整报价、请求、解码、普通/项目差异、错误用途、撤权、超限、用量已知失败和 UNKNOWN 同键不重发。按实际修改路径补最少缺口。
- 复用 HTTP 现有商品/项目测试覆盖原待确认与澄清结果、当前步骤与权限、原版本/同键和原结算。真实供应商、运行配置和产品试用为 NOT_RUN。实际实施仍需独立复核和必需 CI，真实试用继续依 #1735/#1761 原授权。
