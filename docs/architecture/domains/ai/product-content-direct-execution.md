# 商品内容原生执行和直接结算

| 项目 | 决定 |
| --- | --- |
| Design Basis | Independent Architecture，当前待独立复核 |
| 固定审计基线 | 43222aac56d4a5b47f63d56157d02c8e99679801 |
| 产品决定 | [#1781 删除导向整改](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781#issuecomment-7650594262)、[#1795 原生 ADK 方向](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)、[#1783 实际上下文管理](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1783) |
| 事实归属 | Workbench/BusinessTask 管原业务请求和确认。#1795 的 ADK/Review 管执行、工具与提案。#1781 的 AI Capability 管发送与 Invocation，Resource 管企业扣费和原回执。RouteConfig 管当前模型、价格和渠道；#1735 渠道 owner 提供实际付款主体依据 |
| 本轮 | 设计及隔离基线。获 IMPLEMENTATION_READY 后在已准入范围动代码。真实账户启用、部署、旧实例和历史账务动作分别授权 |

## 用户结果和交付边界

用户在普通 Chat 选择已保存商品、描述想生成的内容。应用按原商品与语言约束解析请求，必要时澄清。用户确认原业务意图后，现有 ADK 读取所需授权资料、生成建议并进入原 Review。提交执行需要业务权限及账户可用余额；非法、无权或没有余额的请求在发送前停下。合法新调用按可信实际用量后结算，无新费用报价、预留、冻结、占用、释放或默认任务费用授权。用户明确设置的消费上限必须沿现行授权 owner 生效，未知计量时不得当作有剩余额度。模型上下文和输出容量、deadline、并发和原业务确认维持各自语义。

首个闭环以普通 Chat 的已保存商品标题作为正常入口，用同一接缝推广至当前已开放的商品内容能力，包括卖点等已具业务合同的字段。确认、来源、任务、待审、人工采用均沿原 owner。项目步骤、自有商品、受控核验和计划任务逐个核对当前业务边界，每个被迁移入口最终只保留一个新发路径。研究、选品、诊断、商品视觉和刊登列入同一架构的后续迁移或调用影响范围。已有确定性操作直接执行；Choice、管理探针和视觉的对外启用范围以原各自授权为准。#1976 暂停接线，其草稿 wire 和历史试验仍可追溯。

## 基线到实际 wire

| 路径 | 基线证据与问题 |
| --- | --- |
| 普通 Chat 的标题 #1996 | [messages、确认和原读取](../../../../internal/app/httpapi/ai_workbench_routes.go) 进入 [workbenchPlanner](../../../../internal/app/httpapi/ai_workbench_application.go) 和 [product_content_native](../../../../internal/app/httpapi/product_content_native.go)。#1996 已证明正常 HTTP 经原 Review 的原生直扣。主线的 nativeTitleSendPolicy 仅测试注入，正常启动没有获得该发送器。native title gate 绑标题、采集和窄请求形状。 |
| 普通内容及确认后卖点 | [acceptDirectContent](../../../../internal/app/httpapi/ai_workbench_direct_content.go) 仍依赖 [估算](../../../../internal/app/httpapi/ai_workbench_estimated_text.go) 和 [普通 Workbench 路由](../../../../internal/app/httpapi/model_route_runtime.go)。后者在 confirmedChatSellingPointsKey 上调用 [QualifyConfirmedChatSellingPoints / QualifyConfirmedChatVerification](../../../../internal/integration/aicapability/routeconfig/bailian_confirmed_chat_selling_points.go)，以 UsesEstimate、旧短任务核验和专属价格、固定业务版本改写模型资格。业务 scope、审批与实际发包资格在此耦合。 |
| 实际原生 wire | [OpenAI Eino WithTools 与 SDK](../../../../internal/integration/aicapability/einomodel/native_product_content.go) 和 [百炼 Responses SDK 标题](../../../../internal/integration/aicapability/einomodel/native_bailian_title.go) 发送真工具和结果。百炼标题固定工具是 strict function，现有终稿校验发生在本地，旧卖点确认也未证明新 strict 输出格式。项目卖点的 [responsesTextFormat](../../../../internal/integration/aicapability/einomodel/responses_text.go) 走独立冻结合同。 |
| 实际发送与入账 | [component.go](../../../../internal/integration/aicapability/einomodel/component.go) 的受管 RoundTrip 守卫核对实际序列化请求。现有 [native_content_executor](../../../../internal/integration/aicapability/einomodel/native_content_executor.go) 可走共享 Claim 与直接结算。原 [Claim](../../../../internal/aicapability/store/shared_platform_dispatch.go) 和 [Resource 实耗直扣](../../../../internal/integration/orgresource/model_invocation_direct_settlement.go) 已各有事实 owner；现有账务业务操作 ProductContentDecision 足以覆盖合格的新内容子类型。 |

## 公共接口和唯一调用链

业务使用现有 ADK Runner、ChatModelAgent、ToolCallingChatModel.Generate/WithTools、中断恢复与持久化 checkpoint。业务只描述当前能力所需的消息、真实工具、可选输出 Schema、上下文约束和确定性结果校验，并携带由服务器冻结的原 scope、operation、请求身份及 deadline。业务代码不选供应商、定价或预算，也不构造扣费身份。

#1795 消费一个入口。优先将现有 native content Executor 的单次 Generate 演进为接受上述原生消息和能力要求的现有 Eino model 接口，替换标题专属回调。每次实际模型调用由同一入口解析当前 credential/adapter/能力资格，决定 wire 发送形状，将可信终态及原 Invocation 引用返回运行层。业务校验器只判断用户结果和来源，结果无效时仍结算可信实际用量。已有 Workbench/Resource reader 继续提供原请求和原回执；不新增账务查询协议、账本、请求队列或 Harness。

- **模型资格**由 RouteConfig 与现有 adapter 按模型、protocol、特性、schema/工具 wire、endpoint 和适用凭据修订、用量映射和当前价格证据共同约束。业务提供能力要求，统一资格不派生每个字段专属 route、模板资格或收费档。输出 schema 需要格式、支持的真实 SDK 表达和协议证据；当前标题、短核验、供应商示例及 SDK 替身均不能代替新 schema 的真实供应商资格。原价格用于可信用量结算，作为发前 authority 的一部分，其版本冻结进原 Invocation。未知模型容量或可信计量映射缺失时停止该路径。
- **身份及发送**由现有 adapter 在最终消息已缩减、真实工具配对和发送体已序列化后建立原输入摘要。使用原业务键/Run 模型回合键。沿现有 ADK 内存状态保留 pending Invocation 键，只有已确认未发送才清除。持久化防重及回查沿下文，键绑定租户、操作者、成员、原任务、模型/协议/价格及实际 wire；同键不同绑定拒绝，已有全局键与认证 scope 不匹配时只返回不透明冲突或原态未知，不暴露其他成员回执或误报可重试暂忙。复用 component 的真实 RoundTrip 守卫，在请求身份、endpoint、SDK wire、实际容量、最新权限、账户余额和付款主体检查通过后才 Claim。SDK 自动重试和重定向不能越过一次发送界限。已 Claim 后还须保留现有同账本原键确认和最新授权检查；仅在能够证明未交给底层传输时以原键明确未发。
- **共享发送门**在原 PostgreSQL 付款账户事务锁中先核原键，再用 current 回调重新检查生效授权、路由及余额，然后检查同付款人跨别名/租户在途、待结算、可信滚动实耗和并发。每个实际平台付款主体都走同一门，对未明付款主体、未覆盖可新发入口或旧未决无法衔接的账户关闭真实入场。停新发后，合法已发调用继续入账。并发或阈值检查不持有资金，不依赖业务命令写锁。#1795 不实现账户锁或另建付费门。
- **结算**复用原 Invocation terminal/settlement_due_at 和 Resource 事务。首片客户实扣按原余额和成员授权封顶，显式上限按下文处理；账户不可为负。可信供应商实耗完整保留，受控差额归平台。原键/相同摘要原子幂等，包括零实扣原回执。可信失败与无效输出照实入账，BYOK 记录可信实际用量、零平台点数扣减。具备可信终态的结果由原账本恢复入口清算；回执 ACK 不明只按原键读回。已交传输或 Claim 落盘结果无法确认、无可信 Usage 时保留 UNKNOWN，禁止 SDK/业务任务改键补发、假造用量或自动释放旧预留。
- **上下文**用实际模型窗口及独立输出容量作边界。上下文充足时原样发送。#1783 在现有 ADK middleware 选用 v0.9.21 的 reduction 适用能力，优先保留有效工具结果、SKU、用户约束、事实来源和工具关联。在发送前核实最终 payload，无法安全适配时确定未发。默认不调用摘要模型，不启用另一个 offload/记忆事实源。是否需要整理取决于模型实际窗口，而非费用阈值。

上游复用依据以 [go.mod](../../../../go.mod) 固定版本为准。Eino v0.9.21 的 [原生 model 接口](https://github.com/cloudwego/eino/blob/v0.9.21/components/model/interface.go#L89-L103) 和 [ADK Reduction](https://github.com/cloudwego/eino/blob/v0.9.21/adk/middlewares/reduction/reduction.go) 已提供编排及中间件，许可证为 [Apache-2.0](https://github.com/cloudwego/eino/blob/v0.9.21/LICENSE-APACHE)。继续复用仓库现有 OpenAI Go SDK v3.73.0 的 Responses DTO 和 Eino model 适配，不重新实现 provider 协议。项目增加的工作限于现有公共资格、真实发送前商业授权与原账本差异。



### 进程中断后的原号回查

基线 ADK 在内存先写 pending Invocation，最终才提交 Run CAS。原持久 Running claim 会阻止再发，但在 SDK 交接后、ADK 落盘前崩溃时，最终 checkpoint 可能没有这一轮键。因此本切片明确复用持久原 Invocation 作为发送和账务权威。Workbench 先用当前用户和成员授权读取原 BusinessTask，核对冻结操作者和持久 Run 绑定，AI Capability owner 在同一主库用已有 business_task_id 索引，按原租户、授权成员、Run、用途和任务做有界只读回查。返回该 Run 的真实 Invocation 键和已知状态，查不到或范围不完整保持待核实；不可借此开放跨成员读取。不从当前消息、未保存的 Step 或尝试次数推算新键。现有按 Invocation 原键的 Resource 回执和 recoverer 继续使用，回查只扩充原读取路径。

中断在 Claim 前且没有原确证时，原 Running fence 保持停止，不把空查询解释为确定未发。Claim 提交结果不明、已交底层但缺可信用量时沿命中的原键 UNKNOWN，不再次送给 SDK。可信终态已记而 Run 结果未持久化时，按原键补结或读回原实扣，原业务入口显示结果待核实或未能恢复，不重建模型结果、不代建待审、不自动补发。若确有原持久业务提案则照原身份读回。验证用已有原运行/账本故障夹具在首次及工具后续轮分别覆盖网络交接后进程中断、终态 ACK 丢失且未完成 Run CAS，确认能从原任务查到原调用并且重启／重放均零补发。

### 显式消费上限的首片边界

现行 Resource 直扣在同一事务取实际用量价款、当前企业余额及原成员月度授权余量的最小值，现有事务未读取额外的用户／任务／用途累计额度。首个隔离切换只接受原 owner 明确证明没有额外显式消费上限的合成平台点数配置。BYOK 首片只作为现有独立用量路径的回归，接入公共新路径时仍由原自有渠道 owner 保留可信计量与零平台实扣。应用预检及共享锁内现行授权都须验证该事实；有额外上限、缺值、权威不可用或资格变化时，新路径发送前拒绝。仍需依原合同处理的已授权使用场景不划入这个切换，保留原记录回读及受控处理；同一已迁移入口不得在超限时转入旧发送。该限制是首片的验收和入场边界，产品目标仍保留用户主动选择的上限。

后续纳入已有显式上限的入口时，原授权 owner 须明确其作用域及原键、累计余量、撤销、结算并发和 UNKNOWN 的既有合同。先证明最终结算可以在原 Resource 事务原子执行封顶并按原键幂等，不跨用途占用资金；可用余量耗尽暂停新发送，合法已发送调用可信用量仍完整记录，客户实扣封顶，平台留差额。存在跨 owner 原子性缺口时，只暂停该适用入口沿原设计准入处理，不能用发前比较或冻结金额代替，也不引入第二限额、预算或资金系统。

## 符号清理与历史闭合

| 符号/文件 | 最终行为与删除证明 |
| --- | --- |
| validConfirmedChatSellingPoints、QualifyConfirmedChatSellingPoints、qualifyConfirmedChatSellingPoints、BailianConfirmedChatSellingPointsEvidence、ConfirmedChatSellingPoints 配置及其 runtime copy | 以协议/能力资格替代新请求的专属派生，删除仅支撑该派生的 Evidence 校验、fixture 和现行文档段。沿 platform_responses.go、platform_channels.go、currentapplication/model_route_pricing.go、runtime.go 检查所有引用；确认启动配置、私有候选的迁移归属再删运行配置字段。冻结历史值从原任务/Invocation读回。 |
| QualifyConfirmedChatVerification / BailianConfirmedChatVerification.Validate、confirmedChatVerificationKey、ai_workbench_confirmed_chat_verification.go | 识别实际专用核验授权入口。原授权核验若仍有消费，仅由该原 owner 维持原已发送请求的回执核查；任何后续付费核验需自己的已准入公共路径。普通入口去掉该专属资格前置，保留原权限及幂等。已停止新发且无读者时删除专属发包接线及仅为它存在的报文估算。 |
| nativeTitleSendPolicy、isolatedNativeTitleAvailable、NativeTitle/NativeTitleContext、ValidateTitleTerminal、acceptNativeTitle/prepareNativeTitle | 公共入口移出标题专属控制。已有采集标题支持的合法用户路径与读取资料工具成为第一条切换验证，标题的确定性输出检查留业务。若历史 RuntimeADKNativeTitleV1/UsesNativeTitleExecution 仍用于原冻结请求/确认或回读，保留准确版本读法，不让该版本再选旧新发机制。 |
| acceptDirectContent、proposalGenerationLimits/authorizedBudgetStartRequired、TaskBudget/BudgetVersion/TextProfileSnapshot、estimateContentDecision/Content Quote | 对已迁移的新内容请求去除报价、费用前置和旧派发分支，冻结业务限制与当前模型资格，不冻结默认任务费用。Quota/Reserve/Release 公共函数和全局 UsesEstimate/TextCapacityEvidence 还有旧原账务、Skill/Project Plan、其他业务入口；逐个割除新发消费者，清完引用才删除旧接口、写分支与测试。已有 TextProfileSnapshot、原费率、TextEstimate、原 reservation ID 与直接结算版本继续被历史 reader/恢复核对消费。 |
| 旧 Action JSON 选择、合成 tool_calls、业务专属解析桥与重复执行测试 | 新内容全部走 ADK 原生工具和真实 provider wire。原已冻结 checkpoint 的只读解码、人工审核和原请求恢复保留到原消费归零。测试保留能够发现真实权限、账务、工具和输出回归的部分。 |

每次删除以固定父树和改后树对照，附源码/装配/配置/前端/BFF/路由/测试和文档的符号引用、原数据 reader 仍能读取的证据，以及同入口零发送旧路径的负向证明。复用现有的 recoverer，不新造结算作业。已有已发/UNKNOWN/未结算和旧预留只沿原 Invocation/Resource 和原号结算，不能改写版本、重跑模型或用超时推断零扣费。未被认领且只有旧派发路径的原命令保留可见原状态，按已有安全失败/重提规则处理；遇无适用合同的情况停该入口切换，不能静默以新流程接管已有用户确认。历史保全和删除判断各以实际读者或活跃生产者为证。

## 按正常入口验收

| 原入口 | 必须在相同边界获得的证据 |
| --- | --- |
| 普通 Chat 已选采集/自有商品，messages、提案 GET/确认、任务、Review | 用网页真实等价报文，零先跑旧规划或报价；合法选品、身份和来源准确；必要时通过 provider 原生工具补读，原确认只执行一次。隔离 PostgreSQL 实耗直扣、重复键同回执、零预留/释放/占用、业务权限及成员撤销。产品字段或场景不以内置标题 fixture 永久限死。首片现有来源用 TestNativeTitleConfirmationUsesWorkbenchAndDirectLedger 与 TestNativeBailianTitleConfirmationUsesWorkbenchAndDirectLedger 定位。 |
| 原项目步骤、自有商品、确认后卖点、计划任务入口 | 按原任务和冻结范围列实际 Open/Closed 的消费者；每个实际切换的生产者都有正向正常入口和旧发送零调用，原任务/Review/定时幂等、语言、SKU、来源及本业确认正确。原本仅核验的路径保留受控范围，已有原键读回回归。 |
| 模型 wire、上下文和失败恢复 | 合成 SDK 传输捕获完整请求与返还用量，验证 tools、assistant tool_calls、tool messages、strict schema wire 及容量。小上下文原样；压力版本实际 payload 减小且保留关键事实。反向测授权漂移、同键冲突、共享账户两副本竞争、余额归零、差额、BYOK、可信失败、缺 Usage、Claim/结算 ACK 丢失均满足唯一实际发送与原键恢复。 |
| 普通 /intent、合格 /turns、商品详情图片、管理核验 | 保留 Choice 无 Agent Run 的零实扣/UNKNOWN 原回执；原图片 Worker 暂忙等待和一张获准补图；管理核验平台用量不产生企业点数，未认领 Busy 与结果未知区分。调用矩阵用实际组合入口覆盖同付款账户竞争和隔离配置，原未装配生产路径继续按原资格关闭。 |
| 其他 Product Agent / 刊登 | 研究、选品、诊断、图片判断和刊登使用各原合法入口的有界回归。会写业务的操作保持其原批准要求。新发生的模型边界共享资格、发送与结算，纯读取和确定性刊登不为统一而引入模型。 |

分批交付以独立用户结果为界。先用普通 Chat 通路交付原生工具加原账本直扣，然后迁移同合同的现存内容生产者并移除对应旧路径，最后根据引用清理共享的旧写入能力。部分隔离通过不等同全部迁移、正式付款账户准入或真实业务验收。阶段准入允许在替身与任务独占数据库完成代码、装配和验收，实际付款主体仍保持关闭。评审应检查实际资格证据、最终 SDK 发送、原账本状态和至少两条受影响路径的合成组合，关注资金错归、权限混用、重复外部副作用及用户无法完成核心路径。
