# 36520 商品标题试用的保留库准备候选

设计状态为 Independent Architecture / IMPLEMENTATION_READY，实际试用另行核验。独立复核范围及两库实测见 [#1842 记录](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842#issuecomment-7581851893)。范围依据 [#1842](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842)，复用 [商品刊登事实边界](README.md)、[Agent Runtime 合同](../../product-agent-runtime-contract.md) 与 [原消息刊登设计](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842#issuecomment-7550086436)。设计核对基线为 main `9c769c1c5a1f17966666b89236e171b0540c8bc3`，其后 #1882 已于 `8fa11dd94a849503bc3d62336cd966a7e6f6416d` 合入，原证据曾在 `8f4badc8a8652261ceb68632c4ec6473dad66350` 采集。36520 现行为 `bcc61a4e30238c91e69b50785bf4abe315906940`；#1883 已上线并复验原会话及刊登回执。

## 用户结果与实查

对一件两规格商品，从原 Chat 消息生成英文标题，由运营审核并采用，核对同一商品版本，明确确认刊登到原获权开发店的 Online Store，回到原消息查看同一回执。已有合格资料及原草稿继续走现有业务入口。新批次仅为该试用企业准备缺失能力。实际调用、扣费、Shopify 写入及扩大试用须在真实验收范围内另行处理。

- `shopify1842_workbench` 与 `ai_workbench` schema 归 `shopify1842_workbench_owner`。运行身份为 `ai_workbench_runtime`，已保留消息刊登关系及 V1/V2 请求。当前 `ai_workbench_command_shape` 已具备直接内容分支，旧请求键与回执已经在 #1883 配套验证。本库没有 Run、Invocation、模型路由关系或 Agent 配置 schema。
- `shopify1842_product` 归 `source_acquisition_owner`。Review 采用所需的六个现有关系由同一 owner 持有。当前实例中没有 `product_review_runtime`。
- 同集群的独立 `product_agent` 库有运行与路由表，但试用企业无启用的模型绑定、现行路由、Run 或 Invocation。原商业资源库没有该试用企业的 AI 点数桶或成员月限记录，已有资源是店铺续期。以恢复后的只读查询为准。

## 保留两个实际业务目标

完整内容 Chat 走当前 AIWorkbenchConfig 的同一逻辑库、不同服务角色。准备继续指向原会话库和原商品库。先由原经营范围按准确企业核对异库是否已有 Agent 启用、执行模式、模板、原命令与启动快照、原版本或未决运行。若有仍在使用的事实，先由原 owner 明确唯一归属，本候选没有复制、迁移或合并数据的范围。Skill 依赖仅在现有 schema 就绪时挂载，标题本批不以新建 Skill 为前置。

两个目标按现有保留库验证方式，从实际批准的实例构造私有锚定记录，包含 PG system identifier、两个 database OID 和名字、连接端点或容器内 socket 对应身份、维护 session_user、真实库 owner 及关键表/schema owner。每段事务在同一连接上先核验再变更。应用不接触该维护连接与身份。现有 35444 工具只作为身份核验依据，仍禁止指向 36520。实机来源锚已通过只读采集，两库属于同一 PostgreSQL 集群，并以只读事务实际切换原四个 owner。该维护连接的实际写入用途与权限尚未授权。维护动作只允许选择固定事务段所需的原角色，缺角色或不能切换就停止，不修改成员关系以继续。Workbench 事务设置原期限与锁，在精确对象边界下按下述顺序执行。维护窗内排除两库相关对象、连接 ACL 和实际 PostgreSQL 角色的并行管理员变更；表锁仅保护实际表与其约束。

1. 会话库 owner 负责原库 CONNECT 和 public schema USAGE，范围是 Run、凭据登记、凭据读取和模型配置现有的四个受限服务身份。依已确认的原态，在同一事务中赋予 product_agent_owner 创建缺失关系所需的 public CREATE，DDL 完成后撤回本次授予的 CREATE，再核对最终结果。服务角色没有 CREATE、grant option 或新增继承关系。产品 owner 本身暂存权限也不跨事务提交。实际只读证实四个角色目前没有该库 CONNECT，产品 owner 也无 public CREATE。
2. 由 product_agent_owner 复用 aicapability/store.AutoMigrateInvocationLedger 初始化确认完整缺失的单张 public.ai_invocations，随即 VerifyInvocationRelation，再沿 runGrants 的原 Invocation 表列集合授权 product_agent_runtime。保留 billing_mode 不可执行更新的既有约束。原 account-audit CLI 同时要求真实 product_agent_owner 拥有整个空库，不能用于该目标。PrepareRun 也固定数据库 owner；已有通用准备把业务对象授权与 DB CONNECT、schema USAGE 放在同一 helper，应在正式实现时提取已有授权的这两段职责，由对象 owner 发原表授权、数据库 owner 发连接授权。不要给产品 owner 连接授权转授权能力，也不要给应用维护角色权限。
3. 同一事务与同一新关系 owner 内复用 EnsureRuntimeSchema、channelcredential.EnsureSchema、路由 schema、GrantSQL、VerifyManagedChannelPrerequisites 和 InstallManagedChannels，顺序为 Run→凭据元数据→路由及受限读写→托管渠道结构。百炼 Responses 注册是此处的明确剩余接缝。原托管渠道安装默认不给百炼 Responses 登记，现有 PreparePlatformBailianText 又检查整个库必须归 product_agent_owner。模型与凭据 owner 须在同一固定会话库、由原配置对象 owner 复用 channelcredential.EnableBailianResponsesRegistration 与原约束校验，或确认已有等价入口。只作用于登记结构，实际资格核验、发布与价目走原模型配置流程。隔离 POC 已验证在 Workbench 为数据库 owner、product_agent_owner 只拥有渠道对象的情形，原登记函数可完成这一项，受限运行角色不能执行，注入错误时约束回滚，重复执行不会改动。原登记行和模型价目行摘要相等。真实资格与价格发布仍待各自试用条件。原管理写入、定价读写、密钥读取各使用原分离角色。同一数据库的模型配置 Writer 不获得密钥读取或表所有权。
4. Agent 配置由已有维护连接仅在 schema 完整缺失且原 agent_configuration_owner 存在并为受限非登录角色时调用现有 InstallSchema，原 owner 创建配置关系并发 GrantRuntime 的原确切对象授权。检查 schema、表 owner 及受限角色的 VerifySchema、VerifyContentConfigurationSchema，且不生成启用记录。PROBE 中维护身份是合成管理账户，不能据此认定实际维护连接有这些权限。固定目标只允许整个缺失组或完整当前组；完整时只读验证权限，未知/部分结构拒绝，避免把原权限刷成默认。每组及最终状态都检查旧会话、消息、命令及刊登绑定的原权限和原数据。失败回滚此次 Workbench 组，保留旧配置与 UI。

`shopify1842_product` 保留商品和刊登业务表、归属、原授权及原回执。复用 `productagentruntime.reviewGrants` 与六关系结构校验，为专用 Review 运行身份限定读写。标题建议只更新 `state/payload`，版本头只更新 `current_version/publication_id`，两张来源发布关系只读，操作及版本沿原 `INSERT`。同一事务执行现有采用合同。这一保留目标需要准确绑定 `source_acquisition_owner` 与现有库身份；当前 `PrepareReview` 不接受该属主。原维护身份先确认已存在的受限 product_review_runtime，实际当前缺此角色。角色由原 PostgreSQL 凭据与权限 owner 沿当前入口准备，沿用独立登录与连接上限，验证无成员关系、无多余授权、无跨库业务访问。实际 36520 默认 postgres 数据库有 PUBLIC CONNECT/TEMP，现有认证兜底规则接受通用连接。角色缺失时只以 NOLOGIN 预置。若发现同名角色已启用、普通角色可继承或可切换到该身份、存在连接、用途或权限漂移，则停止并按原 owner 核查。由 PostgreSQL owner 绑定原后端实际连接来源及目标库，按原 SCRAM 方式固定精确的 Review 角色/数据库允许项，并在通用入口之前拒绝该角色其他 TCP 与本地 socket 连接。按 PostgreSQL 实际看到的应用端源地址固定允许项。先在同一维护窗内原子替换已选定的有效 hba_file，保留原权限、文件与回退手段。全部规则解析通过后重载，随后以实际连接核验拒绝非目标库及 NOLOGIN 仍生效，再授予原窄 ACL 并启用该角色。运行配置仍关闭，先实测目标允许、其他 TCP/socket 拒绝，并复查无继承或 SET ROLE 旁路。默认 postgres 与其他数据库 ACL 保持原样。回退先暂停应用池与该身份登录，确认无会话和在途事实，再恢复并重载原认证文件，保持新角色 NOLOGIN，复核真实连接行为及既有服务。隔离试验已验证这个顺序的目标 TCP 正例、默认数据库 TCP/socket 反例、其他角色及复原后的有效登录状态。待实际生产权限 owner 确认固定网络来源、角色凭据与执行回退方式。角色或连接边界不能成立就停在本段前。六关系形态及任一 ACL 差异由商品原 owner 核验，服务身份无 DDL、DELETE、TRUNCATE 或额外表权限。

命令 CHECK 本次只读核对与 #1883 已验证现态相符，保留原约束版本及原记录。未知布局或内容漂移保持仅会话并停止，不自动重跑升级或降级。

## 生效与验收

1. 在隔离副本重现两个目标现有布局。分别验证准确数据库身份、角色与连接、整组事务、重复执行、错误目标/不完整布局/越权时零部分写入。生产实例仅在准确设计及适用审核通过后进入配套准备。
2. 两库各自完成并以原受限角色读回，分别复用 Invocation Recovery 验证、凭据管理与密钥读角色原验证、路由读写/托管访问验证和 Review 六表 ACL 验证。应用候选沿当前启动检查通过后，才开放该试用企业内容入口。两个库分段提交。若一侧失败或提交响应丢失，保持模型入口关闭，按同一固定锚分别只读判断原态、完整现态或未知漂移。只有可证明该段仍为原态且另一段处于原态或完整现态，且仍在原授权范围内，才继续缺失段。已有商品、会话和刊登回执不重放。发现漂移或已有新业务事实，停止自动降级或恢复。未写新内容时可用已核对的旧应用和配置继续原会话与刊登，需实测旧入口；已经形成直接内容回执时保留可读新回执的应用与数据库结构，按原请求键处理在途任务。
3. 由模型原 owner 核对当前试用企业批准的生成资格、同渠道公开价目、商业 AI 点数及成员月限。显式选择商品、英文和标题的正常入口直接准备标题方案，原 Review 保留人工采用，模型扣费沿原 Resource/Invocation。只有实际需要自由文本规划时使用单独规划用途。两种用途资格不能互相代替。完整 Chat 启动仍要求适用的已配置规划策略、原 CommercialOwnerDatabase 和固定试用名单，Product Agent 使用支持 ContentTaskKind 的配置。该启动前置与本例零模型规划的实际执行分别核对。
4. 商品版本及来源沿 Review/Catalog，刊登沿 Listing Operation/Submission，消息只持原 Task、Proposal 和回执引用。相同请求键沿原执行获取原事实，原结果 UNKNOWN 只回查，既有回执与内容引用不转移。测试使用新合成商品以及模型和 Shopify 替身，沿正常 Chat、审核、刊登路由验证采用的标题及两规格、明确渠道确认、重开回读及零重复发送。

## 隔离证据与尚缺事项

- 使用原 native owner 夹具的 PostgreSQL 17.2，在相同保留 owner 结构上证实 PrepareRun 和 PrepareReview 均原样拒绝。非正式 Go overlay 验证原 Workbench owner 保留，产品 owner 仅事务内有 CREATE，原 Invocation/Run/路由/配置原生校验通过。模拟事务中断，四组关系、连接授权均回滚，一条原合成会话与空命令表摘要保持。真实存量命令、消息和刊登绑定的配对保全仍待正式验证。独立商品夹具以实际 owner 形态验证六个原 Review 关系和窄权限，DELETE、改归属列与 DDL 均被拒。合成数据、模型及店铺状态没有参与此次库准备证据。
- 复现使用原测试环境变量 ISSUE688_RUNTIME_TEST_DSN 和本地 .codex/1842-retained-preparation/overlay.json：go test -overlay .codex/1842-retained-preparation/overlay.json ./internal/app/schema/productagentruntime -run '^TestIssue1842Retained' -count=1 -v。
- 具体待审是固定维护连接的权限、两个实际目标防误入、精确已有/缺失布局、两个库的部分完成和应用回退顺序。仍须在固定对象清单中核对实际商品六关系完整形态、原独立配置库是否已有该企业启用/模式/模板、部署目标启动及原约束的重复执行。原 #1882 的正常 HTTP 合成业务证据可复用。真实模型资格、价目和商业资源沿各自原 owner；当前未动实例或凭据。


独立复核认可单 CHECK 作为有界切片的技术方向，并验证两位库 owner 的授权分工。正式开工整体仍为 NOT_READY。实际 PG/数据库锚与原 owner 切换已只读核准。正式维护写入、Review 角色和实际 HBA 准入未完成，整体仍待这几项定稿。固定入口的重复执行、失败回滚与精确配对版本读回列为 IMPLEMENTATION_TEST。隔离单 CHECK 探针已经证明错误目标与注入失败无变更，重复准备使用同一约束 OID，旧请求行摘要与同键回放一致，受限运行角色可写并回放新的标题提案回执。精确产品部署候选仍须做正常入口与回退配对验证，复用现有验证，不另建准备系统。

## 两库实测与内容试用的配置归属（2026-12-10）

运行基线是 36520 已部署的 `bcc61a4e30238c91e69b50785bf4abe315906940`，主线复核基线 `7dea6bfa5fdeadbdbea197866483a6c0f15423ca`。#1883 已将已知的命令 CHECK 更新为准确现行定义，此项不再纳入两库准备动作。现行应用继续仅会话。原图片 Agent 已启用的配置、模板、执行模式、开始快照及凭据登记仍由独立 `product_agent` 库持有，当前 36520 未装配 ProductAgent、ImageAgent 或 AgentConfig 对该库的运行连接。

### 原生权限与配套启动实证

- 在两份精确保留库副本上沿原生校验验证 Run、Invocation、AgentConfig、渠道凭据和路线对象。Workbench owner 负责原库 CONNECT 与既有 schema 的 USAGE，产品运行对象临时 CREATE 在同事务撤回。角色检查验证 Run 和价目 writer 读不到凭据密文、Run 不能改 Invocation 的计费模式、凭据 writer 读不到 Invocation、只有密钥 reader 有原读取权限。百炼仅缺省登记结构进行了隔离安装和幂等检查。事务中断后角色授权和缺失对象均回滚，原会话、消息、命令与刊登历史摘要保持。
- 商品 owner 的六个 Review 原关系和窄授权已用精确副本验证，原 Review 角色只有允许的更新列，禁止 DELETE、DDL 或访问刊登账本。隔离 PostgreSQL 按来源 /32、角色、目标库及 SCRAM 授权；拒绝错库、错来源与本地 socket。真实 36520 backend 共用已存在的网络容器，实测 Workbench 与商品连接到 PostgreSQL 时来源一致。现有网络容器重建未配置固定地址，适用授权只绑定本次实测来源；地址发生变化时服务保持失败关闭，由 PostgreSQL owner 重新核对，禁止放宽子网。采用前先确保 NOLOGIN 与新 HBA 已生效，在同一权限事务内启用 LOGIN、应用窄 ACL 并校验，失败时保持原角色关闭；提交后实测实际连接，回退先关闭登录、停止池并验零会话，再恢复该角色窄规则。
- 当前运行角色连接限额通过原四身份复核，保持现有池额度。完整内容启动会立即运行原点数恢复，现行商业库跨所有企业的 `model_invocation_v1` 预留数为零。正式切换前重新核对原商业资源和旧 Invocation，发现同一 owner 未决事实即停止启动，沿原账本处理，不能换新 Run 读历史。
- 用精确版本的真实应用组合函数加载隔离 Chat、Run、Review 和 Commercial，在无外网中经正常 HTTP 能重开原会话并返回 200。登录为替身，隔离商业库仅复制结构，移除本探针未挂载的 Shopify 能力后按原函数恢复隔离采集角色。此启动探针的供应商发送计数为零，未挂载 Shopify。保持原完整应用的正常刊登入口与回执验证留待配套候选最终自检。

### 必须补齐的配置边界

**BLOCKER（错误授权及配置事实双写，阻塞标题配套启动试用）**。当前 `WithProductAgent` 将通用 AgentConfiguration 接入新 Run DB；`productAgentCatalog.ReadCatalog` 仍列出所有注册项。以原试用企业和有权成员在普通 HTTP 实测，`GET /api/v1/workbench/agents/product.image.agent` 返回 `NOT_ENABLED`，而该企业在原图配置库已有 `ENABLED`。随后的正常、带新幂等键和缺省前置条件的 `POST .../enable` 返回 200，并在新库写出第二份 `ENABLED`。这个缺陷与数据库角色是否正确、是否发送模型、是否已配点数均无关。既有 36520 的仅会话模式没有图片配置入口，不能因标题试用放出另一个图片配置写入口。

最小设计候选为现有 `ProductAgent` 启动配置增加显式启用的内容配置范围，例如 `contentConfigurationOnly`。只允许与 `ContentOnly`、同原 Workbench 库上的 `ContentTasks`、与 ProductAgent 一致的现有原试用企业名单一起启用，并通过现有配置校验拒绝同时装配图片或私有 Agent 配置消费者。不改变其他实例的现有默认值。不更换现有公共 API 路由和账本，也不新建配置服务：

1. 通过 `cmd/current-application` 的原装配链，把该范围交给现有 `buildAgentConfigurationModule`。该范围下，`Handler` 仍由原 `productAgentCatalog` 提供权威定义，只接受 `product.content.agent`；复用同一目录作为详情、启停、模板及注册 Agent 执行模式的服务端校验。未入范围的配置查询直接按现有未开放/不可见语义处理，写入在读取或写入原 repository 之前被拒。运行时的 Claim 继续在当前 Run DB 同一事务核对 activation、mode、Run。
2. 现有 `Handler.Authorize` 在角色校验之上，使用当前已解析的企业身份与同一企业名单，限制读取和配置的全部入口。请求声明不能改变实际企业授权，Skill 未配置时维持原未就绪路径。旧图片注册、模板、模式、运行凭据和请求保持在原 owner 内；不复制，不给新库接旧图权限，不把旧图状态投影成未启用。受限组合只承诺既有 36520 能力加标题内容能力，旧图片配置不会从此入口开放。
3. 当前正式 Run、Review 与百炼准备命令按全库 owner 拒绝 36520 的既有布局，仍需现有原生检查的有界准备入口。该入口与上面的应用装配属于同一个交付，使用准确两库身份、原对象 owner 和用量 owner；禁止为了复用整套初装命令换库、改 owner 或安装无关 Skill 功能。
4. 用前述同一隔离启动路径先锁定 RED，候选必须证实有权原企业能访问商品内容 Agent，图片详情、模板/启停、模式写及不同企业的配置入口拒绝且零写入、原 Run/Review 权限和恢复保持。只用合成资格进行明确标题并验证人工采用，旧会话与原刊登回执读回，真实供应商请求与 Shopify 写入为零。校验本试用选项关闭时，其他实例既有配置行为不变。原价格/额度/渠道窗口仍按原 owner 分段准备，当前不得启动试用。

### 非正式范围探针

基线 HTTP 复现记录为 two-owner-startup.log。临时 Go overlay 则在同一个应用组合中复用目录和 Handler 授权，只给原试用企业商品内容配置。原会话和内容详情均 200。图片详情、启用、模板新建、已注册图片 Agent 的执行模式修改均 404，图片配置与命令摘要未变化。具有同等管理员角色的另一企业读取和启用内容均 403。two-owner-startup-poc.log 记录模型发送为零。该 overlay 不包含正式 manifest 字段、入口校验或部署，也未执行额度、模型资格或 Shopify 写入。隔离权限试验结束后关闭 Review 登录，验证零活动会话并按摘要恢复初始 HBA；实际实例权限及配置维持原状。

### 正式准备入口候选与维护身份

复用 `cmd/product-agent-runtime-prepare` 的生成与受控执行链，设计两个显式保留目标 `retained-content-workbench`、`retained-content-review`。现有 `run`、`review`、`platform-bailian-text` 各自的固定库 owner 不变。每个保留目标通过私有输入接收此前已读回并批准的准确维护锚；命令返回 `created`、`already_ready` 或拒绝等状态，外部渠道、价格和点数由现有业务入口承担。它不是通用 role、schema 名称或目标数据库接受器。试用启动前以实测权限与当前角色来源为准。

- **同连接锚。** 经原 36520 PG 容器的 Unix socket 使用现有仅维护时使用的 `postgres` session_user；应用角色不能调用。每个操作限定单连接、一次事务、原维护窗口，持该目标 advisory lock 后用该连接核对 system identifier、database OID、名字、原数据库和关键对象 owner、session_user 及 socket 入口。错误或漂移一律退出。应用的 TCP 来源核对由 Review HBA 预检及正式启动回读承担，不拿宿主 TCP 前置探针替代同连接核对。
- **Workbench 阶段。** 维护连接只在已批准目标上 `SET LOCAL ROLE shopify1842_workbench_owner` 发四个原角色的 CONNECT 与 public USAGE；临时 CREATE 限 `product_agent_owner` 与同事务。再以该对象 owner 复用 Invocation、Run、渠道和定价 grant 的原对象权限及资格登记约束。AgentConfiguration schema 仅在确认完整缺失且 `agent_configuration_owner` 已存在且不可登录时由原对象 owner 初始化，复用原对象授权、验证；不装 Skill、不复制旧图数据、不写启用项或实际模型资格。阶段提交前撤回临时 CREATE，验证相邻 Workbench 约束和 ACL，没有变更就保持只读。
- **Review 阶段。** PostgreSQL 权限 owner 先以 NOLOGIN 预置专用角色和新试用凭据，沿既有受保护入口仅加入准确 HBA allow/deny，保留旧文件可回退。核对服务命名空间与 PostgreSQL 实际来源，验证错库和错来源被拒后，由同一锚定维护连接在单事务内临时以 `source_acquisition_owner` 校验六关系并发窄授权，恢复维护身份启用 LOGIN，沿原完整校验确认。角色无成员关系或转授权，密码只走已有私有配置入口。本次角色维持有限并发池。事务提交后从指定服务来源验证允许正例与其它来源、其它库和 local socket 的拒绝；任何后验异常先关闭 Review 登录再核对，不启动内容入口。
- **部分完成和未知。** 两个角色段各自事务，不建立跨库事务或第二用量 owner。重复时只读核对两库均准确现态，现态的来源、约束、对象权和有效 ACL 与预期一致则返回已准备；完整缺失的另一段经原授权仍可单独准备，部分布局/权限漂移或提交结果未知时沿同一锚读 `PG` 对象及 ACL，保留仅会话，不能先执行再判断。显式验证已升级 CHECK 和旧回执摘要，不重跑 #1883；保全及回退只作用到实际变化。发布阶段仍依赖正式入口、完整候选、原商业恢复与原试用资格，不能用探针替代正式准入。

### 正式入口的准入文件

两个保留目标都使用 `--retained-anchor` 读取获批的本机私有 JSON 文件。文件指定 `systemIdentifier`、`databaseOid`、`socketDirectory` 和 `port`，且 DSN 只能指向这一 Unix socket。Review 由 PostgreSQL 维护者先装载三条有序规则，从批准的应用来源验证错库拒绝，并以另一来源验证同商品库拒绝，再登记精确批准来源 `reviewSource` 和检查时的 PostgreSQL 配置加载时间 `hbaLoadedAt`。不得在检查后重载配置仍沿用旧记录。命令匹配当前规则和该加载时间，再实际检查 Unix socket、环回错来源和默认库的活规则拒绝，最后才验证、开通或恢复 Review 登录。

主动暂停 Review 时，保留此前由商品 owner 发放的精确权限。完成 HBA 预检后，命令可识别已证实的同一暂停角色并恢复登录。既有但来历未证的登录角色、已漂移的权限、错误来源或证据失配会被拒绝，应用保留现行仅会话配置。需要恢复 HBA 文件时，先停用登录并确认零会话，保留数据库内原业务记录。

应用以 `productAgent.contentConfigurationOnly` 显式开启该范围。角色校验仍由原目录和授权程序执行，部署采用原企业唯一名单，保留已验证的前后端、库归属和可回退版本。
