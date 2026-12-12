# Architecture Review Checklist

本清单服务当前交付，是架构敏感检查、Threat Model、finding 分类与架构评审停止规则的详细权威；全局约束见 [AGENTS.md](../../AGENTS.md)，开工准入见[Issue 驱动规范](../engineering/issue-driven-development.md#3-architecture-first开工并行和恢复)。先读当前 Issue 的 Product Decisions、Must / Should / Out of Scope、Accepted Risks 和 Design Basis；不自行扩展产品需求或 Threat Model。

## 检查当前改动

- 用户能完成什么操作，范围与明确不做是什么？页面是否符合[当前原型及产品决定](../product/final-ui-ia-authority.md)？
- 实际 diff 和正常业务路径是否解决当前 Issue 所引用的上层目标？有界样例是否被误当成永久产品限制，或反过来以通用目标擅自扩大切片？
- 是否复用了当前 owner 和成熟能力；新增专用分支、抽象、模型调用或用户确认是否有真实必要性？已明确参数的确定性操作是否仍由原业务处理？对 AI 框架复用以实际调用/报文和业务结果为证据，不仅检查 API 注册。
- 若同一问题反复失败或复杂度增加，是否基于直接证据核对根因与更简单的路径？当前切片仍有效时不机械阻断，未来增强归原 owner 的 Backlog；实际违反已批准 Must 才按现行 finding 规则处理。目标一致性属于既有评审维度，不增加审批或门禁。
- 是否复用正确的 domain / fact owner？contract → implementation → injection → consumer 是否完整？应用装配是否越权持有领域事实？
- actor、企业、成员和权限是否来自当前可信边界？请求、缓存和重试是否保持原作用域？
- 事务、幂等键及同键不同载荷如何处理？是否仍只有一个余额、资源、商品、批准和业务状态 owner？
- 超时、响应丢失、重启、撤权、取消与并发是否可能造成重复不可恢复副作用？UNKNOWN 由谁负责，恢复依据是什么？
- 持久化或外部调用是否复用现有能力与成熟组件？是否引入了未经授权的迁移、兼容、fallback 或第二事实源？
- 当前 Must 有什么直接证据？源码、CI、部署和用户验收是否分别表述？未改变代码已有证据能否复用？

真实 finding 按下文分类；普通有界修改不重复全局架构评审。

## 架构敏感修改

针对本次交付涉及的边界，复用已有合同与有效证据，实施前明确：

- 业务、安全和租户不变量；
- 权威数据所有者以及事务边界；
- 状态、事件、前置条件、转换和持久化效果；
- 幂等身份，以及相同键不同载荷的处理；
- 每个持久化边界在失败、响应丢失、重试、重启、取消和并发时的结果；
- 自动恢复的触发条件、入口和唯一责任方；
- 授权撤销、跨企业上下文和缓存漂移行为；
- 请求大小、超时、deadline 和资源耗尽边界；
- 每条不变量对应的验证证据。

涉及多个持久化步骤时，先评估共享事务或 Unit of Work；跨越持久化边界时，优先评估仓库已有能力或成熟方案，例如 transactional outbox、Saga 或项目已有的 Temporal。

## 产品边界与 Threat Model

架构设计或安全评审前，必须先读取当前任务已经确认的 Product Decisions、Threat Model、Must / Should / Out of Scope 和 Accepted Risks；这些边界高于 Reviewer 自行扩展的理想安全目标。

- Agent 不得自行扩大 Threat Model，也不得把明确的 Out of Scope / Accepted Risk 重新升级成阻塞项。
- 技术上成立但只影响已明确接受风险的 finding，分类为 `ACCEPTED_RISK` 或 `NOT_APPLICABLE`，不得为其新增架构机制。
- 如果 Product Decision 允许某种行为，例如“允许提示手机号是否已注册”，则仅用于隐藏该行为的 account-enumeration、branch-neutral capacity、cross-window side-channel 等增强不得阻塞 Phase1。
- 只有当前明确的 Must requirement 无法由现有仓库能力满足，且最小局部补齐或成熟方案也不足时，才可提出新的通用框架、Saga、权限体系、Admission Control、Scheduler/Reconciler 或 IAM 能力；须经用户明确授权及适用独立准入，不能由 Agent 自行引入。

## 评审 Finding 分类

收到 Code Review / Security Review finding 后，**先分类，再修改代码或设计**。Reviewer 的 P0/P1/P2 严重度不是项目阻塞等级的自动映射。

每条 finding 必须归入以下一种：

- `BLOCKER`：必须在继续实施前处理；
- `IMPLEMENTATION_TEST`：问题真实，但适合通过实现、并发测试、fault injection 或 staging 验证收敛；
- `BACKLOG`：有价值但不影响当前阶段正确性；
- `ACCEPTED_RISK`：属于已明确接受的风险；
- `NOT_APPLICABLE`：与当前 Product Decision、Threat Model 或 Scope 不一致。

只有以下后果之一明确成立时，finding 才可分类为 `BLOCKER`：

- 跨租户访问或租户数据混淆；
- 权限提升、错误授权或绕过明确的访问控制；
- 资金、额度、资源或计费重复增加、重复扣减或错误归属；
- 数据损坏、数据丢失或不可逆错误迁移；
- 重复且不可安全恢复的外部副作用；
- 错误 Consent、错误身份所有权或认证核心被本地系统替代；
- 覆盖或破坏已有 paid plan / entitlement；
- 删除仍拥有 durable business assets 的身份或组织；
- Provider mutation 无法安全判断结果且会导致重复身份、授权或永久不一致；
- 核心 happy path 按当前设计无法完成；
- rollout / migration 按当前方案无法安全完成。

把 finding 判为 `BLOCKER` 时，必须指出命中了上面的哪一类；无法指出则不得以 Blocker 修改架构。

每条 finding 同时指出受影响的当前 Must、具体用户操作/安全后果和阻塞层级（实施、单片合并、试用或生产）。未覆盖某个理论场景不自动等于当前阻塞；`IMPLEMENTATION_TEST` 也不自动授权新建整套验收工具。必要修复与非阻塞完善分开，后者不拖住已满足范围的交付。

## 架构评审停止规则

架构评审的目标是达到 `IMPLEMENTATION_READY`，不是达到“自动评审 0 finding”。

- 架构敏感修改默认最多进行两轮正常 Architecture Review。
- 第二轮之后出现的非 Blocker P1/P2，默认转为 `IMPLEMENTATION_TEST` 或 `BACKLOG`，不得继续创建 V8/V9/V10 等设计文档链。
- 已达到 `IMPLEMENTATION_READY` 的设计视为冻结基线；在批准范围内，只有新的 `BLOCKER` 可以重新打开架构设计。新增需求或超出批准边界的变更须重新完成相应设计准入，不得以设计冻结为由直接实施。
- 冻结后，理论 hardening、极端运维优化、纯 side-channel 增强和明确 Accepted Risk 不得阻止编码。
- 如果实现阶段的真实测试证明现有状态机、事务边界、恢复协议或公共契约存在 Blocker，再退回设计阶段；不要用推测性的无限枚举替代实现验证。

处理 review comment 时优先采用以下格式：

```text
Finding:
Product requirement affected:
Classification: BLOCKER | IMPLEMENTATION_TEST | BACKLOG | ACCEPTED_RISK | NOT_APPLICABLE
Reason:
Action:
```

## 验证入口

按风险运行已有相关测试。包依赖和源码结构规则由 `.golangci.yml` 及 `tests/` 中的源码检查直接执行；本页不复制测试名称清单或冻结文档字节。

## Review References

Every review reference must resolve to an existing repository document.

- `project-boundaries.md`
- `project-target-architecture.md`
- `platform/identity/auth-and-tenancy.md`
- `platform/runtime/app-assembly-boundaries.md`
- `platform/runtime/httpapi-assembly-boundaries.md`
- `platform/runtime/temporal-boundaries.md`
- `commerce-tool-foundation.md`
- `../development/repository-structure.md`

专项合同从[架构索引](README.md)选择；未参与本次改动的领域不机械重复审核。
