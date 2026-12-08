# 项目卖点的跨模型业务合同

关联 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)。`Independent Architecture / IMPLEMENTATION_READY`。独立复核两轮通过，第二轮复核版本 SHA-256 为 `1b6316558f71c2f9e8f795072c0d81e4e871c0cfb21e83dbcac09355e0c8b939`，基线 `084d9fc432b3472c467a772acebe0c904da8332c`。复用 [普通商品与项目标题的跨模型规划](model-neutral-product-planning.md)、[Agent 运行合同](../../product-agent-runtime-contract.md)、[#1793 的精确条数](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1793)和 [#1795 的固定预读接纳](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1800)。

## 用户结果与切片

在既有项目当前卖点步骤，为一个已选自有商品生成一条或两条英文卖点，运营先确认方案中可见的条数，再进入原人工审核。两个已经具备同一能力的模型共用一个规划合同和一个生成合同。首段仅覆盖默认人工审核、只选卖点、当前版本能确定唯一已授权事实来源的项目步骤。现有普通商品规划、标题、#1794 创建新项目计划、多来源卖点、技能、近期对话的旧授权和 #1795 编排各自沿现有 owner。供应商真实资格、部署及付费按原授权。

当前 `buildProposalForSellingPoints` 把规划产生的条数变成百炼 prompt 和适配策略，确认和生成再从 `BailianShortSellingPointsCount` 反推条数。证据别名 `S1` 也只在百炼的双条策略中判定。运行器迁到 ADK 不会消除这种耦合。新合同须先明确条数和来源，再由适配器表达同一格式。

## 业务参数、资格与执行

1. **Workbench 与商品领域。** 服务端先核对原项目当前步骤、会员、已选 SKU 商品版本、卖点单字段和默认人工审核，才选择新规划合同。规划报价及发送前一起执行现有 checkSharedPlanningExecution 的内容执行授权、有效成员、配置和默认模式核对，聊天权限本身不足以触发规划付费。新 `mode/text/count` 格式以 1 或 2 提议条数，澄清用 0 且无提案。程序只校验结构、枚举和确定性约束。无法确定用户要几条时，按原澄清和人工确认处理。保留现有提案确认按钮和可见条数，确认只能以服务器存储的原提案为依据。新条数是 `reviewproposal.ContentSelection` 的可省略约束字段，经原提案摘要、确认匹配、执行请求、配置快照与 `agent.ModelInput` 冻结。普通及项目消息、定时和其他公共商品选择输入都拒绝该内部字段。对浏览器回传的公共选品对象继续仅投影原选品字段，避免新约束进入严格的 BFF 选品 schema；现有提案卡顶层 sellingPointsCount 改从新确认事实读，旧提案继续从旧冻结策略读。新合同的 1／2 仅用于已选卖点；缺省只服务旧版或本切片外的请求，旧 JSON、原键摘要及快照按原格式读回。禁止从自由文本或模型策略名重算新合同条数。
2. **RouteConfig 与 Eino Model。** 配置只接受两段都明确核验的能力组合：规划使用固定 `mode/text/count`，内容使用固定 `mode/selling_points/evidence_ids/unresolved`。这两种格式在供应商间各复用同一闭合 Schema，对一条和两条之间的差异做本地数量校验。复用现有 `BailianTextEvidence` 或对应受管证据、组织用途上限、同组织当前 `ChatPlan`／`ProductContentDecision` 路由、价目和调用冻结方式。只有实际受管发布标记、对应两段证据及当前企业选型均匹配的新请求才走该合同；两段精确 Schema 能力绑定同一发布与企业模型引用，确认及内容出站前继续核对；单独的标题标记或 #1804 普通规划探针不授权卖点。一段证据失效则新合同在发包前拒绝，旧合同按冻版本处理，不借另一模型或旧 Schema 执行该合同。每段按原用途计量，用实际有效价目及完整输入／Schema 上界预检，并在出站守卫重验。
3. **事实和 Review。** 项目步骤使用原 `canonicalinspect` 和确切商品版本做固定预读。复用 `SingleCanonicalSellingPointSource` 判定当前授权观察是否有且只有一个可用源。单源从可信观察派生 `S1` 到真实来源 ID 的映射；模型不选来源、不能把其他观察或自由文本当作证据。事实缺失时不执行生成，返回原不可执行／待补信息。输出须严格符合 `PROPOSE` 或 `INTERRUPT`，候选长度等于冻结整数，引用只允许该授权映射，并还原真实 ID 后走原内容 Validator 与 Review。保留来源匹配、权限、商品版本和现有应用／采用事务。语义和是否采用仍由人审核。该接线消费 #1795 已合入的原预读、`Quote/Decide` 和 Validator 入口，ADK 拓扑、工具网关、状态及 checkpoint owner 保持原样。
4. **请求与恢复。** 方案、命令和运行的原键及事务仍由各原 owner 持有。修改条数需原流程重新提出并确认；相同键不同冻结条数按原冲突处理。暂停、撤权、商品或价目版本漂移按原前后验证；已发回执只读原调用结果，仍按原账本结算可信用量；缺失则保留 UNKNOWN 与原预留，不再发请求。使用原 JSON 快照、新字段零值省略，不回填历史或另建事实源。原千问精确卖点仍通过旧策略解码和恢复。本阶段不迁移历史冻结运行。

## 固定预读的正式接入点

- 由 `ScopedContentProfileForPrompt` 或其当前合格 profile 的同一入口从当前受管内容路由重建冻结的新内容 prompt/schema 元组。仅对精确合格元组及 Workbench 原 scope 成立时应用。`prepareTextRequest` 把这个有限新版本投影到 `agent.Request`，并与同一次原审批里的 profile、条数、模式和 Workbench 引用核对。已有请求的回读恢复其原有限版本及快照，以原键和摘要匹配。不得把未通过新用途核验的 GRSai 伪装成百炼 prompt 得到准入。
- 在 `agentconfig.ValidContentPrompt`、`UsesFixedContentPreRead`、`ProjectContentADKEligible` 增加新有限版本的只读资格分支，要求已授权自有商品项目、仅卖点、1／2 条、已冻结原工作台引用和默认人工审核。旧百炼分支照旧。原快照写入、读取及守卫仍共同消费同一资格谓词，不从 ADK 可用性反推商品资格。
- `workbenchContentRuntime` 通过该固定预读谓词进入当前 `canonicalinspect` 路径。现有 `StopOnInvalidCandidate` 和 `BlockDynamicADKTools` 对新有限卖点合同按同一确定谓词约束，不创建第二 runtime、checkpoint 格式或循环。#1795 仍持 ADK 拓扑、接纳、脚本、工具网关和状态 owner。实施前核对 #1795 进行中的分支，相关应用接线文件不并行写入。

## 后续统一验收范围

复用 #1798 的受管发布、企业选型与原 Workbench/Project HTTP 夹具，以及 #1795 A1 固定预读与 Review 夹具。在隔离 PostgreSQL 和供应商 fixture 中用同一商品、同一合同分别走 1 条和 2 条，验证只有模型选择改变，原用户仍须确认，成功只形成原审核记录。覆盖跨租户／撤权、两个用途任一证据撤回、来源不足、错条数／额外字段／错误来源、额度不足和原键 UNKNOWN。保留现有 #1794 和原千问卖点记录及有效测试，不在这里增加评测系统或正式试用流程。

## 规划回执文本长度约束

35444 的精确 1／2 条原 600mL 保温杯试用已通过估算报价、原端点发送和可信用量结算。两个完成的回执均遇到 `invalid_text`，没有生成可确认提案。原共享规划 Schema 的 `text` 只声明字符串，本地解析同时要求 1 至 48 个 Unicode 字符和首尾无空白。隔离复现证明边界不一致。缺少两条真实正文，不能从日志推断具体值。见 [#1795 排查记录](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795#issuecomment-7510011791)。

- 新规划版本向 Responses 发送明确的 `minLength: 1` 和 `maxLength: 48`，共用现有 48 字符约束，保留闭合字段集、模式／条数判定和本地文本校验。空串、首尾空白和超过字符上限区分为有限诊断码，输出正文不进日志、快照或恢复回执。生成 Schema 和普通规划继续使用原版本。
- AI Capability 持有固定版本与内容。报价、冻结 profile、SDK 发送和传输守卫由同一版本选择 Schema。原发布身份、通用路线摘要及原规划／生成证据对的摘要保持原含义。新规划根据原公共路线和原证据对继续匹配同一生成 profile，并在自身报价及冻结 profile 中另带只适用于新 Schema 的资格摘要。追加资格不重新发布原企业选型或原模型版本。不向旧规划、生成、原模型发布或通用资格摘要加入此字段。Workbench 在显式配置了追加新规划资格时选择新版本。精确新证明失效或不匹配时拒绝该版本的发前校验。旧冻结规划、提案与生成按原身份和原证据对校验。已发或待核实请求沿原调用及账本处理。
- RouteConfig 复用原平台管理员验证入口、原 CAS、费用核对、单次发送许可和原证据 owner。新增版本使用既有模式下的独立验证引用，配置明确指向新准备的回执。其探针版本与 Schema 摘要分别绑定同一连接、凭据代次、型号、端点及价目，附加资格还依赖原生成证据。配置增加这项引用只用于新规划版本。原发布、原验证引用及原生成证据继续用于原请求。供应商适用的输出关键字见 [百炼结构化输出文档](https://help.aliyun.com/zh/model-studio/qwen-structured-output)。
- 隔离用原工作台项目验证精确 1／2 条从报价、规划、人工确认到原待审。追加／撤回资格前后对照原冻结规划、提案的生成 profile 及报文字节和哈希，核对原请求继续读回、新请求发前拒绝错用旧证明。覆盖 48／49 字、空串、首尾空白和单次调用，保留账本、风险占用、UNKNOWN、人工审核、权限及资料边界。新版供应商资格发布、35444 更新、付费试用及实际账单核对均在本实现之外。
