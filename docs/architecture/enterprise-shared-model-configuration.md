# 企业统一模型配置与参考价格估算

> [#2095 业务用途选模](domains/ai/platform-model-channels.md#业务用途选模)于 2026-12-15 通过独立评审，`IMPLEMENTATION_READY` 限原合同所列既有消费者的逐用途指定、恢复和组合文案独立选模。原资格与计费限制继续有效。

> **现行适用范围**：本文持有企业共享模型选择、原选择快照、参考价估算、汇率、微点及原账本合同。后续[平台渠道与租户选用](domains/ai/platform-model-channels.md)明确同一配置 owner 的版本化局部类别快照、平台开放及双作用域凭据，替代原三类必须同时保存/全部合格的产品限制；[企业自有渠道用量](domains/ai/enterprise-owned-model-usage.md)明确自有渠道只记录用量、平台渠道按原合同扣点。其它模型/业务只引用这些规则，不另建当前值或账本。[多型号发布](domains/ai/configurable-text-models-design.md)、[Eino 准入](domains/ai/eino-model-admission.md)及[模型无关商品规划](domains/ai/model-neutral-product-planning.md)负责各自增量。当前仍须对企业所选文本模型检查已接线且启用的全部普通文本用途；原版将按单项用途覆盖列为 #1781 待评估事项，该部分现按上方 #2095 的准入范围执行。
>
> 原 2026-11-04 设计/Writer 授权和共享渠道分离的阶段证据见[固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/enterprise-shared-model-configuration.md#L3-L9)及 [#1093](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1093)。下文原候选、代码调查、试用与 Ready 只证明各自历史范围，现行技术不变量继续有效；不自动开放型号、发送或改变保留实例。目标界面遵循[在线原型权威](../product/final-ui-ia-authority.md)。

## 多供应商文字参考价

2026-12-20 [#2142](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2142) 在[统一测试](domains/ai/model-connectivity-test.md)的显式范围内扩展下节来源。使用固定官方公开价目或官方结构化目录，对照官方确切 API ID、币种、区域、标准同步档、上下文上限与有效时段。无价、重名、多档无法区分、缺少适用时间或存在无法计量的附加费均不签发。目录预览只作展示，不能授权、写价或代替执行报价。通过测试后沿原事务绑定；不接管其他手动价。新增预设的自动行不能通过普通编辑改写、删除或补造。自动价最长七天，遇分时边界提前截止，刷新失败不得延长。

企业原价目、点数单位、汇率和各用途费用上限不变。新增预设沿用 `reference-text-totals-v1`，用服务返回且核验完整的实际输入和输出 token 总量及冻结标准参考价扣点，不额外减免已计入总量的缓存，不重复计算推理。不承诺与供应商折扣后账单相同。人民币参考价扣点不重复换汇。原 OpenAI 缓存拆分沿既有协议。保留预留向上取整、实际结算向下取整、不得超预留、可信用量与业务成败分离及 UNKNOWN 恢复合同。

## 平台文本测试后的自动参考价

2026-12-19 依用户决定，替代[平台渠道](domains/ai/platform-model-channels.md)对本节自动价要求另行手工发布和关联的步骤，并扩展[测试价格来源](domains/ai/model-connectivity-test.md)的允许用途。原点数、汇率、用途、企业资格、选择、预留上限和历史结算不变。

- 仅部署显式启用，限定已批准的账号、地区、Key 版本、授权期限、测试操作员。沿原写权限，首次 POST 在原账本持久化并回读成功后，以同一仍有效的官方观察准备原币每百万 token 参考价，无需再填价。失败、结果未知、旧回执、页面读取不写价或重发。查价、写价和测试结果分开显示，失败保留原手工入口，回执丢失按现行价目和型号回读。绝不因价格给企业授权、切换、开启业务或另发生成。
- 原 PlatformPricesSnapshot 唯一现行价目。只读自动来源记录绑定账号、准确型号、凭据版、来源摘要、输入档上界和正式价格 ID/版本。客户端不能签发。其他发布和 FX 仅继承完全未改的行，手改即退出跟随。保留已有人工价，不凭域名或名称推断接管。37544 本次仅有一条已关联官方标准价，部署显式钉住该 Mini 的原价版本，在连接、来源、准确型号、档位和含缓存三项均与官网一致时接管，保持原 ID。缺价且未开放的正式型号在原账号锁下同事务写价和关联，已存在未关联的非托管价或冲突不覆盖。未启用通用文字资格的百炼设置和仅登记草稿只能在同一快照按账号、型号、登记版本保存不可执行的参考信息，不进入 Resolve。保留原业务资格核验。
- 沿用受限官方 HTTPS 与十进制解析，无凭据、不携带私有参数，限原标准文本。Mini 用 openai-text-v1 的输入、缓存读、输出；批准用途按现行价重算用量预算，不放宽原费用、点数和输入输出上限。[37544 平台通用文字资格](domains/ai/platform-model-channels.md)按其新合同处理，OpenAI 使用 openai-text-v1 区分实际缓存读。其余正式 OpenAI 全球和百炼北京沿 reference-text-totals-v1 未折扣总量估算，正式使用须完整输入上限落在已证实档内，模式不明确、非适用阶梯、别名不符不得套价。无有效 FX 不得扣点。只按原 Resource 冻结版本与实际用量结算，已发调用按原版本，不修改历史。
- 服务内受限价格维护身份仅对显式接管价和后续自动行启动时及每 6 小时核查，禁用、变更账号、撤销或过期即停止。重新拉取只读公开文档，在事务外完成。价变更新，未变仅剩余不满两天时续期，每次有效七天且不超过授权截止。网络或解析失败不续期，已过期不得执行。不得触碰非目标行、FX、企业开放集或模型选择。发布复用原版本、摘要、回执与比较后写入，锁内重读账号、登记、版本、授权和期限，冲突或结果未知不盲重试。模型改价沿用价格 ID，不重写原关联版本。
- 最小验证包括首关联、接管、手价保护、调价、换键和撤权、期限与并发、错档、原报价、重复回执及前端真实状态。公开文档可只读取价，真实测试由用户点击。

### 已核验型号首次关联失败的恢复（#2528）

依本次用户决定，仅替代本节及[平台渠道](domains/ai/platform-model-channels.md)中「只有原提交可首次挂价」的时间限制。恢复是同一笔平台普通文字测试未完成的价格关联。沿用原 AI 调用账本、平台渠道与价格事务。不扩展业务用途、费用、企业权限、服务账号写权限或模型发送路径。

- 原 POST 优先完成关联。失败或丢回复后，平台管理员的模型管理页在加载、测试组结束刷新及恢复联网时自动检查缺价型号，在可见且空闲时有界重试。仅单独的同源补价 POST 可续办，复用原指定测试人、项目、成员、当前登录与平台双写权限，提交前再核。读页、读回执、重放测试以及无用户身份的后台续价不得新挂价。不得缓存身份令牌、取供应商 Key、触发模型、重测或扣点。无权、离线或资料不全时保留通过事实，显示未关联及处理方法。
- 只认当前平台账号、端点、登记代次、凭据版、准确型号与版本、协议、策略及指定操作者完全一致的最新成功普通文字测试，账本用量已确认且无待结。由服务端取原请求键与证据并复核请求摘要。不认仅目录、聊天复用、经营动作、图片、企业自有、旧短句或失败及未知结果。带快照的 OpenAI 正式通路将原报价快照记录在同一测试事实中。无此字段时须用原到期时刻及当前官方资料精确重现原报价标识以证明快照一致，不能推断。旧时间只用于证据比较。以当前有效官方观察写价，原协议、币种、档位、地区、有效期和上限均须满足，快照或配置不符停止。
- 仅处理原可写正式价且仍未挂价、未开放的型号。保护原手工价、自动价、草稿估价、历史专项与显式 Mini 接管规则。事务外仅查官方公开资料，在原账号锁与价表版本约束下重核目标、原证据、当前授权、价格和有效期。按原测试键和原身份复用双回执、首联版本衔接及原子写入。只补目标，绝不改变开放范围、用途或模型选择。若首联推进登记版本，其他能力仅能沿经验证的同一首联双回执核对直接前版和本版的同账号、同型号、同能力记录，按时间先取最新再验成功，不把文字成功视为其他能力成功。并发、冲突、撤权及结果未知均先核对当前价目、型号与原提交记录，不盲重写。已完成的原键不再提交。未能证明安全时不写价，不以重测代替恢复。
- 只有官方资料明确证实快照变化时，才允许手动核验受影响的能力。缺少快照或无法还原历史报价只暂停关联，不能据此抹去已通过结果。平台已保存的型号设置草稿仅在同一账号、同登记代次、同凭据、同型号的首联双回执证明直接前版时保持可见并在原容量清理中保全。读写都核对当前登记，旧页面不得用前版写入。
- 验证首次回滚、冷启动、重复和并发、不同账号同名、过期与变更、未授权、手工价冲突和恢复后不重复测试。仅隔离供应商，独立复核与 CI 后合入，备份后只更新 37544。

### 各供应商和能力的参考价恢复（#2532）

依据用户决定，扩展 #2528 的恢复范围。仅替代其中对同目标可升格自动估价的排除及能力详情只查当前展开型号的限制。平台与企业自有共用 AI 核验账本、官方费率目录和现有核价协议。所有已接入协议按实际能力处理，不按型号维护名单，不新增供应商、测试或扣费通道。

- 模型管理页加载、测试后刷新和恢复联网时，按有权限的服务端清单在页面可见且空闲时串行、限次重试。按组织、用户、成员、来源、连接、凭据与登记、型号及版本、能力隔离。清单只读本地事实，只列当前账号、凭据、登记、型号版本、项目、策略和协议均匹配的最新已结算成功测试的缺价项。目录、分类、其他能力、其他租户、业务回复复用及经营核验均不能代替原付费测试。失败、未知、待结算、失效及权限撤销不得自动尝试发送或开放。
- 平台普通文字仍只通过 #2528 的授权 POST 和同一价格事务续办。唯一草稿例外是原提交已允许升格的百炼同账号、同凭据、同型号版本自动估价，且已有正式策略下的成功测试，仍无正式关联、无开放、无手工价或其他价冲突，沿用原时间、容量和版本校验。OpenAI 无单列快照的精确型号仅在无冲突证据且用当期资料能精确还原原报价标识时恢复。别名快照资料暂缺不将原正式价降格，不延长原有效期。明确变更仍按原合同处理。
- 双方看图理解、图片生成、图片编辑和企业自有普通文字使用现行公开费率，沿用能力详情的同源只读 GET，仅接受指定型号、版本、凭据版和单项能力。服务端在读取前后核实当前身份、权限、目标和原能力证据，并按原官方适配复核现价、快照、协议、限额和停发条件。重用原有短期费率缓存，补查不得取得 Key 或请求模型，不写平台价格、授权、选择或调用账本。自有文字直付的测试资格不因展示价暂缺而改变。
- 资料暂缺时保留通过事实与已有范围，显示等待恢复和处理方法，跳过该项付费测试。缺价状态不得作为发布、选用或执行凭证，撤回原授权仍可用。恢复后重新读取原视图，能力凭证及价格仍由原路径核准。价格恢复不跨能力，不更改授权、选择、计量、停发或费用上限。无法核准、协议或快照确实变化，沿用原拒绝条件，不能用历史价格恢复业务资格。
- 隔离验证两种来源、四类能力、跨供应商、原提交回滚、冷启动、断网恢复、重复与并发、授权撤销和版本变化。核对模型发送次数、账本、授权和配置均未被恢复额外改变。不以真实测试验收，未经用户点击不调用模型。

## 当前阶段决定：参考价与估算（2026-11-04）

用户决定以可追溯参考价及费用估算支持实际业务，不再将逐次厂商精确价格、细分优惠和完整厂商费用硬上界作为本阶段开放前置。旧调查 CANCELLED / DEFERRED，未知证据不改为 PASS。原决定全文见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L7-L33)。

一处共享配置、原版本化价目/FX、输入和调用限制、原量纲/预算/资源事务保持；页面标明参考/估算，不冒充供应商实际账单。原基础计量缺失、矛盾、超预留或结果不明仍按原合同 UNKNOWN，不伪造 Complete/BoundEvidenceVersion、不默认扣尽预留、另定按次价格或接受差额损失。自有渠道独立用量合同优先，不要求其点数预算或参考价。

### 本批文字流程的接口与分工

用户随后明确按参考价/费用估算继续，由 #1075 原 Writer 在原工作区贯通市场调研→智能选品的离线完整流程，
与本公共 owner 协调接口；每项 ¥0.30/20点、两项合计 ¥0.60/40点及原两调用/更小限制不变。
本公共 owner 接受如下有界修正，复用原配置、预算、Invocation 和资源事务架构；不新增公共框架或重复全局评审：

- 参考文字计价策略使用明确版本 `reference-text-totals-v1`，沿原 tariff 的 `UsageVersion`、usage 的 `MappingVersion` 绑定，
  `PriceVersion` / `FXVersion` 继续冻结平台参考配置；不新增计费事实 owner、Invocation 列或余额。
- 本策略按可验证的 prompt/completion/total 基础计量估算，必须具备显式、非负、加总一致且不超过原限制的基础字段。
  缓存细分不作为必需前置；本策略不应用缓存优惠，不能把“未观测缓存”解释成厂商实际零缓存。
  `Complete` 只在该明确策略所需的基础计量全部满足时成立，不冒充厂商全部收费分项已证实。
  未改变的多模态/图片策略不由此自动获得文字策略资格。
- 参考估算使用原非负费率/冻结 FX/整数算费及原 ceil R、floor A；A 是本系统按配置的实际结算量，
  不宣称为供应商精确账单。估算标识由冻结策略版本派生到原报价/结果投影，不另持久化一份收费结果。
- 此策略不需要 `BillingTimeUTC` / 厂商计价时点或峰闲窗口。原 `BoundEvidenceVersion` 不得填假厂商证明；
  新参考策略只绑定真实配置/策略及原 profile 身份，撤下只为厂商硬界服务的准入检查，不以空字段放宽权限/预算。
  完全缺失或矛盾的基础计量、超原限制、发送结果未明继续原 UNKNOWN / 保留 R / 不重发；不默认扣尽 R。
- 一处配置不等于三类都已选择或可执行。依[平台渠道合同](domains/ai/platform-model-channels.md)使用同一 Repository/CAS/current/回执保存版本化局部类别快照，
  校验选择身份/版本、组织与权限；当前业务执行时只对所消费类别 fresh 核技术资格和预算。
  未开放的 image consumer 不作本批 text 的前置；未就绪类别明确不可执行，不创建第二 current、pending 平台或假 Ready。
  每类内已经开放的消费者/用途仍须一致，不允许跨类借用凭据或价格。此为本批核心文字路径对旧“三类全 Ready 才可保存”的收敛。
- #1075 原 Writer 为本次文字估算与必要公共调用点的唯一代码写入者，本 owner 只同步设计，不并行改公共生产文件。
  范围限原 tariff/usage/profile、平台参考价、SharedModelService/SharedCatalog、原 runtime 装配、受控 DeepSeek mapper、
  原 Invocation/账本消费者的必要投影和相应回归；不接手本批无关 Flare/多模态执行或真实配置准备。
  若实现确需新增状态、schema、资金/恢复 owner 或改变缺基础计量处理，停止并报告；原 Reviewer 仅按已有授权做必要增量/最终工程检查。

### 本批公共增量接入与组合验证

原 #1075 公共参考策略、单次预算、显式零用量及装配补全的准确证据见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L61-L80)。保留 `Definition.MaximumMicropoints`、`reference-text-totals-v1`、原每项20点/两次调用的限定研究选品合同及更小实际限制；仅可信显式零且符合策略的终态可结算 A=0，不等于 no-send。原同键配置补全不新增第二定义，已准入协议/字段及预算不由历史组合扩大。真实运行、配置发布及验收分别查原 Issue/PR。

### Flare 图片参考估算冻结设计与本轮实现

[#1078](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1078) 已合并，准确实现 HEAD `d9a5c7bd3351b66a23fc66259e459d91333e86ad` 与[最终工程回执](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1078#issuecomment-6621017107) 证明限定离线交付。原 [Flare 冻结设计](domains/ai/openai-flare-image-generation.md#本次设计候选2026-11-04)、`reference-images-totals-v1`、单 effect 单次直连、原恢复包与账本不变；R 按冻结参考参数估算，A 用可信基础总量，完整细分用分项价、缺细分按 D1 较高输入价并标明估算。缺基础事实/矛盾/超 R/发送未知保留原预留与 UNKNOWN，不重发；超 R 观察按原事实与同企业同冻结绑定门禁阻止新发送。精确硬界仍 UNKNOWN，不恢复为前置。当前现场/真实费用/产品验收不由工程通过证明。原设计与当时状态见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L82-L88)。

## 历史限定安全基础与原实施记录

原 Independent Architecture / IMPLEMENTATION_READY 限定安全基础及用户“不做两套计费”的完整记录见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L90-L114)。唯一平台扣点路径：冻结参考价与 FX、可信用量、微点 → 原 Resource 预留/结算；`OfficialModelTariff` 不持余额，旧 `ModelPointTariff` / 固定图片点价不恢复。自有渠道仅可信用量按后续合同。旧 Draft、未接通与前置调查仅适用原时点；#1078 已合并，不等于现场可用。

## 1. 用户结果与已确认决定

企业配置人员在一个入口选择文本、图片生成、多模态类别的有效共享模型，成员沿原业务权限使用。渠道+准确型号是身份，未选择或资格不足明确不可执行；不是每人、每页或每次分析另选模型。原默认 OpenAI 及精确型号、官方价不额外加价、汇率/微点/权限的 U1–U6 决定详见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L116-L144)，按后续 [平台渠道](domains/ai/platform-model-channels.md)、[自有用量](domains/ai/enterprise-owned-model-usage.md) 和现行参考估算解释，不当作真实发布或三类全量开放。

页面以[模型与服务](domains/ai/model-and-services.md)及[在线原型](../product/final-ui-ia-authority.md)为准；模型选择不改业务模式、prompt/schema、权限或调用限制。按单项文本用途覆盖仍待 #1781 产品决定。

## 2. 原调查与当前最小复用

原调查、当时未映射协议、六类文本消费者和历史接线状态见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L146-L165)，不再作为现行缺口清单。配置、资格与凭据沿 [平台渠道](domains/ai/platform-model-channels.md)、[多型号发布](domains/ai/configurable-text-models-design.md)、[Eino 准入](domains/ai/eino-model-admission.md)。模型无关[规划](domains/ai/model-neutral-product-planning.md)与[项目卖点](domains/ai/model-neutral-project-selling-points.md)首片已合并，真实资格和其他用途不外推；Flare #1078 的限定工程范围见上文。免费 Tool 不包装模型调用，看图不等于生图。

## 3. 统一配置的含义与 owner 候选

以下为现行共享配置不变量及原冻结字段/事务合同；旧具体选项、价目及仅平台费用的条件按现行专项合同解释。

### 3.1 一处维护、同一事实、各业务消费

[平台渠道合同](domains/ai/platform-model-channels.md)拥有当前类别局部选择、双作用域凭据、平台开放与用途资格。实际渠道+准确型号/版本固定；默认不等于失败时自动切换。配置缺失不以代码常量、全局 Key、他企凭据或旧 current 兜底。平台 credential owner 与消费企业分开，自有渠道管理权不等于企业模型切换权。

原 `aicapability/routeconfig` 在原 Run DB 维护唯一 revision/current、CAS 与回执；每次只冻结相关类别摘要、binding 及适用价格/FX，不跨库双写，不因无关类别变更使本次报价失效。ImageAgent 保有原 intent/effect/结果 owner，不维护第二模型/价格 current。原默认身份、存储和接线设计见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L169-L195)。

### 3.2 contract → implementation → injection → consumer

| 事实 | 当前 owner / 接线 |
| --- | --- |
| 渠道地址、凭据及版本 | 原 channelcredential；平台/企业作用域沿平台渠道合同 |
| 目录、用途资格、开放企业、企业类别选择 | 原 routeconfig、同一 CAS/reader |
| 文本 / 多模态 / 生图 | 原 consumer 的 Prepare/ModelProfile 或 GenerationIntent/quote；各自保有 prompt/schema、用量限制和业务授权 |
| 参考价格、FX、Invocation 与资源 | 平台原价目/FX、原调用与 effect、原 Resource；自有只记录可信用量 |

选择保存不等于所有类别可执行；只对该类别当前受影响用途核资格，未开放类别不阻塞合格类别，最后发送仍 fresh 核授权与冻结身份。具体原装配及旧阶段缺口见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L197-L217)。

### 3.3 选择、价目、汇率与执行快照的字段合同

下表是设计字段，不是已注册的 Go 类型、数据库表或 HTTP 路由。
继续由原 `aicapability/routeconfig` 维护发布事实，在同一个原配置 DB 扩 revision/current 的
有界 payload/scope：平台维护的价目/汇率与企业选择分开，不建立新的控制服务或数据库。

| 事实 | 必需内容 | 写入及作用域 |
| --- | --- | --- |
| 企业三类选择 | verified organization、revision/parent、默认渠道引用、三类 binding ID/准确版本、各类别选择摘要、actor/time、原 key/指纹 | 现企业 Agent 配置权限者；一个企业发布快照，本地事务 CAS，不能改价或凭据。 |
| 可信 binding | provider/channel/model/snapshot、协议/endpoint digest、凭据 owner/非秘密引用及准确版本、支持类别/用途、adapter/usage 版本、token/bytes/deadline 硬上限 | 原受限 provision/准入维护者；实际凭据仍在其原 owner，不进入选择/价目 payload。 |
| 官网价目 | 准确厂商/model/地域/服务与处理档、收费分项/单位/币种/严格十进制费率、来源/核验时间、有效区间、不可变 price version/digest | 原平台维护者；服务端确定适用价目，企业不能提交自己的价目值。 |
| 汇率 | 外币、原公告单位/日期/来源、归一 CNY/1外币的值、生效/到期、不可变 FX version/digest | 原平台维护者；人民币明确使用单位换算，不读取任意企业汇率。 |
| 有效执行快照 | org/actor/member、类别/operation/原业务模式、选择摘要、精确 binding/凭据版本、价目/FX/数量单位版本、prompt/schema/输入摘要、各硬限制 | 原 Prepare/quote owner；只读组合前三类事实，再沿原 snapshot/intent 持久化。 |

同一价目 key 的已发布有效区间不重叠，服务端按准备时间选择唯一有效项；
没有、过期、冲突或无法映射收费分项时明确不可执行，不靠企业旧快照兜底。
平台调价/更新 FX 后，新准备自动读新有效版本，企业不必重选相同型号。
报价有效期不越过已知官方调价或 FX 到期边界；发布变更与时间生效都由最后发送门禁核对。
历史按原快照展示，不使用今日价目重算。平台公共价目不包含其他企业身份、模型选择或凭据。

各类别摘要只含会改变该类别选择/准入的值，不含 UI 标签、发布时间和其他类别选择。
有效执行摘要另外绑定准确价目/FX/数量单位及该 Agent 的 prompt/schema/限制；
同型号文本与多模态执行分别保留类别、operation、输入和原业务权限，不能互换报价。

### 3.4 发布、读取、撤权与幂等

1. 企业发布只接受[平台渠道合同](domains/ai/platform-model-channels.md)规定的本次类别合格 binding 引用和 expected revision；org/actor 从 verified identity 取得。
   当前允许按类别首次选用；所选类别实际已启用消费者资格不满足即拒绝本次发布，不修改其它类别或造假 Ready。
   未就绪的预览不产生发布回执，不得从请求体接收就绪状态。成功发布仍不代替最终发送门禁。
   原平台维护 API 独立检查平台维护及发布权限，企业选择 API 检查 `workbench.agent.configure`；
   不能因同一页面而合并成可写价目/凭据的企业接口。读者只得到当前企业可用的去密投影。
2. 校验读取原凭据 owner 的去密元数据和当前准入描述，核全体已开放消费者、类别和原硬限制。
   预览保留不可用原因；发布和执行分别拒绝未满足条件的 binding，不以发布快照代替执行许可。
   图片凭据与配置跨库读取不能承诺原子；发布提交前后若凭据轮换，已发布选择可立即变成
   NEEDS_CONFIGURATION，回执仍真实存在，执行再次 fresh 核验并拒绝失效绑定。
3. 原配置 DB 中先按 org/actor/key 找回已存在回执并比较原请求指纹，再锁 current、核 expected revision，
   插入不可变 revision 并 CAS current；无跨库写、不持有配置事务进行 provider HTTP。
   唯一冲突回滚后读原回执；COMMIT ACK 不明只查询原键，不能换键或从浏览器推定成功。
4. 新准备通过同一 reader 取得企业类别选择与当前有效价目/FX；各消费者不缓存第二份当前值，
   也不让 ImageAgent DB 的旧 current/points-per-image 成为另一选择或计价来源。
   reader 故障拒绝新执行，原已记录结果/账单的读回不因此重新调用模型。
5. 原 Prepare/Start 重放先查原键/原回执。后台调价不会把相同用户意图自动变成另一份报价，
   原准备可读但过期时不能发送；改变图片/模式/用户选择等请求意图仍沿原冲突合同。
   最后发送比较原冻结类别/准入/价目/FX、fresh 业务授权与实际凭据，漂移要求新显式准备，
   不在同一次 Start 中静默换模、改价或追加 provider 请求。
6. 已通过最后门禁的原一次发送按原快照完成/结算；配置发布、企业撤权和取消页面不伪造远端取消。
   新请求/下一步骤继续执行原 fresh 门禁。相同价目/FX 内容重新发布的新版本仍有不同身份，
   不通过 A→B→A 复活旧报价。UNKNOWN 找回只读原事实，不借新模型/凭据重发。

### 3.5 最小消费改动与新安装

文本原 resolver 从业务用途 map 改为“operation→所需类别”的固定映射，再组合该 Agent 的
prompt/schema 与其更小限制；工作台规划等原独立命令、配置快照、run/claim owner 保留。
图片 worker 增加原配置 owner 的受限只读 reader，经原 factory/intent 使用准确 binding；
不移动其生成/批准事实或将两库 current 做同步。多模态按 #1078 原受治理 Model 执行，免费 Tool 保持。
三类 consumer 的启动验证检查相同配置 schema/数量单位与所需 reader 权限；只验证、不 seed 或变更数据库。
后续安装只为获准新空库安装所需版本/读取角色，不自动升级保留库、创建实际默认密钥或发布真实配置。

## 4. 官方价格与点数换算候选

以下保留原价格计算及微点合同。涉及原精确分项/硬界的要求只适用对应冻结策略；现行参考文字/图片策略按页首决定和各自批准的显式基础用量合同，自有渠道不走点数报价/结算。

### 4.1 价格证据与原币种

平台按实际渠道、准确型号、地区、服务/处理档、适用计量策略、计价单位、币种与有效版本维护可追溯参考价，不由企业随意加价或输入费率。旧准确官网分项和候选模型的证据见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L279-L304)；不把历史公开报价当今日有效配置。美元参考汇率自动更新按[原自动汇率合同](domains/ai/automatic-usd-fx.md)的已批准范围，非新服务。

### 4.2 换算与精度

当前批准的资源购买价是 `1 AI 点 = ¥0.01`，本候选保留该购买关系。
候选：`实际点数 = 官方可计费用量 × 适用官方单价 × 冻结人民币汇率 ÷ ¥0.01/点`；
人民币价目汇率为 1。非 token 收费先按准确官方单位计算金额，不伪装成文本费率。
计算使用严格十进制定点/有理数和检查过的整数，禁止浮点累积或先把小额费用取整到人民币分。

发送前预留保守上界，最终按完整实际 usage 结算并释放差额；预留数量不代表最终收费。
有思考收费必须计入完整生成量；输入模态不能重复加总；缺字段、矛盾或超界不能当零结算。
官方价/汇率/精度版本进入同一 quote/profile/input hash 和原结算事实，不能只写页面文案。

原 `ModelPointTariff.Points` 曾将单次用量向上取整到整数点，现已退休。
例如官方金额 ¥0.002 对应 0.2 点，当前公式不能沿用旧逻辑扣 1 点。
当前新空库合同在原资源 owner 内使用更细定点数量，展示层仍是 AI 点；
`1 点 = 1,000,000 微点`，预留向上/实际最终向下取整，差额边界见 §4.5。
该规则已完成限定基础架构及工程检查；只用于合格新空库，不重解释保留余额，不称“无舍入误差”。
原购买授予、成员月限、预留、结算、退款/释放和展示须使用同一版本的数量单位；
预算比较与溢出保护必须覆盖换算前后，不能只在最终扣款时转换。
不另建余数钱包/分摊账本/周期结算平台来绕过精度设计。

### 4.3 OpenAI 三类默认模型候选（产品设计已认可）

原用户认可的文本/多模态 `gpt-5.4-mini-2026-03-17`、生图 `gpt-image-2.5-flare-2026-09-08`，以及 2026-11-03 公开价、Standard/Batch 区分、地区附加费、能力及选择依据见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L326-L350)。仅历史产品默认身份，不等于当前已发布价、凭据或用途资格；不将这些价格写入新业务代码。

### 4.4 参数、usage 与原架构接缝

原 Mini 参数、单图 detail/patch、Flare Images 请求及完整分项 mapper 的准确约束见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L352-L381)；按原冻结用途适用，不推广至其他型号。C2-2 仅原单图一次调用；Flare 原单 effect 直连及 D1 参考估算见上文与 [Flare 专项](domains/ai/openai-flare-image-generation.md)。旧完整硬界证明已退出阶段前置；实际 wire、用量、输入/输出/时间/预算守卫与原 UNKNOWN 不变。不用默认零值、推测分项或叠加重复计费。

### 4.5 汇率、微点与权限候选（产品规则已认可）

**汇率候选**：平台维护者按工作日核验并发布一版 USD→CNY，来源建议采用
[中国外汇交易中心人民币汇率中间价](https://www.chinamoney.com.cn/chinese/bkccpr/)。
其页面明确交易中心受人民银行授权每日计算和发布；本轮只核出处，不将页面数据读数当本产品已发布汇率。
记录原始单位、公告日期/来源、归一为“人民币/1美元”的值、生效/到期与服务端版本。
非工作日可明确引用最近公布值，但仍须有有效期；缺失/过期拒绝新报价，不默认 1:1 或任意汇率。
准备时展示并冻结汇率；未发送时相关版本变化须重新准备/确认，已准入在途按原冻结值结算。
原候选不新增自动抓汇率任务；2026-11-12 后以[自动汇率候选](domains/ai/automatic-usd-fx.md)的准入状态为准。不改动任何保留账户或供应商结算安排。

**精度候选**：保留 `1 AI 点 = ¥0.01`；原资源 owner 内 `1 AI 点 = 1,000,000 微点`，
前台以 AI 点显示，必要时披露至小数后六位。所有原资源金额/月限/预留及账单字段绑定同一数量版本。
预留上界向上取整到微点；实际完整金额只在最终一步向下取整到微点，避免多扣。
每次实际扣量与理论折算差额小于 1 微点，即小于 ¥0.00000001；用户已认可该舍入取舍，
不称完全无误差、不建立跨调用余数事实，也不因此放宽供应商原币种成本上限。
已知精度舍入与缺失 usage 的 UNKNOWN 必须区分，不能用舍入规则把缺失成本记零。

纯数学例子：假设 2,000 非缓存输入、500 输出 token，按 Mini 上表费率为 USD 0.00375；
若仅为举例设汇率 7 CNY/USD，则为 ¥0.02625 / 2.625 AI 点（2,625,000 微点）。
汇率 7 不是当前实际汇率或建议固定值，本轮未发布任何汇率或真实费用。

**权限候选**：平台维护渠道/合格型号/官网价和汇率；企业已有
`workbench.agent.configure` 权限者在合格列表中选择三类默认型号，成员读取并按原业务权限使用。
企业选择不能改变官网价、凭据、成员月限或其他业务写权限；角色到现有权限的授予映射保持，
新选择动作必须检查有效权限，不能以 admin 标签推定许可。本轮未授予、撤销或读取真实用户权限。

### 4.6 原始 usage、收费分项和精确换算

新的计量字段归原 Invocation/图片 effect owner，保留实际来源和 immutable proof；
不从 UI、模型输出正文或新当前配置补造用量。建议原计量事实增加 schema/usage 版本、
已观察的分项及完整性标志、价目/FX/单位引用、理论金额与最终微点量，沿原记录事务保存。
实际终态同时保存足以复算的原冻结费率/FX 数值、来源版本和摘要；这些是本次执行证据，
不是另一份当前价目。恢复不依赖今日价目/汇率或其服务可用，不按今日值重算。
只保存守卫核验后的计量片段/存在性和安全请求引用，不存 Key、图片二进制、隐藏思考或完整原始错误正文。

| 协议/用途 | 正式计价分项和等式 | 缺失/矛盾处理 |
| --- | --- | --- |
| Mini Chat，文本/图片理解 | P=prompt、C=completion、T=P+C；K=已观察 cached prompt，0≤K≤P；非缓存输入=P-K。费用=(P-K)×非缓存输入价+K×缓存价+C×输出价。图片输入已在 P 中，不另加一次。 | 必需总量、缓存明细或适用语义缺失时不能按全价/零缓存代替；保持 UNKNOWN。C 中思考等细分不再次收费；与准确 schema 矛盾或出现未支持收费维度拒绝结算。 |
| Flare 直接 Images API | I=输入总量=文字输入+图片输入；O=输出总量；T=I+O。文字/图片输入分别按价目，Flare 已准入 image-only 输出按图片输出价。若输出分项存在，必须与 O 一致。 | 必需字段/分项缺失、负值、加总不符、未知计价单位或非预期文字输出保持 UNKNOWN。该直接 API 不应用 Responses 生图缓存优惠。 |

字段存在性和整数范围必须在原 raw response 解析时保留；禁止先经默认零值 DTO 后再声称存在。
完整的全零用量也需与缺失区分：仅在已准入协议能证明明确终态失败且所有用量确实报告为零时，
作为“已发送、已观察零用量”处理，不改写成 no-send。该终态证据类型需随原账本新 schema 一并复核；
不改变 HTTP 超时/无 usage 继续 UNKNOWN 的规则。成功图片/文本与零输出矛盾时拒绝该 proof。
新合同不自动把原未知调用重新分类，原 no-send 释放仍须原完整未发送终态证明。

费率统一存严格十进制数及公开分母单位，token 候选为“每百万 token”、价格小数至六位；
USD→CNY 候选至六位，保留官方公告原精度和单位，超过支持精度拒绝发布而不静默舍入。
本组三类默认均按 token 计价，设 rᵢ 为放大 10⁶ 的原币种每百万 token 单价，uᵢ 为各分项用量，
F 为放大 10⁶ 的 CNY/1原币汇率，则 `S=Σ(uᵢ×rᵢ)`，精确原币金额为 `S/10¹²`，
精确微点为 `S×F/10¹⁰`。人民币价目 F=10⁶；不能直接把公告中“每100外币”的数字当 F。
本候选用受长度限制的整数/BigInt 完成加总和除法，最终才 floor 实扣/ceil 预留并核 int64 溢出。
非 token 的其他型号须按其公开单位确定分母，不把“每张”强行代入以上百万 token 公式。

原 `CostFor` 的保守货币 micros 仍可用于预算比较；用户实扣从上述完整分项金额计算，
不能消费该已进位的估算字段。报价和记录同时保存原币金额、冻结 FX 与微点结果，
原币成本硬上限和企业点数/月限分别核验；汇率变化不能扩大原模型调用/费用上限。

### 4.7 参考价估算与历史上界路线退出

原 Flare U/V 与精确费用研究 DEFERRED，继续检索/咨询 CANCELLED，UNKNOWN 不改为已证明。原决定与当时接线缺口见 [固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L441-L455)；[#1078](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1078) 已合并限定直连与 D1 参考估算，不恢复旧前置。实际执行资格按相应参考策略及原限制，不填假 Complete/BoundEvidenceVersion，不新增固定扣点或第二 owner，不改变原资金与恢复语义。

## 5. 状态、并发、失败与恢复

| 边界 | 候选不变量 |
| --- | --- |
| 校验/预览/发布企业配置 | 零 provider 调用、零业务运行；相同 key+payload 找回原回执，异载荷冲突；expected revision CAS 处理并发。 |
| 配置提交响应丢失 | 原 key 读回执和实际 current，不换键重复发布，不凭浏览器状态推断成功。 |
| Prepare/报价 | 读取当前企业/类别和真实合格绑定，固定配置摘要、图片/文本输入、官方价/汇率/数量单位及预算。 |
| 未发送时改模型/价格/权限/凭据 | 原最后发送 guard fresh 核验受影响摘要与资格；漂移拒绝，不静默替换模型或重新报价发送。 |
| 已通过最后发送门禁/在途 | 允许原一次调用完成，按原冻结规则结算；发布不是网络取消屏障。 |
| 发送后结果或用量不明 | 保留原 invocation/effect、预留、UNKNOWN 与原恢复 owner；不换模型、渠道或 key 重发。 |
| 已有真实用量但输出不合格 | 原用途固定校验失败，保留并结算已发生用量；C2-2 不增加 repair/解释调用。 |
| 历史/已完成结果/账单 | 读取原事实和原显示单位/版本；不按新官方价或新模型重算，不下载今日图片补旧证据。 |

不以长数据库事务跨 provider HTTP；配置读和凭据读跨 owner 不能宣称原子。
最终门禁按该次实际读到的配置与有效凭据定义准入，沿现有 in-flight 边界处理竞争。
纯配置变化不改变业务事实、审批、发布许可或已有执行定义的版本资格。

### 5.1 微点贯穿原资源 owner

量纲标识 `ai-micropoint-v1`，固定 1 AI 点=10⁶ 微点；正式新空库 schema 和原资源全链读写接线已完成本批工程检查。
只改变 AI 点数的记账精度，DATA_ROW/存储等其他资源和 money 的人民币分单位不变。
新空库安装在 schema/资源元数据中固定单位，并在 quote、owner proof、余额、月限、预留、
消费/释放/债务事件及回执中保留相同单位版本；混合或缺版本拒绝启动/写入，不猜测数值含义。

| 接缝 | 数量及事实责任 |
| --- | --- |
| 购买 | Commercial 仍按已批准 1分/整点出售；原可信订单 item 的整点量在授权授予边界精确乘 10⁶ 一次，写原资源 proof。重复相同 source/key 找回原授予，不再次乘量/发点。 |
| 试用/其他已批准 AI 来源 | 原 source 继续唯一授予 owner；新安装明确业务点数量到微点量的转换及单位。没有新发放/补造余额授权，不从旧记录回填。 |
| 成员月限 | 管理入口原点数语义明确转换成微点；原 LimitVersion、月份和月度 consumed/reserved 均同单位。界面显示精确点数，不能因换单位扩大原限额。 |
| 预留 | 原 Invocation/effect claim 固定原业务、org/member、输入、模型/价目/FX/量纲及上界 proof；原资源事务锁操作、月限/计数与企业 bucket，按上界 ceil 微点预留。 |
| 结算 | 读取原 owner 完整终态分项和冻结规则，按实际 floor 微点；同一原 finalize key/相同 proof 幂等，异 proof 冲突，不信任调用方传入扣点量。 |
| 释放差额/债务 | 差额沿现有 `applyPositiveCredit` 的正向入账与债务抵扣规则；不直接给 Available 加值而绕过原 debt owner。相关债务/抵扣数量也必须同量纲。 |
| 展示/传输 | 内部 int64 微点，前端使用明确单位的整数十进制字符串/服务端点数格式化，避免 JS 浮点和安全整数范围丢失；对外购买数量仍整点，不将微点当购买点数。 |

资源事务保留原 operation→reservation→member-month→bucket 锁/幂等机制；
预留 R 后仅在已观察合法用量时结算 A，必须满足 `0≤A≤R`。
原 reserve R 从 Available 移到 Reserved，并使该成员月 Reserved 增 R；
结算使企业及原成员月 Reserved 减 R、Consumed 增 A，差额 D=R-A 经原正向入账规则分配。
无债务时 Available 增 D；存在债务时先按现有规则抵扣，回执明确净可用入账和抵扣量。
所有参与值与中间加减核溢出/非负；A>R 不截成 R、不补扣、不虚构债务或偷偷释放差额，
保留原预留/待核实并报告违反报价上界。量纲变化不授予扩大余额、月限或原币预算的权限。

结算月份绑定原 reservation/StartedAt 的原月份；跨月完成不记到新月份，重复回读不重复消费。
源 DB 的终态记录与 Resource DB 不建立跨库事务：原源事实先 durable，原 RecoverDue 只读证明，
重试同一资源 finalize 事务；ACK 丢失后读回执，不派发第二模型调用或创建第二资源预留。
有合法 no-send proof 时释放整笔 R；已观察零用量的明确终态按 §4.6 的新 proof 规则审定，
与发送后没有完整结果的 UNKNOWN 分开，缺旧模型/凭据时不替换它们补造证明。

已知金额小于 1 微点、最终 floor 为零不等于免费准入：价目和完整用量仍须存在，
非零上界仍先 ceil 预留，回执保留理论金额与量化差额；缺失 usage 永不走这条规则。
这套单位变更涉及原购买、月限、图片与文本资源消费者的一致新安装，不能仅修改公式或前端小数。

### 5.2 新 schema 的最小增量与安装顺序候选

以下字段已沿原 initializer/schema verifier 实现，并在任务自有临时 PostgreSQL 验证。
只支持原 owner 的新空库初始化；不升级旧表、不连接任何保留库。

| 原 owner | 必要增量 | 明确保留 |
| --- | --- | --- |
| 配置 owner | revision payload 区分企业选择/平台官网价/FX，明确作用域及版本/有效期；current/有效价目索引保持唯一且不跨企业；拒绝未知 schema。 | 原 CAS、key/指纹、immutable history，不为本任务增加队列/协调器或配置双写。 |
| Invocation / 图片 effect | 原输入/上界/终态证明增加计量版本、收费分项/存在性、冻结价目/FX/数量单位与算费证据；原 attempt/claim/result identity 继续唯一。 | 图片/业务事实及原 Run 状态；无第二 provider 调用 owner，不能把共享型号误当共享 invocation。 |
| orgresource | 明确 AI unit schema，bucket/月限/事件/预留/债务/释放/授予及回执按同一微点量纲；幂等 proof 必须绑定单位和源收费事实版本。 | 原资源事务、正向入账/债务抵扣和 RecoverDue；money 仍人民币分，其他资源单位不变。 |
| Commercial 可信授予边界 | 新空库的订单 item 明确整点商品数量；原资源 grant command 明确转换后微点及 unit version，同 source 重放核等值。 | 原报价/订单/支付/授予来源，不新发额度或重放旧购买。 |

启动按原配置/Invocation/资源/图片 owner 各自 Verify 检查版本、量纲和只读权限；
任一新消费者不满足就说明不可用，禁止半新半旧消费者写同一个 AI bucket。
三个当前模型与价格不从旧 per-operation map/旧图片 current 导入，也不自动 seed 企业选择。
保留实例维持原程序/库/会话；后续真实切换、数据演进或删除均需独立明确授权。

## 6. 新安装与原数据边界

全新安装/空业务数据基线继续有效。DDL/初始化/最小角色与连接行为仅在任务自有临时 PostgreSQL 验证；
没有连接保留库或发布真实配置。当前 schema/单位只支持新空库；保留库不迁移、不改量纲、不清理。
旧 current/独立费率路径在新合同消费者中应 RETIRE，不新增双读、双写或 fallback。
已存在运行和账单继续原事实读取，不把它们迁移成新三类配置运行或跨版本续跑。
如果正式实施确需保留实例数据/余额演进，必须先报告具体冲突并取得新的产品决定，不能暗中做迁移。

Legacy decision: **EXTRACT** 已有 revision/CAS、精确资格/guard、账本与资源事务行为；
**RETIRE** 新消费者按用途独立选择当前模型、独立随意点数价和旧量纲消费入口。
Current owner: `aicapability/routeconfig`、原 Model/ImageAgent 执行 owner、`ledger/orgresource`。
Cutover/deletion condition: 获准新安装消费者完整接通并有范围内证据；本轮不执行切换/删除。

## 7. 权限、页面及待决项

当前平台维护、企业选择、自有渠道管理及 Key 双权限沿[平台渠道](domains/ai/platform-model-channels.md)，业务权限独立检查；保留原 `workbench.agent.configure` 选择授权、live org/member、去密投影、跨租户隔离与原键回读。平台费率/FX 不由企业选择命令写入；自有渠道管理授权不等于切换授权。原页面、C2-2/Flare 阶段状态和待决表见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L538-L554)；实际发布、启用、运行及验收查当前专项与 Issue/PR，不由旧工程回执代签。

## 8. 后续验证与本轮交付边界

按实际变更及原 owner 验证共享读取、用途资格、跨企业/撤权、CAS/ACK、同键异载荷、冻结身份/价格/FX/单位、低额/溢出、可信用量/UNKNOWN、防重复发送及原账本回读；自有渠道验证零点数副作用及原非点数限制。使用原任务隔离 PG/合成 transport，不造新验收平台；准确 HEAD CI、独立复核、实际现场与用户验收分别记录。原开工授权及历史未执行项见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L556-L573)，不恢复已撤下的精确硬界前置或以本页授权真实操作。

## PR #1078 本轮接线记录（工程实现，非运行或产品验收）

[#1078](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1078) 已合并 `18548412ed29bcac2ff7c1a5aa0278bb2c807ce7`。原安全基础、精确 Flare D1 增量及最终复核以 PR 和固定历史为准；原接线、版本稳定性、微点 proof、旧路径退役及当时未完成状态详见 [原固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/enterprise-shared-model-configuration.md#L575-L591)。不恢复旧 per-purpose current、双收费、旧量纲写入或保留库迁移。当前实际用途和配置资格按后续合同，真实费用及产品验收不由该 PR 证明。
