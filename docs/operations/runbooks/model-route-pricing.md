# 企业模型与官网费率

2026-11-04 阶段更新：[企业共享合同](../../architecture/enterprise-shared-model-configuration.md#当前阶段决定参考价与估算2026-11-04)
已将本阶段收敛为平台维护参考价/估算参数，沿原配置版本用于报价与预算估算，并如实标为估算。
下文原“逐次适用官网价/完整分项/厂商完整费用硬上界才可执行”是历史实现合同，不能恢复为当前业务前置。
文字参考估算和按类别执行准入已在#1078工程接入；Flare 图片参考策略与原直连接线本轮已补离线实现，准确实现 HEAD 的 CI/最终工程复核见 PR #1078；真实配置尚未发布。
当前[Flare最小设计候选](../../architecture/domains/ai/openai-flare-image-generation.md#本次设计候选2026-11-04)明确估算预留、基础用量结算和原UNKNOWN责任，
D1“缺输入细分时使用较高输入参考费率”已获用户认可、原 Reviewer 架构复核通过；实现不授权发布或启用，真实运行/产品验收 NOT_RUN。
原单一配置/账本、预算与点数上限、权限/租户、幂等及不确定调用保护保留；
不授权发布真实配置、修改凭据/实例、调用模型/平台或改变实际扣款/恢复语义。

当前依据：[企业统一模型配置](../../architecture/enterprise-shared-model-configuration.md)、PR #1078。此前 #830 按用途、两个数据库分别发布及单计划 VIP 的方案已被本次产品决定替代；历史实现和执行证据仍按原 SHA/范围保留。

## 37544 平台文字账号

在平台设置的「模型与服务」保存供应商 Key，等待目录与参考价显示。按需刷新，选择准确的文字型号后点击「测试模型」。只有这一步会发送测试消息。正常回复、用量和费率都通过后可设置开放企业，再由企业选择用途。公开候选只说明供应商已公布，企业扣点按实际输入输出和标准参考价。查价失败先检查官方价目、时段和网络，再刷新。结果未知先查原记录，禁止重复发送。

仅在本次授权实例以 `modelRoutePricing.textTests.unifiedText` 显式启用，保留原两家文字授权、自动价、账号、授权时段和企业用途配置。`modelPins` 与 `documentPins` 按[网络边界](../../architecture/domains/ai/model-connectivity-test.md)分别指定。`miniMaxDocumentSet` 首项为唯一允许拨号的公网地址，全部十项逐次核对，包含重复项的次数。任一域名发生地址变化即停用对应请求，重新核实后再变更。无需新增表。更新前备份配置、数据库、运行版本和用途范围，核对原私有入口，保留旧应用和只读配置。回退前暂停新增发送并核对在途预留、账本和新协议价格。已有新增记录时不得直接用旧代码解释或覆盖，先按原恢复合同处理，保全现行数据。

## 平台模型渠道与企业按用途选用

[首版设计及验收条件](../../architecture/domains/ai/platform-model-channels.md)定义平台自持与企业自有渠道。平台维护者从「平台模型与服务 → 文本模型」打开型号，补充或关联参考价，再设置开放企业。新增渠道、轮换 Key 及停用从「管理渠道」进入。统一维护现有价目和汇率可直达「参考价格与汇率」。已向企业开放且具备同一用途准入条件的型号出现在「企业模型与服务 → 企业文本模型 → 切换」。企业自有管理通过指定自定义角色开放。自有渠道的厂商费用由企业直接承担，硕米只记录用量。平台渠道仍按原规则扣点。[计费方案及验收](../../architecture/domains/ai/enterprise-owned-model-usage.md)

后续经授权装配时，由现有 Run DB owner 的准备命令使用 `--target managed-model-channels`。沿用隔离的 `modelRoutePricing.writer`、`channelCredentials.managementWriter` 和已配置的保护材料。在可信运行配置中设置 `modelRoutePricing.platformMaintainerOrganization` 为实际平台维护组织。平台写入同时校验项目原生平台角色和有效成员。发送使用原受限 secret reader；租户不取得平台 Key 或价目写权。无可信平台维护组织时，平台渠道管理能力保持关闭。

### OpenAI 官方文本（gpt-6.2-sol）

在获准装配的实例中，由 Run DB owner 通过 `product-agent-runtime-prepare --target platform-openai-text` 为现有渠道登记启用此类型。平台维护者进入「平台模型与服务」，添加「OpenAI 官方文本（gpt-6.2-sol）」渠道，录入该项目的专用 Key 并保存型号。关联该渠道专属的 USD 官方参考价，生效的 USD/CNY 汇率由原参考价页面或已启用的汇率更新提供。选中开放企业后，该企业从「企业模型与服务 → 切换」选择。

「参考价格与汇率」默认只汇总当前生效外币价目需要的汇率。展开「管理汇率」可查看全部汇率记录、管理美元自动更新和手动维护汇率。校验与发布仍使用同一份价目和汇率。

开放要求私密运行配置 `modelRoutePricing.openAITextEvidence` 录入实际核对结果。每条证据包含 `connectionId`、`credentialReference`、`model`（`gpt-6.2-sol`）、`serviceTier`（`default`）、`version`、`purposes`、`maximumPromptTokens` 和 `maximumCompletionTokens`。用途涵盖目标企业启用的全部普通文本操作。现有用途定义提供调用成本上限和 `maximumMicropoints`。换 Key 后重新核对资格。录入 Key 和保存型号都可先完成，实际调用和企业开放按批准范围执行。[设计与真实资格条件](../../architecture/domains/ai/openai-direct-responses-text.md)

## 用户入口

### 企业渠道 Key 管理（PR #1096）

同一“模型与费率”页增加“渠道凭据”，可录入、轮换和停用本企业服务器已准入的连接。一份凭据供该连接列出的多个模型共用。只有单独获得 `workbench.ai.credentials.manage` 的企业管理者能进入；原模型配置、平台价格或 `admin` 角色名称不自动获得此权限。该权限通过现有企业自定义角色的“渠道凭据管理”模块明确授予，本交付不修改真实用户权限。

Key 仅输入、不回显或导出，不进入浏览器持久存储。提交后清空输入；保存不明时用原请求编号“查询本次结果”，未找到回执不证明未提交，不自动重发。轮换影响同一连接全部模型；停用保留记录、历史回执、在途调用与 UNKNOWN/费用预留。重新启用须明确输入 Key。保存不选模型、不测试真实连接、不调用模型或扣点，也不代替厂商撤销旧 Key。

服务器私密配置可选择 `channelCredentials.managementWriter`：仍使用同一 Run DB 的 `title_credential_writer`、独立连接池且 `maxConnections` 不超过 2，沿原保护材料和同一 credential Store/回执事务；不扩大普通 runtime、模型配置 writer 或执行 secret-reader 的权限。只验证已有 schema/角色，不安装或修复保留库、不改变集群角色连接限额。管理未配置时展示只读状态，不伪造可保存。

文本 binding 若只有 endpoint 摘要，需在可信 `modelRoutePricing.bindings` 中明确 `connectionEndpoint`；同连接也可复用已有图片定义的准确 endpoint，但须匹配全部文本摘要、适配器及图片 endpoint，不能猜测或由网页提交。关闭 AI 时管理 writer 可独立装配，不打开执行 secret-reader 或创建 provider/worker。浏览器 API 只接受 action/expectedRevision、首次账号备注和待保存 Key，绝不接收 writerDatabase、企业身份或任意 URL。版本为精确十进制字符串。

当前源码交付不代表任何保留实例已配置此入口；真实写入资格/保护材料保持 UNKNOWN，运行、真实保存/恢复、浏览器及产品验收 NOT_RUN。实际安装、服务器配置与真实 Key 操作须另行授权。

### OpenAI 模型资料检查

在「我的账户 → 企业空间 → 模型与服务 → 提供方与 Key」选择已保存 Key 的 OpenAI 直连。为目标成员的企业自定义角色明确授予「渠道凭据管理」与「测试渠道模型」。检查显示准确型号、结果和时间。成功表示 OpenAI 返回了指定模型资料，同屏显示「模型调用权限未验证」。本次检查不消耗硕米 AI 点数。

运行装配通过私密配置的 `channelCredentials.modelQueryEnabled` 显式开启。沿用现有 `ai_channel_secret_reader`、保护材料、同一 Run DB 去密视图和可信模型绑定。仅登记为 OpenAI 官方直连、准确绑定 `gpt-5.4-mini-2026-03-17` 的文本连接可发起。关闭开关或读取器准入失败时显示当前无法检查。实际厂商验收和实例变更另行安排。[独立设计](../../architecture/domains/ai/model-connectivity-test.md)

### OpenAI 账号的只读型号目录

在「模型与服务 → 服务提供方」或「提供方模型」进入已保存的账号。平台维护人员从「平台模型与服务 → 提供方模型」选择渠道。「服务类型」来自各提供方的公开资料，不读取密钥；只有匹配已批准渠道的成员才有「获取型号」。用户点击后仅读一次目录。登记、选用、设价与开放均由各自的原入口办理。

目录默认关闭，与单型号检查的 `modelQueryEnabled` 无关。私密配置 `channelCredentials.officialOpenAIModelDirectory` 保留原授权；`officialOpenAIPlatformModelDirectory` 可独立批准一条平台官方连接，两项不能指定同一连接或重复作用域。每项都绑定实际维护组织或企业、原连接、当前 Key 版本及模板；平台使用真实维护组织，不填写存储身份。符合权限的维护者只用当前渠道已保存的同一把 Key 查询，不需要增加一把 Key，也不在硕米目录中授予调用模型、定价或开放企业的权限。平台密钥轮换后，旧授权不会迁到新版本；核准后仅更新该项版本及重启后端，可先仅刷新页面查看入口是否恢复。认证拒绝、目录权限不足、连接失败、限流、没有可显示型号分别提示，不记录厂商原始错误或密钥。

调用固定为 [OpenAI 列出模型](https://developers.openai.com/api/reference/resources/models/methods/list) 的一次 HTTPS GET，不跟随重定向、不重试、不翻页、不保存结果。仅显示账号本页返回且与 [公开证据清单](../../../internal/integration/aicapability/routeconfig/openai_public_models.txt) 完全一致的 OpenAI 公开型号；型号的所属组织不是公开标志，不参与筛选、也不会传到前台；名单之外的名称不会显示，未列出也不代表账号不可用。清单于 2026-12-16 核对：每行首项为 [官方型号资料](https://developers.openai.com/api/docs/models/all) 所列页面的准确名称，同行其余项是该页面明确列出的版本。新增型号需核对官方原页并同步前端清单，不按前缀推断。服务类型单独按准确型号匹配，有公开资料但未归类的显示「类型未确认」。这不是模型调用测试。验收时使用隔离替身，勿用真实密钥做回归测试。

### 企业自有兼容账号的只读目录

在已获准使用自有普通聊天的指定企业，`aiWorkbench.registeredPlainChatEnabled` 和 `aiWorkbench.allowManualChatCompletions` 必须都已启用。仅在核实该网关及项目的只读目录、数据处理范围和无推理费用条件后，才可于 `aiWorkbench.compatibleModelDirectory` 指定已保存兼容账号的 `connectionId` 和当前数字版本 `revision`。未配置或换 Key 后不发送，服务端不接受页面临时提交的地址或密钥。由管理员主动获取，不会因保存账号、刷新或普通聊天而读取目录。详见[型号来源约束](../../architecture/domains/ai/model-connectivity-test.md#文字型号的登记来源)。

### 同一 OpenAI 官方账号登记文本型号

平台维护者从「平台模型与服务 → 提供方模型」进入原账号。同一清单保留已设置的型号，可在此将现有官方 Responses 适配的 [GPT‑6.2 Sol](https://developers.openai.com/api/docs/models/gpt-6.2-sol) 登记为草稿。提交不读取或调用 OpenAI，不更换原密钥。待核验的草稿不能关联价格、开放企业或给企业选用；目录看到的其他型号不自动加入。已选 GPT‑5.4 mini 的用途、报价、开放和实际模型保持原样。

默认没有该入口。试点经独立批准后，`modelRoutePricing.officialOpenAIModelDraftConnection` 只指定一条已登记的平台官方 OpenAI 连接；不复用目录读权限作为写权限。草稿回执沿原仓库持久保存，不推进旧型号的发布版本。无数据库迁移；回退时恢复前后端的原配对版本及旧私密配置，原型号仍可读，新草稿暂不显示，重新部署本版仍能读到。没有真实调用或实际可用性证明的草稿不能代替模型核验。

### 企业模型与参考费率

我的账户 → 企业空间 → 模型与费率（`/workbench/account/organization/model-route-pricing`）。企业拥有 `workbench.agent.configure` 的成员在同一处选择默认渠道和文本、图片生成、多模态理解三类共用模型，所有成员共用。保存时按类别/准确绑定版本校验完整选择快照，在原CAS事务一次保存；执行时只对实际消费类别fresh核资格和预算。未开放生图不阻止合法文字选择保存，也不因此获得执行资格；不创建第二current或pending平台。

企业选择不包含费率或密钥。平台维护者在同一页面的“官网价格与汇率”维护原币价目、官网来源、核验及生效/失效时间、地区、服务类型及必要的图片尺寸/质量。非人民币价目使用已核验发布的 CFETS 中间价；人民币使用恒等汇率。价格由平台权限控制，发布还需要 `listingkit.admin.write`；企业配置权限不能写官网价格或汇率。

平台扣点继续使用单一原账本；企业自有文本渠道仅记录用量。原平台维护的参考价、获准策略的计量映射和冻结汇率，经原算费与资源账本折算点数，1点=人民币0.01元。页面标明参考/估算，不承诺供应商逐次账单精度；不叠加代理零售价或服务费，不填写独立AI点价或每张固定扣点。图片 D1 仅在准确 Flare 参考策略中生效，其他现有策略不由文字/图片候选自动放宽。

1 AI 点 = 1,000,000 微点。原资源 owner 的余额、债务、成员月限/月计数、预留、实际结算、差额释放、事件及回执明确使用 `ai-micropoint-v1`；购买/试用商品源数量仍为整点，只在原可信 grant 边界检查溢出并转换一次。重复 source/key 不再次增加。其它资源和人民币分的数量单位不改变。

点数通过十进制字符串传输：图片报价和原始 proof 使用整数微点字符串及明确单位，页面按百万比例精确显示 AI 点；余额、成员月限、事件与审计使用服务端格式化的精确点数字符串。前端不以 `Number` 或浮点计算费用。

发送前按获准策略的预计量ceil预留，终态按该策略所需可信用量floor一次；既有精确策略保持各自准入合同。结算可低于预留或为零，差额沿原debt-first事务释放。缺基础用量、矛盾或金额超R继续UNKNOWN/保留R，不自动补扣或扣尽R；缺精细分项按对应已准入策略处理，不伪造零。原finalize key/proof、RecoverDue和输出恢复责任不变，不因改价或改模型重发。

业务页只读显示企业已配置图片模型和预留费用估算，不另选VIP或修改点价。原冻结计划、请求键、回执和 UNKNOWN 保留；不跨配置继续采用旧模型绑定。历史结果找回不借新模型生成。

## 新空库准备（仅说明，不是环境操作授权）

复用原 ProductAgent/Run DB 的 revision/current、原 CAS 和回执表作为唯一配置事实 owner。私密 manifest 使用 `modelRoutePricing.writer`，数据库必须匹配原 ProductAgent/Run owner；固定 `model_route_config_writer` 非 owner/非 DDL 角色，writer pool ≤ 2。不再配置文字/图片两份 writer/current，不同步两库，不从旧 per-operation、Image current、member 或进程默认配置兜底。

沿原安装器明确安装原配置关系、去密 credential metadata view 和窄权限；运行只验证，不 DDL/seed/发布。可信 `bindings` 是准确厂商/协议/地区/服务类型/费用预算/原更小token、字节、期限的准入描述，含准确reference/credential/endpoint、策略适用证据版本及price ID，不能充当第二份用户收费价目。文本描述的 shape 准入不要求填一个伪造官网价格；平台扣点渠道正式执行的完整 profile 仍必须持有 use-time 官网价/FX；已准入的企业自有文本渠道使用 `usage_only`，不要求价目或 FX，也不填写伪造价格。自有文本仍须通过准确型号/协议、当前渠道资格及原非货币用量与时限约束，范围见[企业自有渠道用量合同](../../architecture/domains/ai/enterprise-owned-model-usage.md)。

同一共享 reader 注入标题、内容、平台资料、选品、诊断、Chat 规划及图片 API/worker。各用途保留原 prompt/schema、调用次数和更小限制。渠道 Key 统一由当前 Run DB credential owner 管理，图片侧沿窄读取接口使用同一连接；图片副作用事实仍由原 Image owner 管理，不另存 Key、不扩大真实权限。

`imageAgent.generation` 仅包含 `enabled`、`unitVersion: ai-micropoint-v1` 和显式 `maximumMicropoints` 准入上限，不是价格。旧 `priceVersion`/`pointsPerImage` 不会产生可执行报价；API/worker 同一上限的一致性检查保留。缺共享current、适用参考价/FX、使用协议或该策略估算参数时拒绝新执行；响应缺该策略基础用量则UNKNOWN。原终态恢复不依赖新current，不将厂商完整硬界调查恢复为Flare前置。

已有单位缺失、混合或不完整的资源库不升级、不修表、不换算、不重新解释；明确拒绝。本文和实现均不授权安装、迁移、真实启停、真实配置发布、授予或结算保留数据。

## 当前未准入项

- 默认准确型号仍为文本/多模态 `gpt-5.4-mini-2026-03-17`、生图 `gpt-image-2.5-flare-2026-09-08`；界面可显示其未准入身份，不把常量写成实际 current。
- Flare 参考图片策略、适用估算参数及原直连装配按已冻结 f35 设计实现；仍须准确实现 HEAD 的 CI 与独立工程最终复核。不改默认/参数/预算，不把参考量称为厂商硬界或按张固定收费。
- C2-2已有准确SHA的限定消费链路与工程复核证据；现场绑定/准备和真实使用不能从源码或文字可用推定，运行/产品验收NOT_RUN。
- 文本包含已实现的受控OpenAI-compatible参考策略`reference-text-totals-v1`及原已准入映射；基础P/C/T须显式非负且一致，缓存细分不作参考策略前置。Google/Claude native缺相应mapper时仍未就绪，协议或价目存在不等于能结算。
- GRSAI URL-only 响应没有已准入的完整计费用量；现有传输组件不等于收费准入。新工作保持关闭，历史已记录结果按原事实处理。
- Qwen 已有 native 单图响应可验证输出张数和 1024×1024；仍须准确组织绑定、官方适用地区/型号/图片参数价目、FX、原上限及完整用量同时成立。离线合成测试不代表实际配置/真实运行通过。

发布前按原键保留原输入；ACK 丢失只查询同一回执，未找到或服务不可用都不授权换键重发。历史选择也须重新预览并重新准入。前端/离线自检、CI、独立工程复核和用户使用验收分开；运行、真实保存/恢复、浏览器、模型效果和产品验收保留 NOT_RUN，现场缺证据 UNKNOWN。

## Flare 图片参考估算的配置与恢复

平台原图片价目 `image.referenceEstimate` 保存预计输入/图片输出 Token、原操作范围、1024/auto 参数域、来源数量/像素/字节与提示词字节上限。只对 `openai-direct` / `gpt-image-2.5-flare-2026-09-08` / `reference-images-totals-v1` 生效。参数、参考价与 FX 经原发布版本和企业选择冻结，不填写 `UsageBound` 或虚构厂商硬界。缺参数不可执行；本说明不提供真实默认估算或发布授权。

原 R 向上、A 向下取整，均沿唯一微点算术与原资源账本。原页面费用预算投影同一 R/A；原 per-image 固定点价不会进入该策略。完整输入细分按对应参考价，缺细分按较高输入价；明确零基础计量可结算零，缺失不等于零。A>R 保留 UNKNOWN/R 和原证据，停止同企业同冻结绑定的新发送，不自动补扣、截断或重发；原键历史和终态找回继续由原 owner 处理。

base64 结果沿原不可变恢复包保存，不能把存储 ACK 丢失当成未调用或退款依据；坏图在可信用量满足 A<=R 时仍正常结算。仅恢复原事实/原对象，不调用 provider 重新生成。实际价目/估算、FX、凭据与发布状态 UNKNOWN；运行、真实保存/恢复、浏览器及产品验收 NOT_RUN。


## Eino 多厂商按需接入

沿[冻结用途设计](../../architecture/domains/ai/eino-model-admission.md)，仍在原企业三类模型页选择，不增加个人模型设置或网页 Key 输入。
模型和协议在受限配置的原 Definition 中声明，连接只保存企业渠道身份和秘密；同一合格连接可被多个模型引用。原BoundedAdmission按企业+ConnectionID共享10并发、5次/秒、burst15；不按模型引用增发额度，缺连接身份不回退为模型名限流。

| 用途 | AdapterKind | AdapterPolicyVersion | UsageMappingVersion |
| --- | --- | --- | --- |
| Gemini 文本 | google-generate-content | eino-gemini-v0.1.36-text-v1 | gemini-generate-content-usage-v1 |
| Gemini 单图意见 | google-generate-content | eino-gemini-v0.1.36-single-image-v1 | gemini-generate-content-usage-v1 |
| Qwen 文本 | qwen-compatible | eino-qwen-v0.1.9-text-v1 | qwen-text-v1 |
| Qwen 单图意见 | qwen-compatible | eino-qwen-v0.1.9-single-image-v1 | qwen-text-v1 |
| Claude 原生文本 | claude-native | eino-claude-v0.1.26-text-v1 | claude-text-v1 |
| 合格 OpenAI-compatible 单图意见 | openai-compatible | eino-openai-v0.1.13-single-image-v1 | openai-text-v1 |

上述新增用途只消费同一已发布 reference-text-totals-v1 参考费率，原 Mini 单图准确策略及 Flare/Qwen 生图仍走各自已准入用途和同一微点账本。
Claude 基础输入总量由普通输入、缓存读取与缓存创建的显式计数合并；缺任一组成不能按SDK默认零结算，继续UNKNOWN/保留预留。Google由显式总量与输入推导含thought的输出；无有效原始证据不按SDK归零。
Gemini 的可信 ModelProfile.ThinkingMode 必须显式为 low、minimal 或 budget-zero，并只给声明支持该参数的准确型号使用；例如当前3.8使用low，支持关闭思考的2.5用途可选budget-zero，不按名称自动猜测或回退。最终wire只允许对应thinkingLevel或零thinkingBudget之一，maxOutputTokens包含thought且仍受原上限约束，见[Google官方协议](https://ai.google.dev/gemini-api/docs/generate-content/thinking?hl=en)。
单图用途显式提供原 ModelProfile.ImagePromptTokenEstimate 参考估算，须留在原 MaximumPromptTokens/费用/点数上限内；Mini 保留原 3001/高细节策略。
共同 SingleImageInput 只携带准确来源/批准身份、内容摘要、MIME、字节与尺寸；不再携带 Mini 专属 detail/计量字段。来源图不冒充批准素材。

每个已开放文本消费者必须有对应的准确 operation profile，保留其 prompt/output 合同；只配置标题不能让其他文本用途假装已准备好。
存在渠道/厂商型号差异时，Definition.manufacturerModel 必须显式指向同一原价目中的厂商型号；Profile.ModelID 仍是发送给渠道的准确型号。
本批显式别名用于已消费的文本/单图用途；Flare/Qwen生图保持自身原准确型号合同，不借别名开放新生图型号。
原冻结 tariff 的 model 保留厂商计价身份，wireModel 绑定渠道型号；报价、最后门禁与结算复用同一组合，不自动去前缀、发现型号或开启备用模型。
模型厂商来源当前支持 OpenAI、Google、Qwen、DeepSeek 和 Anthropic 的已声明官方域；其他实际需要的协议/认证仍需沿原 owner 最小补齐，不能伪造可用目录或免费价格。

本段只描述源码交付和配置合同，不代表保留实例已更新、配置已发布或真实调用已验收；正式新安装仍用原初始化入口，不迁移保留库或建设第二安装器。
未准备好依赖继续显示原因；UNKNOWN、原预留及当前合同内原键恢复不因换型号/换 Key 自动改变。真实调用、效果、浏览器及产品验收保持 NOT_RUN。

## 原单图调用的明确拒绝、未计费恢复

沿[已批准恢复设计](../../architecture/domains/catalog/own-intake-provider-unbilled-recovery.md)，受控命令只恢复配置指定的原调用与原预留。它没有模型调用、商品保存、schema 初始化或通用退款入口。

入口为 `go run ./cmd/model-invocation-recovery -config <本机私密配置绝对路径> -action inspect`。默认 `inspect` 使用只读连接，输出原调用、预留、绑定摘要、证明就绪状态和已确认结算状态。配置文件必须通过现有私密文件权限检查，严格 JSON 限 16 KiB；不得提交到 Git 或打印数据库密码。

配置固定 `organizationId`、`memberId`、`invocationId`、`reservationId`、`expectedDispatchFingerprint`、`operatorId`、`approvalEvidenceId`、`observedAt` 和 `evidence`，数据库仅使用 `invocationDatabase` 的 `product_agent_runtime` 与 `resourceDatabase` 的 `commercial_owner_runtime`。不提供退款数量或模型凭据。受保护操作者先核验原请求关联、单次发送、明确拒绝及未计费来源，再登记来源摘要；摘要本身不能替代来源证明。HTTP 429、汇总零用量、账单已支付或单条控制台错误均不足以单独准入。

资格检查复用原模型路由 owner 的只读表授权合同，保留运行角色对已发布模型配置的合法读取。不要为通过检查而撤销正常路由读取权限，也不要临时扩大角色权限；路由写入、授予权限和无关关系访问仍须拒绝。准备命令与只读 inspect 使用同一资格边界。

`ai_invocations` 沿原 `PrepareRun` 的共享账本合同检查关系结构及指定运行角色的精确权限，保留 Account Audit 等原 owner 的合法读取授权。其他私有关系继续使用各自的闭合 ACL 检查，能力准备与 inspect 不撤销或改写已有审计授权。

只有另行获准真实账本恢复且证据齐备后，才把只读核对得到的 `proofDigest` 固定到 `expectedProofDigest`，显式设置 `resolveEnabled: true` 并使用 `-action resolve`。操作键由原调用派生，重复命令、并发恢复和原 owner 的扫描器复用同一原预留与 A=0 结算。原计费 owner 仍按原月份、债务优先及原事务处理；失败或响应丢失后检查同一身份，不创建新调用、不重发模型。缺证明保持原 UNKNOWN 和预留。

现有原调用库按其能力启用顺序准备。若尚无厂商拒绝证明列，先使用显式准备入口 `go run ./cmd/product-agent-runtime-prepare -target invocation-provider-rejection`。该目标只增加可空证明列及原 runtime 的精确列权限，不写原调用或账本，也不由服务启动自动执行。已经写入证明后，恢复与读取使用理解该列和终态的程序。

启用企业自有文本用量规则前，由原调用库 owner 在获准的环境运行 `go run ./cmd/product-agent-runtime-prepare -target invocation-billing-mode`。该入口验证现有表和有界权限，给原 `ai_invocations` 增加带取值约束的可空 `billing_mode`。已存在的行保持 NULL，原读权限、历史指纹和点数账本沿历史合同。原运行账号在插入派发记录时写入该字段。终态写入仍使用原调用号，运行账号没有更新此字段的权限。新空库使用完整合同，服务启动只做检查。

启用前先确认当前运行、恢复及用量读取均理解新字段。暂停新增自有调用时停用相应渠道，继续用当前程序读取和处理在途记录。

本次只完成离线实现和独立隔离验证。试用库准备、真实恢复和后续模型调用均未执行；原请求缺少供应商明确未计费证明，继续保持不可释放。

## 公用 GRSai 多图判断拒单恢复

沿[公用多图拒单恢复设计](../../architecture/domains/ai/grsai-platform-vision-rejection-recovery.md)，使用同一私密配置和 `inspect/resolve` 入口。在配置增加 `kind: grsai-public-image-planning-rejected-unbilled-v1`、原 `actorId` 与 `taskId`。证据使用明确的 400 拒单及与原凭据版本绑定的逐笔零用量、零扣费记录。额外的 `evidence.grsaiVision` 记录原响应时间、传输证据摘要、原凭据引用及已核实的证据状态。只有一个匹配项且同一次交接、不可变证据和金额指纹均齐全，才允许结清。配置和证明中只保存摘要及原引用，凭据正文和图片不进入该命令。

核对原预留的结算凭证显示消费零点、原冻结点数全数退回后，图片任务才显示「继续检查原图」。由原登录主体在原任务发起一次，过期时在同一次操作内记录新的限定有效期。刷新或查询只读。后继有且只有一个保留的调用编号，按原权限、来源、余额和渠道发布工作。若原拒单证据仍有歧义、没有看到零点结算或后继结果未确定，当前任务留待核实。

### 企业自有模型：经营动作协议（独立于普通回复测试）

- `modelRoutePricing.ownedCommerceActionTests` 只在已具备原模型管理 owner、独立受限 `ai_channel_secret_reader` 和原测试占用/回执账本的应用中开启。使用当前真实 IAM 项目与企业成员权限，所有企业自有 OpenAI 官方已登记型号复用同一入口；不配置固定企业、型号或新业务执行定义。新空项目由正式 Compose 原 native installer v3 安装原受限 reader、账本角色与应用配置；凭据留在既有模型专用私有卷，只有安装器可写、应用只读。已安装的 v1/v2 环境保持原标记和数据，不在启动时自动升级；不能仅把开关设为 true 冒称读者及账本已准备。
- 企业在现有模型配置页选已登记型号，点“测试经营动作协议”。先按官方价格核定一次合成测试，输入计数一次，最多一次严格 Responses 动作回复；不调用业务工具、不上传商品或扣平台点数，但供应商实际用量可能计费。保留原确认、短报价、幂等回执、已知用量结算与未知不重发。普通“回复 OK”测试不能替代此证据；HTTP 200 的不合规动作同样失败。
- 严格回复成功证明当前连接、注册/凭据和型号版本、厂商快照、严格动作 schema、使用量映射及原回执；缺少容量证据时仍显示“协议已核实、容量待核实”。模型页明确支持 Responses、结构化输出、固定快照以及 context window、最大输入和输出时，将官方事实、原文摘要、观测时间和有效期附在原不可变测试回执上。仅经严格测试且官方事实仍有效的型号可在现有企业经营用途中保存；两个不同合格型号复用同一选择入口。最新失败或未知、凭据轮换、注册变更、证据超过 24 小时或当前已观察的官方文档变化均取消当前资格。配置页面回读、选择不额外读取凭据或调用模型；没有已经观测的新文档时，已有事实最多有效至原回执期限。
- 配置就绪不等于执行就绪：现有经营用途明确提示“模型可配置，经营任务尚未启用”，其他用途不继承资格，亦不读取执行密钥。后续实际任务仅在现有项目数据外发授权和一次任务预算生效后，复用 [官方输入计数](https://developers.openai.com/api/docs/guides/token-counting)、[同参 Count API（含严格 text.format）](https://developers.openai.com/api/reference/resources/responses/subresources/input_tokens/methods/count)、[Responses 输出含推理的上限](https://developers.openai.com/api/reference/resources/responses/methods/create)，核对当前准确快照、官方价格和 [模型容量](https://developers.openai.com/api/docs/models)，按同一冻结完整请求计算与执行。价格档位上限不是容量，短动作测试也不能证明任意上下文容量。本阶段不允许实际任务执行；动态项目数据外发授权、平台付款风险 owner 和运行时计数仍待原业务接线。
- 新旧 owner 同时存在时分别核验：原目录、普通测试与媒体能力仍受原窗口及权限限制；经营动作配置使用同一目录按钮发出明确的新 owner 意图，不借用旧窗口。只有官方型号页明确写出的当前快照（包括明确写出同名的情况）才可用于严格测试；缺省别名、错误远端快照都不能生成证明，普通计价回退仍不变。
