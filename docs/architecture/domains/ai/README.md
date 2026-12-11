# AI 领域架构合同导航

本页是架构合同的**定位入口**，不对设计进行准入、也不授权真实模型调用。参见 [AI Capability](ai-capability-platform.md)、[Product Agent 运行合同](../../product-agent-runtime-contract.md)、[项目事实边界](../../project-boundaries.md)及 [Issue #132](https://github.com/henryxu1008/shuomi-ai-commerce/issues/132)。

## 当前合同：按实际任务选择

| 要解决的问题 | 权威合同 |
| --- | --- |
| AI 调用、权限、预算、Invocation、计量和恢复 | [AI Capability](ai-capability-platform.md)；业务事实归属见[领域边界](../../project-boundaries.md) |
| 企业模型配置、用途资格、渠道发布、凭据归属 | [模型与服务](model-and-services.md)、[企业统一配置](../../enterprise-shared-model-configuration.md)、[平台渠道](platform-model-channels.md)；多型号注册见[多型号发布](configurable-text-models-design.md) |
| 厂商协议、用量与适配 | [Eino 准入](eino-model-admission.md)、[Provider-neutral 接口](ai-provider-contracts.md)；具体供应商合同只约束其实际协议、核验及冻结版本 |
| 业务合同与模型解耦 | [模型无关商品规划](model-neutral-product-planning.md)、[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)：普通商品规划和项目当前标题已有配置化隔离证据；项目卖点首切片见下方独立合同；其余卖点范围、技能及新项目计划仍按各自合同，不按型号扩展业务分支 |
| 通用 Agent 运行 | [Product Agent Runtime](../../product-agent-runtime-contract.md)、[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)：Eino ADK 为统一目标，[#1800](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1800) 与 [#1807](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1807) 已合并；全量接纳默认关闭，原生职责收敛与旧路径退役尚按原任务验证 |
| 计费 | [企业自有渠道只记录用量](enterprise-owned-model-usage.md)，平台渠道沿原参考价与 Resource 账本；不由协议或业务 Agent 重定义 |
| 用户界面 | [现行在线原型权威](../../../product/final-ui-ia-authority.md)；不由页面反推权限或事实 |

以下专项合同按需查阅。业务语义由原业务 owner 持有，协议与能力由 AI Capability/adapter 持有，通用调度由 ADK 持有；普通规划不强制变成 Agent 循环，Temporal 继续持原业务工作流。实际实施、评审、部署、真实调用与用户验收分别查 Issue/PR。历史导航见 [固定索引历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/ai/README.md)；原冻结合同继续有效，代码合并不等于生产开放。

## Provider 与应用执行生命周期合同

- [搜索服务首版](search-services-v1.md)，Brave 查公开网页、企业选用、次数上限和原请求回读。
- [模型与服务连通性设计](model-connectivity-test.md) · #1420 只读模型资料查询。
- [关闭新 AI 执行并保留配置和历史读取](ai-disabled-application-lifecycle.md)：原 #1073/#1075 离线实施合同，原权限、原键与 UNKNOWN 不变；不授权真实调用或部署。
- [Qwen4-Max 普通商品规划与项目步骤的执行策略](bailian-product-planning-policy.md) · 原冻结用途、回执版本与目录派生边界；新共享规划适用范围以相应增量合同为准。
- [百炼商品规划格式核验](bailian-product-planning-verification.md) · [#1804](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1804) 已合并；真实核验、发布及试用不由实现代替。
- [项目卖点的跨模型业务合同](model-neutral-project-selling-points.md) · [#1810](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1810) 首切片已合并，真实供应商试用仍需单独证据，沿原项目、事实来源和审核表达精确条数。
- [百炼项目卖点两段格式核验](bailian-project-selling-points-verification.md) · #1781 已准入的独立设计。原平台连接分别验证规划和生成，合取两段当前回执进入原发布流程。
- [百炼卖点生成核验等待边界](bailian-selling-points-generation-timeout.md) · #1781 生成核验独立设计。原待核实记录保留，一次独立报价验证更长等待时间。
- [商品文本的单次模型预算](dynamic-text-budget.md) · #1781 P0 独立设计，覆盖容量证据、动态报价、原发送守卫及 #1783 输入预检接缝。
- [原项目商品的单次百炼关闭推理核验](bailian-bounded-content-verification.md) · #1781 限定原项目步骤的只读费用预览与单次确认边界。
- [智能体在已授权额度内执行](agent-authorized-budget-execution.md) · #1781 费用交互与旧费用确认退役，复用原预算、身份和账本。
- [工作台商品任务的跨阶段模型预算](workbench-task-model-budget.md) · #1781 在原手动商品任务中共享规划与生成余量，沿用原 Invocation 和 Resource。
- [正常商品内容的已确认卖点校验](direct-selling-point-evidence.md) · #1781 普通 Chat 的缺项反馈、预算绑定和独立报价入口退役。
- [智能体模型调用的动态预算](dynamic-agent-model-allocation.md) · #1781 旧业务 Token 分配的替代范围、实际入口清单和能力证据要求。
- [工作台商品方案与卖点失败反馈](workbench-text-failure-feedback.md)：#1782 设计候选，沿原调用终态、点数凭证和工作台权限读回。

## 官方技能的受控准备与商品入口

- [官方模板自动准备](official-skill-automatic-preparation.md)：沿既有唯一 Skill owner、固定发布包与事务锁；保留当前权限和历史版本。
- [官方技能直接处理已有商品](official-skill-product-entry.md)：复用准确版本选择、原商品与图片来源验证、人工确认及原冻结运行。

## 图片方案与执行职责

- [通用图片模板与技能入口](generic-image-template-entry.md)：准确 Skill 版本和企业模板选择的历史设计，真实调用预算及用户验收仍沿原门禁。
- [Image Agent Workflow](image-agent-workflow.md)：Run/Plan/Slot、Temporal 编排、派发保护、UNKNOWN、显式人工批准及不可重复副作用的原有职责说明。

## 图片语言与 API 最小权限合同

- [目标语言、已确认文案与不可变计划](image-text-language-confirmation.md)：沿原 Review、准确模板/Skill、预算及人工确认，不覆盖历史未完成真实效果。
- [图片事件表最小读取权限](image-api-event-read-permissions.md)：原 API role 的有界 SELECT 修正与权限测试；仅保留既有设计和历史状态，不修改实际授权。

## Image Agent 外部效果终结协议

- [效果终态与取消保护](image-agent-effect-terminalization.md)：历史设计，关注 provider/staging/publication claimed 时的取消及最终状态边界。
- [外部效果收尾与预算结算](image-agent-effect-finalization.md)：历史设计，关注 v3 Temporal 原版本门禁、明确未发送/未知结果与结算。


## Image Agent 效果恢复及兼容协议

- [外部效果独立恢复工作流](image-agent-effect-recovery.md)：保留 v3 claimed/UNKNOWN 恢复事实与不重复调用 provider 约束。
- [Image Agent Recovery and Compatibility](image-agent-recovery.md)：保留原 v2/v3 兼容、S3 持久归档、lease/fence 恢复的历史合同。

## 图片预算准入与候选发布保护

- [Image Agent Budget Authorization](image-agent-budget-authorization.md)：原有预算作为外部效果执行许可、预留/结算及 UNKNOWN 的历史设计。
- [Image Agent Candidate Release Gate](image-agent-candidate-release-gate.md)：候选 worker 的隔离兼容验证及生产提升边界；不代表已有部署许可。

## AI 供应商准入与受控绑定

- [DeepSeek 共享文字参考价准入](bailian-deepseek-shared-text-admission.md)：保留原 #1075/#1078 参考估算、配额、原账本及离线接线边界，不将候选费率视为真实账单。
- [GRSAI VIP 图片绑定](grsai-vip-image-binding.md)：保留原 #840 准确型号、版本、凭据、medium/1024 约束及后续可选路线的新决定，不自动发布绑定。
- [企业自有 GRSai 商品图片渠道](enterprise-grsai-product-image.md)：#1628 的商品图组、原任务查询和用量证明。
- [企业 ToAPIs Flare 商品图组](enterprise-toapis-product-image.md)：#1630 的固定模型、公开参考图和原任务核实。

## 人工智能体定制与原图恢复

- [智能体定制人工进度](agent-customization.md)：原人工需求、线下报价及私有交付后续准入分别保留，不以需求创建自动执行。
- [VIP 已付费原图恢复](vip-original-output-recovery.md)：保留准确原请求/权限/结算证据和 UNKNOWN；恢复不触发再次生图或扣费。

## 百炼图片接线与 Google 标题传输

- [百炼商品图片接线 V1](bailian-product-image-wiring.md)：保留固定模型路由、企业凭据、原预算及图片 UNKNOWN 与真实试用限制。
- [Google Interactions 标题路由增量](product-agent-google-interactions.md)：保留独立原生协议的来源、计量边界、旧兼容探针历史及人工 Review/Apply 约束。

## Image Agent V3 效果状态策略

- [Image Agent V3 Effect Policy](image-agent-effect-policy.md)：保留原纯领域决策、repository CAS、UNKNOWN、预算/租约/fencing 与 Temporal 兼容性设计，不据目录变更重新授予实现或部署权限。

## 单商品图片可选模型路线

- [Single-product image plan optional route V1](image-plan-optional-route.md)：保留 #840 原选路、准确候选版本及人工确认的历史设计边界，不将文件迁移视为模型发布或生产授权。

## Product Agent 标题文本供应商治理

- [Product Agent 标题文本供应商可替换合同](product-agent-text-provider-neutral.md)：保留原协议、企业凭据、唯一 dispatch、完整 usage、预算、UNKNOWN 与人工 Review/Apply；历史 IMPLEMENTATION_READY 不等于后续 Google 路线已获实施或真实调用准入。

## Eino 多厂商模型按需准入

参见上表 [Eino 准入](eino-model-admission.md)，按原协议、用途和版本核验。

## 指定企业私有交付与离线草稿质检

- [私有智能体交付合同](private-agent-delivery.md)：Listing 保有原生草稿和发布准入，customization 保存精确版本报告。
- [隔离离线草稿质检](private-draft-offline-trial.md)：只读装配、测试来源和原授权边界，不等同于本地草稿编辑或真实平台接入。

## 当前迁入的两份候选

- [标题对照的模型准入、固定组与批次预算](issue132-title-evaluation-admission.md)：原 `DESIGN_CANDIDATE / NOT_IMPLEMENTATION_READY`，正式评测 `NOT_RUN`；预算和模型边界必须通过原 Issue/评审确认。
- [标题先导的本机操作入口](issue132-title-pilot-local-entry.md)：原 `R2_CANDIDATE`，仅讨论隔离运行装配、操作者授权、原键恢复；不等于受权启动、付款或正式评测。

原路径与迁移记录见 [#1357](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1357)；本节为评测专项，不是 AI 全域开发前置。
