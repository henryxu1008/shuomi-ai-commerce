# AI Capability & Agent Platform 设计

> **现行架构入口**：AI Capability 持模型协议、用途准入、报价、派发、可信计量及 UNKNOWN；通用 Agent 执行沿 [Product Agent 运行合同 §5](../../product-agent-runtime-contract.md)，Eino ADK 是统一目标。业务规则、工具授权、审核与资源账本不迁入框架。按任务从 [AI 导航](README.md) 进入相应冻结专项合同。
>
> 本页收敛 2026-08-06 总体规划。完整历史（含旧包名、字段建议、框架比较、PoC、Phase 与回滚计划）见 [固定版本](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md)；原章节标题和路径保留，历史实施/评审证据见对应 Issue/PR。现行专项合同及最新明确产品决定优先，旧方案不恢复兼容入口、不新增第二事实源、不授权真实调用、部署或收费。

## 1. 状态与决策

保持 Go 模块化单体；领域负责商品智能化与商业结果，AI Capability 负责模型治理，Agent Runtime 负责必要的动态推理。[目标架构](../../project-target-architecture.md)、[事实边界](../../project-boundaries.md) 为项目级约束。

[#1800](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1800) 与 [#1807](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1807) 已合并受控 ADK 接纳及原生调度整改；统一入口默认关闭，旧版本恢复与退役沿 [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)。[#1798](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1798) 已合并普通商品与项目标题规划首片，[#1810](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1810) 已合并项目单源一/两条卖点首片；剩余用途解耦沿 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)。以上不证明真实供应商资格、质量、费用、部署或产品验收；正式试点及评测查 [#132](https://github.com/henryxu1008/shuomi-ai-commerce/issues/132)。

## 2. 背景

原 ListingKit、provider 类型耦合、未统一账本及旧目录调查是历史根因，见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L27-L47)。当前以实际 owner 和源码为准，不复建已退出的 facade、兼容迁移或早期模型 SDK 路线。

## 3. 目标

### 3.1 业务目标

兼容模型通过既有配置与用途资格接入，减少供应商专用业务分支；可追溯组织、模型、业务能力、版本、用量、结果与错误。真实质量及成本评估以对应业务范围为准。

### 3.2 架构目标

领域接口不依赖供应商 DTO；模型治理、推理状态、业务事实各有唯一 owner；框架与协议细节留 Integration。已确定 ADK 选型，不恢复旧 shadow 迁移或自动切模方案。

## 4. 非目标

不拆出新的 AI 微服务、通用 Client、路由器、账本、商品或任务状态机；不让 Agent 直接写库、发布或绕过人工审核。确定性流程和 Temporal 不强制改为 Agent 循环。

## 5. 设计原则

### 5.1 领域本地接口优先

领域表达需要的能力与结果，不表达供应商实现；通过现有窄端口与适配器完成模型调用，避免 SDK/框架 DTO 扩散。商品内容的字段、语言、合法条数、可引用事实和审核采用是业务合同；框架 Action/内部 DTO、JSON 序列化与供应商 wire 是实现表示。模型输出可按该能力采用最小必要的结构化协议，由现有适配/解析边界转换为领域候选，再由原 Validator 与 Review 核对；不要求模型直接生成框架内部的最终 DTO，不把普通业务参数变成供应商特性。转换必须保留准确内容、来源和调用身份；不可解析或不合格的结果不得采用，也不自动触发额外付费重试。

### 5.2 控制面集中，领域规则分散到正确 owner

AI Capability 集中模型目录、企业策略、路由、预算、凭据引用及调用治理。不拥有商品、平台规则、Prompt 业务含义、审核或发布决定。

### 5.3 确定性优先，Agent 只处理必要的不确定性

普通 Go 服务负责固定转换、规则和校验；Temporal 负责既有持久业务流程；仅必要的动态推理、工具选择和有界校验修复进入 Agent Runtime。

### 5.4 单一状态所有权

商品、资产、刊登事实归领域；业务任务与原生执行状态不互相替代；推理 checkpoint 归原 Agent Store；Invocation、用量与 Resource 结算仍分别归原 owner。跨 owner 只通过明确命令、回执或结果合同更新。

### 5.5 默认安全和有界执行

工具按 allowlist、绑定参数、当前授权与领域校验执行；写入/发布按独立业务许可。限制步骤、用量、调用次数、时间、并发及适用预算；失败不扩大权限。

## 6. 目标架构

| 职责 | 原权威合同 |
| --- | --- |
| 模型治理与配置 | [企业共享模型](../../enterprise-shared-model-configuration.md)、[平台渠道与租户选用](platform-model-channels.md) |
| 供应商协议与用途资格 | [Eino 准入](eino-model-admission.md)、[多型号发布](configurable-text-models-design.md) |
| 通用推理、运行和恢复 | [Product Agent Runtime](../../product-agent-runtime-contract.md) |
| 工具注册、准入、实际效果 | [Commerce Tool](../../commerce-tool-foundation.md)、实际业务 owner |
| 持久编排 | [Temporal 边界](../../platform/runtime/temporal-boundaries.md) |
| 用量及费用 | [自有渠道用量](enterprise-owned-model-usage.md)、[资源账本](../../unified-base-prepaid-resources.md) |

领域端口 → 窄适配器 → AI Capability 原受治理调用 → provider adapter → SDK/API。Application 仅组装依赖，不新增选路或业务判断。原总体规划图见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L114-L154)。

## 7. 组件边界

### 7.1 AI Model Catalog

原模型定义、渠道、能力、协议和精确用途资格按 [多型号发布](configurable-text-models-design.md) 与 [Eino 准入](eino-model-admission.md)。不按名称或 URL 猜测能力，不把原字段建议当作新 schema；能力、真实验证和可选状态分别判断。#1781 后续设计以可验证的共用协议/能力和适用业务用途为接缝；合法业务参数变化本身不构成新供应商协议、独立资格类型或一次性核验的理由。实际协议、结构化能力、容量、可信计量或执行风险不同才按原 owner 提出最小增量。既有精确用途与冻结资格（包括[普通 Chat 卖点专项](direct-selling-point-evidence.md)）仍有效，不能直接扩大适用范围、共享不等价证据或跳过真实发送门禁；变更具体资格合同须走现有设计准入。

### 7.2 Tenant Model Policy

企业共享选择、配置快照、价格及引用见 [企业共享模型](../../enterprise-shared-model-configuration.md) 与 [平台渠道](platform-model-channels.md)。模型类别局部选用沿当前合同；已启用普通文本用途仍按实际资格核对，不预先批准单用途覆盖。Key 留原凭据 owner，禁止在业务请求、日志或 Agent 状态复制明文。旧首选/有序 fallback 字段建议见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L178-L191)，不构成自动切换授权。

### 7.3 Capability Router

沿原精确用途与模型/渠道配置、当前组织成员授权、冻结引用、预算及发送前复核。显式变更只作用于新命令，不能重解释原调用；不另建选择器或自动换模。共享文本协议的业务输出与选择解耦见 [规划](model-neutral-product-planning.md) 和 [卖点](model-neutral-project-selling-points.md)。

### 7.4 Provider Adapters

复用现有 Eino Model/SDK 与有界传输；协议请求/响应、provider request/job ID、可信 usage、错误映射、超时、同步/异步能力按实际准入。保留供应商特有能力与未知结果边界，不抹平精确合同，不引入隐式重试、重定向或无授权外发。

### 7.5 Prompt Management

业务 prompt/schema、模板及 Skill 版本由原 owner 持有，运行按准确版本冻结。保留必要 prompt key/scope/version/hash 与用量、结果证据；完整原文/响应按数据保留策略，不新增 Prompt Store 或全局 fallback。原草稿/发布/评测建议见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L232-L242)，具体义务查相应专项合同。

### 7.6 AI Invocation Ledger

原 Invocation 记录准确组织、操作及模型/配置/价格引用、请求身份、实际结果和可信用量。平台渠道按原报价、预留与结算；已接线自有渠道只记录可信用量，不制造点数账务，独立用量/权限约束仍有效（[计费合同](enterprise-owned-model-usage.md)）。

原 claim 与发送前授权门禁仍是执行条件；未满足不得发送。已发生或无法判明副作用时按原 invocation 与回执核实，不把缺 usage 当零、不换键重发、不按估算冒充可信结算、不从本地失败释放 UNKNOWN 预留。原旁路审计设想不能替代现行 claim、授权、可信用量和账本门禁。详见 [共享配置](../../enterprise-shared-model-configuration.md)、[资源账本](../../unified-base-prepaid-resources.md) 及 [运行合同](../../product-agent-runtime-contract.md)。

### 7.7 Agent Runtime

原 [运行合同](../../product-agent-runtime-contract.md) 持版本、Store、checkpoint、有界步骤、interrupt/resume 与结果校验；Eino ADK 复用原受治理端口。工具 Registry 持准入与审计，领域持实际效果。Agent 返回结构化候选及依据，不拥有业务任务生命周期、商品事实或发布；采用沿原 Review/Apply。

## 8. 首个 Agent PoC

本节为原低风险商品资料诊断与补全 PoC 的历史索引，不再是通用框架准入前置。实际工具与结果范围按 [运行合同](../../product-agent-runtime-contract.md)、[Commerce Tool](../../commerce-tool-foundation.md) 和对应专项合同。

### 8.1 输入

原 canonical 快照、证据、目标平台、validation report 与权限范围见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L285-L291)；当前消费者只读实际已授权且冻结的输入。

### 8.2 可用工具

原只读/纯计算和候选提案范围见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L293-L304)。工具按当前 Registry、准确 ToolRef 及实际授权接入；候选生成不等于写入或发布。

### 8.3 推理图

原诊断、取证、候选、校验、有界修复与人工审核图见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L306-L326)。原最多两次修复是该 PoC 的约束，不重新定义各冻结运行的具体步数和预算。

### 8.4 成功标准

原样本、事实补全、无证据推断、校验、人工修改、P95/成本与追踪标准见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L328-L338)。当前评测沿实际业务与 [#132](https://github.com/henryxu1008/shuomi-ai-commerce/issues/132)，不凭 fixture 推断真实质量。

## 9. 编排职责

### 9.1 同步 Go 服务

确定性短时转换、规则及校验。

### 9.2 RabbitMQ

既有简单后台任务/事件/worker；不因框架选型另建通用队列或迁移所有任务。

### 9.3 Temporal

按 [Temporal 边界](../../platform/runtime/temporal-boundaries.md) 保有既有持久业务编排；调用 Agent 只沿原输入输出、身份和幂等合同。

### 9.4 Agent Runtime

原 [Agent 运行合同](../../product-agent-runtime-contract.md) 持单次推理状态、checkpoint 和恢复；不重复 Temporal 调度与 retry。已 dispatch 或结果未知不得重放，校验允许的有界 repair 是不同 step，不是响应丢失后重发。实际副作用工具由原 owner 分配幂等身份。

## 10. 错误与降级

原错误分类见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L365-L390)；现行错误映射、用户可见反馈与原账本终态按实际用途合同（[失败反馈](workbench-text-failure-feedback.md)）。权限、预算、输入、资格缺失时失败关闭；无自动 fallback 或换模重发授权。异步未知沿原 job/请求核实。生图成功后处理失败按资产/图片运行原合同保存已知事实；候选校验不通过不得采用。UNKNOWN 不等于未发生副作用。

## 11. 多租户、安全与数据治理

- tenant/user identity 从已认证上下文传入，不接受 Agent 或模型自行声明。
- 模型策略、Prompt、调用记录和 Agent run 均带 tenant scope。
- 凭据只以引用形式进入路由决定，adapter 在调用时解析明文。
- 日志默认不输出 API Key、原始图片字节、完整 Prompt、完整模型响应或平台 cookie。
- Provider 必须声明数据区域和保留策略标签；租户策略可以禁止不符合要求的 provider。
- Agent tool schema 必须固定、最小权限，并在服务端重新授权。
- 模型生成的工具参数按不可信输入处理，经过 schema 和领域校验后才执行。

## 12. 可观测性、成本和评测

### 12.1 运行指标

保留实际调用/错误、provider/model/capability 延迟、用量、适用成本、Agent 步骤/工具/中断及预算终止指标；不凭 SDK 事件计算实际费用。历史指标清单见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L404-L411)，不是新监控平台的开工义务。

### 12.2 离线评测

按本批实际业务与风险分层复用证据：协议/能力层验证真实 wire、解析、可信用量、授权预算与失败恢复；业务工具层用既有替身/fixture 验证合法参数、准确来源、候选与审核；用户路径层验证按需选用工具、正确采用、继续原任务与回执。共同协议和未变边界的有效证据不重复执行，不把条数×语言×型号×入口的全组合、每项独立真实付费核验或一个普通 Chat 样例当成通用前置；确有协议或风险差异的必要反例仍覆盖。记录精确模型、策略、prompt 与 Agent 版本。原样本清单见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L413-L426)。不能凭一次体验或模拟响应发布新默认模型。

## 13. 框架决策

### 13.1 第一阶段

原先治理再选型的阶段决定仅作历史记录，见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L430-L432)。现行不再用第一阶段作为新工作前置。

### 13.2 Agent PoC 候选

Eino、Google ADK Go、LangGraph 的原比较及评分依据见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L434-L453)。用户已决定统一迁移 Eino ADK，按 [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795) 及原运行合同复用原生机制、保留冻结版本恢复，不能重启三框架选择或平行运行器建设。

## 14. 迁移阶段

原 2026-08-06 Phase 路线不是现行开发计划；实际范围和状态查当前执行 Issue/PR、原合同与实际源码。

### 14.1 Phase 1：模型能力治理基础切片

原 Studio shadow、旧 client 与最小账本方案见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L457-L469)，仅历史；不恢复双轨路由或旁路审计。

### 14.2 Phase 2：逐能力迁移

原能力清单见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L471-L481)；按现有实际业务 owner、当前合同及 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) 处理真实缺口，不迁移退休路径。

### 14.3 Phase 3：商品资料诊断与补全 Agent PoC

原 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L483-L485)；现行运行迁移、验证和旧版本退役沿 [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)。

### 14.4 Phase 4：评估独立服务

原 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L487-L489)；保持模块化单体，独立服务仅在实际证据与新设计准入下评估。

## 15. 独立服务触发条件

仅在多产品复用、独立扩缩容/故障域/发布节奏等实际需要，稳定合同、网络成本、安全与运维能力获得证据时，才评估拆分；原七项条件见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L491-L503)。当前不批准新服务。

## 16. 测试策略

### 16.1 合同测试

原端口、协议 wire、usage、资格/权限/预算与同步异步边界分别用受控替身和适用真实 owner 测试；不在默认 CI 发真实付费请求。

### 16.2 边界测试

遵循 [项目边界](../../project-boundaries.md) 及原依赖守卫；不新增业务 SDK 泄漏、Application 选路、Agent 直接仓储或第二事实 owner。

### 16.3 可靠性测试

覆盖发送前拒绝、超时、异步未知、重复键、checkpoint、权限/版本变化、计量异常和预算终止；原 UNKNOWN 不重发。实际恢复测试按原运行与账本合同。

### 16.4 端到端验证

隔离 provider/PG 与实际应用接线、浏览器、真实供应商和用户验收分别取证；真实 smoke 需独立授权及适用限制。旧路径比较不作为每次开发的机械前置，原测试清单见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L505-L536)。

## 17. 验收标准

### 17.1 Phase 1

原工程验收（含 shadow、旧 adapter/Studio 与旁路账本设计）见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L540-L549)。当前按对应专项合同、准确 HEAD、适用 CI 与实际现场证据，不恢复旧阶段门禁。

### 17.2 Agent PoC

原只读工具、修复次数、候选、证据、质量及固定流程要求见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L551-L558)，仅对应原 PoC；当前 [#132](https://github.com/henryxu1008/shuomi-ai-commerce/issues/132)、[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795) 与业务专项各自验收，不因本页精简认定完成。

## 18. 风险与缓解

### 18.1 过度中心化

领域最小端口和原 owner；不造万能框架。

### 18.2 两套编排状态

Temporal 与 Agent Runtime 分工；原 Store 唯一，不复制任务、状态及恢复机制。

### 18.3 静默质量退化

候选经过原领域校验和审核；准确模型、配置和结果可追溯，不把 HTTP 成功当质量通过。

### 18.4 成本失控

原用量、步骤、时限、并发及适用平台预算和结算门禁；自有渠道仍保留独立用量与技术限制。

### 18.5 多技术栈运维负担

优先现有 Go 和成熟组件，独立服务条件见 §15，不重新选择平行框架。

## 19. 回滚策略

按 [运行合同](../../product-agent-runtime-contract.md) 的冻结版本、开关与原 Store 恢复；已产生调用/结果按原键继续，不切模、不丢弃 UNKNOWN 或释放未知预留。关闭新执行不删除原配置或历史（[关闭执行合同](ai-disabled-application-lifecycle.md)）。不覆盖新事实、不建立双写或恢复退休适配器。原 shadow/旁路账本及临时观察窗口见 [原历史设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L592-L599)，不作为现行回滚手册。

## 20. 参考

- [项目事实边界](../../project-boundaries.md) · [目标架构](../../project-target-architecture.md) · [AI 领域导航](README.md)
- [原技术选型、历史源码及引用](https://github.com/henryxu1008/shuomi-ai-commerce/blob/1ba5dc72c905e77cead25b79ae7d56b15f599179/docs/architecture/domains/ai/ai-capability-platform.md#L601-L616)
