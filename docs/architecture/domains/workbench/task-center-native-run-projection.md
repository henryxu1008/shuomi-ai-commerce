# 任务中心：多来源、多能力的原生运行投影

**现行合同：IMPLEMENTATION_READY / Reuse Existing Architecture**。[#798](https://github.com/henryxu1008/shuomi-ai-commerce/issues/798) 已按批准工程范围关闭；读取现有 BusinessTask、Review 和原生运行，不为原生运行伪造 BusinessTask，不把建议或图片完成解释为采用或发布。权限由原目录 canReadRuns 及原读取 owner 判定，与模型是否可执行无关；ADK/Temporal 的实际运行与恢复仍由原 owner 持有。原开工时点见[固定设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/workbench/task-center-native-run-projection.md#L3)，当前现场及产品验收不由工程关闭证明。以下保留原投影合同及历史范围。

## 产品结果与依据

当前企业有权限的运营人员，在任务中心统一查找本人已发起的内容、图片、上架资料、选品、经营诊断和 POD 等现有运行，查看真实阶段与原业务入口。任务中心的读取不再以 Chat planner 可执行为前提。不是启用上述全部能力的承诺：只有原目录明确 `canReadRuns` 且原读取成功的记录才展示。

2026-10-18 用户明确批准先设计再实现，任务不限定采集商品或标题优化，保留数据并注意其它会话。来源是获取事实的方式；任务对象是获授权的商品/业务范围及原版本引用；目标由当前 capability/Agent 表达。不能将 `acquisition` 的实现分支当成全产品来源模型，更不能把其它上下文默认为采集。

产品界面和交互遵循[现行在线原型权威](../../../product/final-ui-ia-authority.md)，本合同继续约束任务投影的真实业务语义。复用 #800 的适用概览、筛选、列表/详情、响应式和静态资源；原型示例任务和数字不成为运行数据。原 Figma 节点与读图证据仅见[历史版本](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1f78e1ea37a82b784160c70511e09712acbf621a/docs/architecture/domains/workbench/task-center-native-run-projection.md#L11)。

复用 [Chat/BusinessTask](ai-workbench-chat-business-task.md)、[Agent Runtime](../../product-agent-runtime-contract.md)、[商品内容](../catalog/product-content-localization.md)、[四种权限模式](../ai/enterprise-agent-permission-modes.md)、[内容与 Chat 共存](../../content-agent-chat-coexistence.md)。本批不撤销共存设计中 storage-only Chat 与 title-only 试用的执行限制，也不重新启用独立标题 Agent。

## 当前用户验收重点（2026-12-11）

[#1948](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1948) 与 [#1949](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1949) 已合入普通 Chat Markdown、原消息关联和任务中心主操作/进展首片；[#1971](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1971) 与 [#1979](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1979) 已合入原 Shopify 刊登缺项及已有草稿续接。复用原成果，不重复做首片，不据合并推断现场已验。

源码 [BusinessTask](../../../../internal/aiworkbench/contracts.go) 持已确认意图、原会话/消息、方案和执行请求身份，状态由原 Agent/Review 投影；[TaskBrowser](../../../../web/listingkit-ui/src/components/workbench/ai-workbench/task-browser.tsx) 仍按准确关联组织业务任务和独立原生记录，[TaskDetail](../../../../web/listingkit-ui/src/components/workbench/ai-workbench/task-detail.tsx) 已提供缺项、审核、采用状态和原动作，诊断信息位于展开区。下一片核对用户是否能从同一商品的原消息读到实际候选、从原审核完成采用、看到采用后的准确版本、在原授权路径继续刊登并回查；不把审核组件存在或“已生成”当作成果已交付。

主信息以实际业务目标、当前进展、可查看成果及一个必要下一步为主；仍需多个独立决定时分别展示，不省略授权或确认。无任务的普通回复不创建任务，无 BusinessTask 的已知原生运行保留其真实身份；无准确关联不按名称/时间去重、不造 TaskID。项目未确认的计划步骤仍不是任务（可按原项目步骤投影展示）；任务完成也不自动推进未满足成果条件的项目步骤。缺项补齐、撤权、状态不可读及 UNKNOWN 按原 owner 事实反馈，只恢复原身份。失败时保留已获准可读的真实历史，不把等待核实显示为成功或允许新发。继续使用现有五状态统计，不新增状态、聚合表或任务引擎；#1946/#1947 负责可见体验，#1842/#1795/#1761 保留原业务职责。此为现有投影范围与验收重点澄清，不变更任何原执行或写入合同。

## 有界交付与明确非目标

复用智能体目录和最近任务 API，在 Console 内存中组织带 owner 引用的条目；这是现有合同的消费者，不是新增公共领域协议或新持久化 Task。新功能只有查询、筛选、详情说明和原业务导航。

不改变 Chat 创建/规划/确认合同，不新增业务能力、通用编排、跨 owner 状态同步、新 IAM/数据库/队列/账本/恢复器；不执行模型、生成、审核、Apply、发布或任何业务写入。用户后续要从 Chat 创建其它目标时，应以对应当前 capability/对象合同单独设计，不能由本读取接线冒充已经实现。

共享实例、配置、凭据、卷、原始任务及会话完全保留。本批只在自有 worktree 开发和隔离验证；运行更新需准确候选和另行授权。图片运行与真实试用仍由原图片会话负责，不写其组件或工作区。

## 现有 owner 与实际接线

| 事实/合同 | 当前实现与注入 | Console 消费 |
| --- | --- | --- |
| BusinessTask 意图与身份 | `internal/aiworkbench`，原 Task HTTP/BFF | #800 的 TaskBrowser/TaskDetail，保留原可用性和动作 |
| 可读能力目录 | `internal/agentconfig/httpapi` 的 market 与 `canReadRuns`；`agent_configuration_module.go` 的 RunsAvailable | 原 `configurationRequest` + `catalogPageSchema`；不以 canUse、启用状态、provider readiness 代替读取权限 |
| 内容/标题/上架资料运行 | `agentconfigpersistence.Recent`，准确开始快照/member、原 Run 与 binding 授权 | 原 `recentRunsSchema`；不增加采集来源过滤，保留 `contextKind`/operationId/productKey/requestKey/runId |
| 选品/经营诊断运行 | 上述原 owner 与其 inspector 对范围/历史重新授权 | 原 `selectionRecentSchema` / `diagnosisRecentSchema`，不虚构商品或平台 |
| 图片/POD 运行 | 原图片 Run 与 `ListImageSets` / `ListArtworkRuns`，当前企业、actor、member 过滤 | 原 `imageSetRecentSchema` / `artworkRecentSchema`，保持原运行与上下文身份 |
| 待确认提案/采用 | 原 Review/Catalog 与 #800 ProposalSession | 保留唯一审核 owner、精确 revision/CAS、UNKNOWN 写锁与单独 Apply |

原 BFF 仍负责 cookie/token、expected user/org、严格路由、响应大小与 no-store。新增消费者只使用这些现成接口。没有新的后端 API、SQL join、schema 或跨库聚合；最近运行查询内部原有 join 仍归原配置/运行 owner。

Console 条目的引用包含 owner 类别、必要 agentId 与真实 id。React key 和选择身份包含 owner/agentId，防止不同来源同名 ID 覆盖。它们只存在浏览器内存，不写库、localStorage、历史 BusinessTask 或 Chat。

运行不是 BusinessTask；不会为它构造 TaskID/ConversationID。与原 Review/BusinessTask 只有准确现成引用才能关联；不能按商品名称/近似时间去重。缺乏关联时保留“运行记录”和“待确认事项”两种明确类型，不推断不同记录就是同一任务。

## 授权、发现与隔离

只有部署已确认原 Agent Configuration 模块实际挂载（`LISTINGKIT_AGENT_CONFIGURATION_ENABLED=true`），且原配置 BFF 有可信 origin，当前身份具备目录读取和 Agent 使用权限时，才尝试原目录。只有目录的 `canReadRuns=true` 才请求该能力的 recent-runs。目录失败、无可读能力与成功空列表分别表达，不伪造成功空结果。

所有 query key、选择和缓存生命周期包含当前 user/org/roles/permissions。切换企业、退出、权限变化或上下文阻塞时卸载旧消费者、取消请求，不显示旧数据；迟到响应不能覆盖新 scope。每个 recent 请求继续经过原 live authorization 与 member/binding 检查。撤权响应立即隐藏相应来源已有页，不能继续显示缓存中的商品上下文。

源上下文不是可信浏览器快照。展示仅使用原 owner 已授权 DTO。链接只拼接现有工作区及经过既有 schema 验证的引用，导航后仍由原工作区重新授权。未知 context 没有 acquisition fallback；只能前往该原智能体入口，并明确具体上下文尚无直达链接。

## 状态、分页与统计

运行阶段不等于业务采用状态。保留原 phase/status 文案；文本 `human_review_required` 只表示运行已产生建议，不能推断 Review 尚未接受或已经应用，因此不将它计为新的待确认事项，也不计为已完成业务任务。需要用户处理的实际提案仍由 Review 列表给出。文本 `stopped` 表示运行停止，不能推断成功或具体错误原因。

明确有依据的分组：文本 running→执行中、interrupted→已暂停、stopped→异常/停止；图片/POD 的 planning/executing/evaluating/repairing→执行中，awaiting_plan_approval/awaiting_final_approval→待确认，completed→已完成，blocked/failed→异常，cancelled→已停止。图片完成只表示原图片运行完成/素材结果，不能写成已发布或已采用到商品。

建议已生成、取消/停止等无法适用当前五种业务筛选的记录在“全部”保留原阶段。状态不明时保留未知，数量不能当作完整可判断结果。概览沿“已加载”范围，明确统计覆盖已知状态；失败或不可判断使对应概览不可用，不显示全局/今日数量。

目录与每个能力沿原 cursor 独立分页；不将一个 owner 的 cursor 交给另一个。显示已加载记录和“加载更多”，不自动遍历全历史。分页中被原 owner 授权过滤的空页仍可继续；不把空 items 当作没有 next。刷新清除所有分页和选择。原 Chat Task 与 Review 的分页机制保持。

每个来源有独立 loading/error/next 提示。某来源暂不可用不会把其它可读来源假装完整；来源错误重试只重新读取该来源。身份/授权错误先清除旧数据。原 #800 Review/Task 未完成或 UNKNOWN 写意图存在时，禁止切换选择、来源/状态导航、刷新或通过原业务链接逃离该锁。

## 原入口与写入边界

详情展示能力名称、原阶段、时间、真实对象/上下文、运行引用和已知范围。已有准确直达合同的自有商品、源商品、上架资料沿其原入口；其他上下文只能指向该能力的既有工作区，不伪造错误的采集链接。原选品、诊断、POD 与通用文本历史须展示完整原运行编号，图片历史已有该字段。后者明确提示按编号核对历史；有原详情选择合同的历史可选择，无现成详情入口的上下文明确暂不能重新打开，不能从原历史再默认跳转采集。

本批没有新写按钮，不将图片原业务面板嵌入任务中心，从而不复制其写锁、报价、幂等、恢复与权限所有权。用户在原业务入口操作后刷新原读取即可获得新状态。原 Review/BusinessTask 已有写操作仍完全归原组件负责。

## 设计准入与必要验证

Design Basis: Reuse Existing Architecture。完全复用既有目录/运行/审核授权读取与 UI 组织，不改变产品执行语义、公共领域合同、canonical owner、授权、状态机、事务、计费、副作用或恢复边界；无需新的独立高风险架构评审。若实现必须改变上述边界，停止该部分并重新分类，不能在本文件内临时发明后端。

Legacy decision: N/A。本批不消费 RETIRE owner、旧 Task Dashboard，不做 backfill/ID 映射/双读双写/兼容。保留历史数据不等于给历史数据新建任务。

实施按 TDD 验证：storage-only Chat 下多能力任务发现；canReadRuns 而非 canUse；own_product/多来源上下文无采集 fallback；对应严格原 schema；真实 phase/status 映射与不伪造完成/待确认；独立分页/局部失败；当前 scope/撤权/迟到响应；原 Review UNKNOWN 锁不被新增交互绕过。复用原组件、TanStack Query、Zod 与原测试框架，不建 runner 或新验证平台。

开发检查为相关 Vitest、typecheck、定向 lint/build，稳定候选交现有 PR CI 和一次独立最终增量检查。交付原入口、使用步骤、覆盖和未接入项；实现者/CI/AI review 不签发产品验收。本批真实模型、共享运行切换及用户验收均 NOT_RUN。

## [#1946](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1946) 从任务回到原会话继续改英文标题

2026-12-15 用户确认本地设计与实施。Independent Architecture 候选，待独立复核。接单分支 `codex/chat-resume-01a2780e`，基线 `b7e0811b1`，本会话 resume_writer 负责原任务详情投影及 Chat 输入区。依赖 [#1783 自有标题规划](product-content-task-context.md)、[原会话工作范围](ai-workbench-work-scope.md) 与[原任务合同](ai-workbench-chat-business-task.md)。本片仅增补以下导航，不改变查看原消息、审核、采用、执行、计量、幂等或历史冻结规则。

- 对同一普通会话的已保存自有商品英文单标题规划任务，原任务详情在候选可送审或已送审待决定时提供“回到会话继续改标题”。当前组织、用户、有效成员、任务、方案、规划命令、原用户消息与冻结选择须正向对应，由原任务详情读取服务验证后才投影可续改标记。只读限定，不赋予新权限。项目、店铺、其他字段与来源、未获明确成果、待核实、已采用及旧策略不得据此续改。
- 只在用户明确点击后导航。保留原消息定位，URL 仅作定位，不接收商品、字段或版本作为选择依据。当前页签仅暂存一次性的导航意图，绑定当前身份、会话、原消息和任务，不保存商品或内容，不作为授权。刷新、普通查看、重复参数、过期或不匹配的入口不得自动重选。
- 落地后须按当前授权重新读取原会话、原消息、任务详情及原 `subject-read`。核对同一任务与原消息、同一会话和商品、发布引用、版本、en-US 及单一标题字段。会话可写、可进行该规划且无店铺、其他资源、待核实发送或现有选择冲突时才恢复输入区的明确选择，保留草稿原文。版本改变、不可用或权限缺失时提示重新选择或检查权限。切换身份、会话或用户另选后不得由迟到请求覆盖。原发送入口仍按届时有效的权限与版本检查，历史仅沿 #1783 的当前连续区间，绝不跳过中间消息回溯。
- 无自动提交、自动采用、扣费、模型调用或后台任务。复用原按钮、导航、TanStack Query、严格 DTO 与商品选择器。只作本地隔离验证，覆盖合成 HTTP 正向关联、权限与版本变化、普通查看和迟到、草稿与实际发送负载、不同屏宽。无远端写入、部署、试用实例或真实商品操作。

**IMPLEMENTATION_READY（本地实施及隔离验证）。** 独立复核 resume_review 已检查 `a2485cee9d202b4c8b0c451d4ed811b3b7456f67`，无本片设计阻塞。核实身份、关联、授权及版本、一次导航和迟到响应、草稿及发送负载，缺少条件时保留单纯查看。实现、独立复核和验收分别记录。

## [#1946](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1946) 采用后按最新商品版本继续改标题

2026-12-15 用户授权本地设计与实施。Independent Architecture 候选，待独立复核。本会话 resume_writer 在 `codex/chat-after-apply-01a2780e` 接单，起点 `1ee79bf17`。仅增补上节“已采用不得据此续改”中的自有英文单标题，保留采用前的操作及 [#2092](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2092) 组合结果接续。依赖 [#1783 原标题规划](product-content-task-context.md)、[原任务](ai-workbench-chat-business-task.md) 和 [商品审核](../catalog/product-content-localization.md)。本基线缺少描述的独立历史范围证明，描述、组合、卖点、直接任务均不准入本片。

- 已正式采用且仍为当前版本的标题，在原任务详情提供“按已采用版本继续改标题”。保持原任务历史商品版本与原消息定位。只有用户在当前页签明确点击才恢复选择，采用前导航和采用后导航不可互相升级或替代。禁止从链接接受商品、版本、发布引用或采纳状态。
- 服务端仅在原任务详情依原组织、用户、有效成员、会话、消息、冻结命令、方案、执行请求、原运行、原审核正向关联一致时提供新版选择。原 Review 授权读取、正式 applied 状态、同一审核和修订的采用回执、原商品及原基础版本、采用者、原单标题字段均要匹配。用既有商品 owner 在原权限下核对同一自有商品的真实最新版本和发布引用，须与回执完全相符。无权、只读到审核状态、未采用、结果未知、当前已另有新版、缺失或不一致均不可恢复。禁止据任务完成、审核通过、版本加一或助手文本推断采用。
- 到达原会话后重读原消息与任务详情，再用 subject-read 重验最新商品，保留草稿、后来手选优先、禁止迟到覆盖。仅在原规划通道可用时恢复该商品新版和英文单标题字段，明确提示已基于采用版本，需用户自行发送。返回只读，不代发、计费、采用或覆盖草稿。普通查看、刷新、复制链接不恢复。发送仍走原权限及版本检查，模型只按 #1783 同一版本的连续区间使用要求，旧版要求、旧候选不自动带入。
- 原详情 DTO 仅增加只读投影，复用既有 Review、商品、Chat 和导航机制，不新增存储、路由、授权、任务引擎或调用。仅本地隔离验证真实 HTTP 的生成、审核、采用、新版送审与反例，配合浏览器两种屏宽及草稿、只读、过期、权限和迟到检查。禁止远端写入、部署、真实模型及试用实例操作。

**IMPLEMENTATION_READY（本地实施及隔离验证）。** 独立复核 resume_review 已检查 `cce76b109ffa6cce3da16ae88e6e5c42b77d4930`，无本片设计阻塞。原历史任务与最新商品选择分开核对，保护正式采用回执、当前商品版本与发布引用、不同导航意图、手选优先及草稿。实现与用户验收仍分别复核。

## [#1946](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1946) 已采用的描述、卖点和组合文案回原会话续改

2026-12-15 用户明确授权本地设计、实施和隔离验证。本会话单一 Writer 在 `codex/chat-applied-copy-01a2780e` 本地接单。基线 `be617b5ed` 叠加已复核的 #1783 与 #1946 本地候选。已核对 #1946、#1783、#1795、#2092 及在办 PR。Independent Architecture 候选，待独立复核。本节只替代上节对以下新增字段的排除和仅适用于标题的采用后投影。依赖[商品上下文](product-content-task-context.md)、[原任务](ai-workbench-chat-business-task.md)、[自有商品直接准备](unified-saved-product-content.md)和[商品审核](../catalog/product-content-localization.md)。

- **范围。** 普通会话、无店铺、无附加资源的自有商品。原英文单标题保持不变。增加英文规划单描述、原生或通用直接单描述、已封存具体条数和用途的单卖点、整份直接方案的多字段组合。直接方案沿用原合格语言和字段集合，含卖点时取原执行条数。只在正式采用后提供，采用前仍只支持原英文单标题。项目、试报价、专项验证、专用证据、采集商品、定时任务与 #2092 拆分路径不在范围内。直接描述保留原单轮语义。
- **详情证明。** 延续上节全部身份、权限、消息、任务、提案、运行、审核、正式采用回执与商品最新版本检查。规划读取原已完成的同字段命令。直接准备核对直接命令、原回复、同一提案和请求，卖点及组合还须有 #1783 的连续区间证明。完整审核字段和数量须匹配原请求，不能从结果文本或条数推断。历史任务仍显示原版，详情统一投影一份已采用版本的自有商品、原用途和必要的执行条数，字段及语言复用任务选择。不得将授权不足、缺失关联、过期或其他商品解释为可续改。
- **显式返回。** 沿原页签一次性操作，只携带定位信息，禁止信任地址中的选择。重新读取任务、原消息与当前商品。原用途在当前会话可用才恢复完整选择，保留已有草稿、后续手选优先，明确显示采用后的版本。资料或权限变化、模式不符、只读或冲突时不覆盖当前输入。沿现有发送或直接准备操作，用户主动发送才按新版本起段。原规划、原生、通用通道及生成确认不变。组合一次准备、整份审核，禁止拆分、部分采用或自动重发。无新事实源、持久化、模型调用、费用或外部副作用。
- **验证。** 正常 HTTP 下合成审核、正式采用、重新选取、按新版本再次生成及审核，核实新版事实、旧要求隔离、字段语言和数量。覆盖审核接受但未采用、过期回执、路径或权限不符、草稿、晚到响应、刷新及两种屏宽。仅本地、隔离 PostgreSQL 与模型替身，不触及试用实例、真实数据、模型或远端写入。

**IMPLEMENTATION_READY（仅本地实施和隔离验证）。** resume_review 独立复核 `57d2d114873117011946ae9686fec72fb3c435f7` 未发现设计阻塞。保持实际用途可用性、直接描述的原回复与单轮限制、执行条数及拆分隔离。
