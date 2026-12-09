# 智能体模型调用的动态预算

**Design Basis：Independent Architecture。状态：NOT_READY。** 执行 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)。现状基线 `5b40deb524b4bcdbcb1ef1e5ae4335472182254d`。沿[事实边界](../../project-boundaries.md)、[AI Capability](ai-capability-platform.md)、[授权内执行](agent-authorized-budget-execution.md)、[单次模型预算](dynamic-text-budget.md)和[任务余量](workbench-task-model-budget.md)。

## 用户结果与范围

从会话、项目、商品资料或现有智能体入口发起任务后，服务端根据实际输入、模型核验和剩余预算决定这一次能发送多少。卖点条数、商品和版本、限定语言、内容长度和输出结构沿原业务校验。旧的 384、每条乘数、固定规划区间以及供应商试点业务限额不应继续成为新任务的 Token 分配规则。保留经核验的输入、输出、上下文和报文边界，保留原账户、用途、任务配额、时间及调用次数守卫。聚合费用在现有授权内执行，页面沿原任务状态、实际用量和账单读取，不恢复逐次报价或费用确认。

范围覆盖当前可派发的所有受管文本与图像理解调用，包括智能体节点、接续、定时、工具结果送回模型和独立模型命令。核验探针固定一个小请求，保留为渠道发布证据。出图、图片张数、外部搜索 API 次数、外部商品写入、登录凭据 Token、用途开放及平台费率变更各有原合同；业务功能、权限、调用用途不因本次预算改变而扩大。

## 发送入口及旧规则

| 当前调用链 | 现有规则及处理 |
| --- | --- |
| 普通商品、项目当前步骤的规划与标题、描述、卖点生成 | `ai_workbench_application.go`、`ai_workbench_dynamic_text.go`、`einoplanner/planner.go`、`agent/einomodel/content_preflight.go` 与 `model.go`。移出固定 128–768、每条 96–384 的区间与按目标字段设分配的分支。实际单条卖点有 384 截断和同一配置输出容量 500 的证据。项目条数的业务校验保留。 |
| 百炼用途及派生试点 | `aicapability/bailian_project_plan.go`、`einomodel/route.go`、`agentconfig/scoped_content.go`、`routeconfig/platform_responses.go`、`bailian_description_pilot.go`、`bailian_project_plan_pilot.go`、`einomodel/responses_text.go`。核对结构化规划 2400/400，卖点派生 8000/500，短描述规划 2700、生成 6500、输出 300，新项目方案 4096/1024，技能编写 8192/2048。新派发只读同一已准入用途的独立能力和当前授权。限定价目或小范围资格没有更宽的独立证据时，按渠道现有流程补齐，不能把历史常量改名搬进配置充作核验。原动态卖点与旧派生协议分开检查可达性。 |
| 显式店铺选择、会话意图、技能草稿与生成、新项目方案 | `einorouter/router.go`、`ai_workbench_application.go`、`ai_workbench_skill_authoring.go`、`ai_workbench_text_skill.go`、`ai_workbench_project_plan.go`。旧报价以完整型号最大输出预留，应用层和启动装配若干入口还要求整档模型容量塞进任务限额，移到实际请求预算。独立命令继续单次授权，进入商品任务的意图和规划须按该轮真实归属消费同一预算。 |
| 直接标题、通用 Agent、内容、刊登素材、调研、选品、诊断 | 直接标题 ADK 和普通 Agent 经 `product_agent_application.go`、`agent/einomodel/model.go` 和 `Executor`。模型轮次以 Run 剩余预算拟合，不以配置中的整个型号最大输出作报价。旧运营标题试点单查 `product_agent_title_pilot.go`、`product_agent_title_pilot_operator.go` 和 `title_pilot_wire.go` 的 16384/2048、签名和读回。若运行开关仍能派发，迁移或退役入口须有等价可用的当前标题路径。 |
| 会话图片问答、自有商品录入、商品图片分析与出图前的理解 | `ai_workbench_image_questions.go`、`own_product_intake.go`、`image_analysis_model.go`、`aicapability/single_image.go`、`chat_images.go`、`agentconfig/image_analysis.go`。输出动态分配。输入仍需要精确绑定图片内容、分辨率或厂商可证明的图片成本上限。区分每张图片的计量上界和旧业务分配，不能用文本字节估计替代图片计量。出图自身沿原图像计价。 |
| 定时执行、工具后的模型继续、请求恢复 | `aiworkbench/scheduled_budget.go`、`ai_workbench_estimated_text.go`、`agent/budget.go`。定时策略有独立授权，校验每次执行的真实剩余。被调模型的工具走其实际受管入口，外部工具结果回到 Run 的实际输入，不获得新配额。恢复复用已发事实。 |
| 非 Responses 与渠道分支 | `Executor`、`einomodel/component.go`、`purpose_wire.go`、`googleinteractions/text.go` 的正式出口。OpenAI Compatible、Qwen、Claude、Gemini、Interactions 按各自模型与用途传入有效输出，并验证实际发送字段及冻结输入；Responses 继续使用 `max_output_tokens`。旧非动态分支将 profile 最大输出直接下发，需要分别走可核验的新接缝，不能通过改业务常量假作全覆盖。 |

`platform_responses.go`、`route.go`、`component.go` 中跨用途的认证范围（例如部分 Responses 配置最大 4096）、接口输出最低 16、模型/端点真实容量、全局防溢出和解析字节限额须逐项归因。已经发布的认证范围不是厂商实际容量证明；扩大认证范围须有同端点独立资格。任务配置中的累计额度、权限和企业额度是授权边界，同配置下每次只能用剩余。#1856 未纳入的非估算分支会在 `generationLimitsAfterPlanning` 重新读整档 `config.Limits`，估算 `ModelCalls=1` 只限制当时批准的手动单次生成和风险预留，不能用来证明所有入口共享任务预算。

## 计算、事实归属和装配

- **RouteConfig** 沿现有资格查组织、凭据、渠道版本、端点、精确模型、操作、协议、能力及价目。区分模型认证输入/输出窗口、发送安全界限、原价格覆盖以及本次授权。严格输入上界须覆盖实际 system、prompt、schema、工具和图片，并分别证明上下文及计费口径。现行估算只适用于已经开放的风险策略。只有观测统计或旧试点常量时能力未知，不能据此承诺更宽范围。
- **原任务 owner** 提供和冻结授权，不从客户端接收 Token 分配。Workbench 采用原命令、关联的意图/计划 Invocation 和确定的任务来源，每个逻辑任务只消耗归属它的调用。使用已有身份及父引用可证明时，从已结算事实扣除已用，未决占用不得当成可用；现有父引用无法证明归属时先设计相应接缝。独立命令保留自己的 deadline 与身份。Agent 以原 Run 的 `Limits` 和决策前 `Usage` 提供剩余，定时沿原授权记录和运行来源。上一阶段的有效总量与当前允许量取较小，不能刷新成新预算。没有归属关系的不同业务命令继续独立。
- **AI Capability** 继续在 `QuoteText` 形成有效输入与输出。输出选资格上限、上下文减完整输入、任务剩余 Token 减计量输入的最小值，再按适用的费用、点数和期限收敛。业务提供冻结的结构要求及可验证的语义交付约束；不将字段数、SKU 数、条数或提示词长度转换成新的经验分配。最低值来自协议或可确定结构的最小可行边界。严格/参考价复用原精确计价和 Reserve，估算只复用原批准的估算风险合同。已有固定价按原价的真实授权检查，输出以容量和任务余量约束。企业自有仅校验用途、时间、调用、Token 和适用成员资源授权，不制造点数、参考价或风险预留。两类输入计量和各约束由类型表达，不借用魔法零值。
- **原 Executor、Eino 和 SDK** 复用 Eino Model/ADK v0.9.21（Apache-2.0）和 SDK 已有请求参数。当前 Responses 的 openai-go/v3 v3.42.0（Apache-2.0）已提供 `MaxOutputTokens`，现有 Gemini、Qwen、Claude、OpenAI Compatible 组件和 Google Interactions 已有各自参数。Eino 支持调度及传输调用，不持有产品的用途、付款或预算授权。决策不增加 Eino 替代层、价格引擎或第二发送器。原装配把资格送到共用报价，生成、意图、定时等消费者只持自身业务输入与现有额度接口。在正式改各协议前核对该固定组件的真实序列化和许可。
- **Resource 和 Invocation** 继续持有原子预留、占用、结算、报文指纹及 UNKNOWN，不加第二账本。发送前校验相同组织、人员、版本、授权、实际 SDK 输入及有效输出值。余额读数只用于计算，竞争以原原子预留为准。失败或不足不自动重试、降级、切价或截掉已锁定商品事实。输出因为容量仍然截断时保留可信用量及原业务错误，只有满足原输出合同才到审核。

## 首个可独立验证的增量

先在已接入当前严格/估算 Responses 的普通商品规划／标题／描述与项目步骤规划／卖点链完成同一次容量分配。复用 `quoteDynamicText`、`EffectiveTextBudget` 及 `CheckDynamicResponsesWire`。新的内部预算包含分配版本、原能力证据、可用 Token、调用次数、参考费用和可用点数，移除新请求的 `DesiredOutput` 和固定业务 `MinimumOutput`。结合实际输入选最大可负担输出；保留 Responses 现有最小 16，现有精确业务条数及校验。规划取原用途的真实单次上限与整个任务授权余量中较小者，按原实际结算消耗结转。真实消耗用完余量时通过现有入口报告额度不足并停止生成。估算沿已批准的单次生成约束和现有固定风险占用 HoldMicropoints，风险占用继续由 Resource 原子判断，额度及开关沿当前发布。

分配版本由服务端写入原 planning command、内容 proposal 和 AgentConfig 已有的模型快照，随原配置指纹绑定。内层预算和外层快照均须明确版本，使用旧版解码器会拒绝的独立外层版本；仅新增被 JSON 忽略的字段不足以隔离旧执行器。跨阶段的原 Workbench 任务语义与估算授权在新版本中明确区分，外部发起字段沿用已接受的授权内执行入口。版本和有效数字进入报价指纹及 Invocation。部署新旧执行器并存时，旧执行器不能读新合同触发发送。

估算内容在形成 proposal 时用相同完整输入预计算，并将分配输入（容量证据、当时读取的点数、剩余 Token/费用/调用数）和审批摘要一起写入原 frozen profile，确认时原样写入 AgentConfig 的模型快照和配置指纹。首次 Quote、Decide 都使用这份冻结值，不重新按当前余额选择输出。提高余额仍用原分配，降低但覆盖原预留时仍发送原值，不覆盖时原 Resource 拒绝且零发送。运行端先校验冻结要求仍落在本次可用任务余量、发布资格、时间和权限内，只有终态已结算才可用实际耗用生成后续额度。严格内容首个可发送节点可按当时准确的运行余量和点数生成报价，在 Quote/Decide 间复用同一个有效值；未报价的严格预检不授权发送。已有运行、命令和项目读回沿原 owner。旧合同仍能读、结算和恢复已发调用，只禁止本次替代范围中的旧计划、提案和 Run 再取得发送许可；未开始的旧任务回到原入口显式重新开始，原键不同载荷仍冲突。验收同时检查旧 worker 拒绝新快照、旧工作不重新发送、新工作金额变化后发送相同冻结值。

后续在同一 Delivery Batch 按表逐组把已有可派发业务接入同一分配。原固定规则只有在核验证明存在、拼装和正常入口离线可走通时才能从新的业务派发抹去。旧能力的较宽证据、新任务归属、图像输入估算、定时授权和各协议最终报文的缺口仍需逐组落实；当前文档不为未解决的用途授予正式开工。若任何在线路由依赖旧试点且无足够资格，记确切影响，不能宣布已替换或默默用旧规则作为新路径回退。

## 验证与验收

1. 新同一份冻结商品事实在不同合格容量、不同任务余额下得到不同请求上限。使用相同输入和模拟实际发送的单条卖点先复现 384，再断言容量 500 时发送 500，剩余 Token 或预算减少时随实际约束降低。增加不同 SKU 数与中英文全输入、原输出结构、超限不发送与重启回读的离线样本。达到 500 只证明没有旧分配截断，待审核结果须通过原业务校验。
2. 正常入口层核对普通、项目、授权内直接执行，以及规划和生成的已耗、未决、结算、同键不同内容与 UNKNOWN。固定报价、参考价、估算和自有用量各用留存测试或最小隔离证据，原 Resource 记录对账。每个实际协议校对 SDK 报文、拒绝边界和最终模型用量。无付费试跑、渠道发布、实例变更或外部商品写入。
3. 最终逐项核对表中仍可派发的每类入口及其可配置分支。旧业务固定值的静态引用必须能归入只读历史或核验探针，或在关闭前给出具体尚未替换的正常入口。代码、运行和未验证事项记在 Issue/PR。
