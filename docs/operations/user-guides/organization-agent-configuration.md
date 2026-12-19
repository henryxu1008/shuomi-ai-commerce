# 企业智能体配置 v1 交接

Design Basis：[已批准的 Agent D 合同](../../architecture/domains/workbench/organization-agent-configuration.md)；执行 Issue #573。以下是安装和开发交接，未签发产品验收或部署批准。

## 用户入口

- 智能市场 → 智能体市场：`/workbench/agents/market`。
- 智能市场 → 我的智能体：`/workbench/agents/mine`，展示当前企业，非个人所有。
- 商品标题智能体配置：`/workbench/agents/mine/product.title.agent`。
- 使用入口：供应市场 → 1688 商品采集，打开已保存商品的采集结果，标题诊断与补全。

管理员显式启用后，成员确认精确模板版本、素材平台和是否引用企业知识，再生成标题建议。建议仍走已有人工审核与显式应用。模板默认只是预填；清空知识即不引用知识。更新模板生成新版本，不移动已保存的默认版本。

商品标题智能体 `product.title.agent / v1.0.0` 保留当前执行。#612 增加 `product.image.agent / v1.0.0` 的整套图片配置、模板与可选执行，接线见 [完整图片运行说明](../product-image-agent.md)。远端平台写入、自定义智能体及通用 Chat 不由本配置模块开放。`AVAILABLE` 表示当前配置接入，执行时仍重新确认权限、模型路由、额度和预算，不是 provider 健康检查或报价。

## 空安装与持久化

配置与既有 `product_agent_runs` 使用同一个 ProductAgentDB 和同一个 serving pool。配置 owner 位于 `agent_configuration` schema；企业启停、精确默认指针、模板版本、配置回执和 Start 快照保存在 PostgreSQL。业务请求和构造函数不执行 DDL，也不自动启用任何企业。

授权安装人员使用单独的 schema/operator 连接，运行：

```powershell
# 通过私密环境注入 AGENT_CONFIGURATION_SCHEMA_DSN；不要提交 DSN 或密码。
go run ./cmd/agent-configuration-schema-init --runtime-role <existing_serving_role>
```

该命令只创建本次新 schema 及非登录 `agent_configuration_owner`，给指定既有 serving role 最小表权限。Serving role 不得为 schema owner、superuser，或通过继承获得不可变表写权限。已存在的 foreign-owned schema 会被拒绝；不会改属或迁移旧数据。配置表无 DELETE API，版本与 Start 快照无 serving UPDATE/DELETE/TRUNCATE 权限。

原 Product Agent run schema 仍由原安装入口建立；本命令不创建、重写或迁移其记录。备份和恢复必须一起覆盖同库的 configuration/run 事实。缺少或不一致的引用会拒绝执行，不自动重建配置历史。

### 内容参数的显式更新（#661）

现有当前配置 schema 由另获环境更新授权的安装人员执行以下有界更新；本 PR 的隔离检查不授权对保留实例运行此命令：

```powershell
go run ./cmd/agent-configuration-schema-init --runtime-role <existing_serving_role> --content-configuration-only
```

它在原非登录 owner 的单次有界 DDL 事务中添加 nullable `content_parameters bytea` 和精确的 `content-config-v1` 组合约束，给既有运行角色该载体的 SELECT/INSERT 权限。外来、部分或不匹配 schema 拒绝；重复核对已更新形状后不重复 DDL。不回填、修改模板/启停/模式/运行快照，也不创建内容业务事实。该选项与 `--execution-modes-only` 互斥。

业务构造器仅核对内容载体及约束；未安装时内容能力不可用，现标题和图片模板仍沿原合同读写。模板语言/字段只作默认值，实际选择进入不可变执行配置及幂等指纹。更新与正常程序安装/restart 由原运行 owner 按授权执行并保留命名 volumes；不得删除参数列来回滚已保存的内容模板或运行。模型接线和完整页面路径仍按 #661 当前状态，不把 schema 就绪当智能体已交付。

## 启动接线

Skill V1 在同一配置数据库增加有界三层方法版本与个人方法准入；全新配置安装入口已一起安装，已有当前配置库的 `--skills-only` 和正常管理/执行入口见 [Skill V1 交接](skill-capability.md)。Serving 启动仅核对，不自动安装、准入或导入模板。

使用既有 current-application 启动入口和配置文件（参见 [运行配置](../../../internal/app/runtime/currentapplication/product_agent.go)）。

- 仅配置管理：保留 `productAgent` 节点，`enabled: false`，提供其 `database`。仅打开 RunDB，挂载配置 API；无需文本 provider、Review 或 Asset 连接。
- 标题执行：沿用既有 `enabled: true` 的 Product Agent 配置、当前组织准入名单、点数计价及数据库配置。配置模块复用相同 RunDB，且仍要求管理员显式启用当前企业。
- UI/BFF 沿用现有 ZITADEL 会话、企业选择 cookie 和 `LISTINGKIT_SERVICE_API_BASE`。不从浏览器接收企业、成员或凭据权威。

未接入执行时，市场和配置管理仍可使用；能力和本人最近任务如实显示不可用。Viewer 可读配置；Operator 可使用；Admin 可配置。配置权限不推导执行权限，执行仍需要原 Product 访问控制。

## 并发与失败处理

- 配置写操作必须携带 UUID `Idempotency-Key` 和强 `If-Match`；首次启用用 `If-None-Match: *`。缺少前置条件 428，版本失配 412。
- 同组织、同 actor、同 key 的相同已提交配置命令返回原回执，页面另行读取当前状态。变更载荷或路由返回冲突。
- 结果尚未确认时只重试原配置命令或核实原执行编号。页面不会自动换 key 发起新的模型调用。
- 首次 Start 明确返回零 Claim 的配置变更/停用/模板归档/精确智能体版本不可用拒绝时，可点击“重新确认配置”，重新选择并确认后使用新编号；Resume 配置拒绝仍保留原运行和 checkpoint，UNKNOWN 仍只核实原编号。
- Knowledge 身份和元数据预检在 RunDB 事务外执行；匹配的已提交配置指令先返回原回执，并发写入仍通过同一事务的命令唯一键收敛为一个回执。
- 停用阻止后续 Start/Resume；已领取的有限执行可完成。旧回执读取及已有 Review/Apply 保留。
- 新 Start 在同一 RunDB 事务内检查启用、epoch、模板未归档和当前硬上限，再领取既有 run；Prepared Start 经停用再启用仍拒绝。Resume 沿用冻结请求，检查当前启用及硬上限。
- 收紧运行上限时，先停止并排空旧执行进程，再声明新上限生效。未排空前旧进程仍使用旧代码上限；没有新增分布式配置协调器。
- 回滚不得在 Start/Resume 仍开放时移除准入 Guard，或只恢复 configuration/run 中的一侧。

## 开发证据及未执行项

使用任务隔离的 PostgreSQL、合成企业和 localhost 模型响应，验证了配置回执/CAS、不可变版本、默认归档限制、并发 Claim、停用 ABA、硬上限收紧、冻结配置重放，以及既有商品 → 标题建议 → 人工审核路径。Console/BFF 有身份/组织和严格载荷检查；页面测试覆盖迟到响应和 UNKNOWN 保留。桌面、手机及模板弹窗另做了 fixture 布局检查。

这些是开发自检。真实企业浏览器联调、付费模型、实际部署和用户验收未执行；运行证据、准确 HEAD、CI 和独立评审状态记录在主要 PR。依赖 #541 的实际 RUN-1 环节仍按该 Issue 状态处理，不以 fixture 代替。

### OpenAI 官方账号的普通文字对话

企业自有账号的普通聊天仍走原来的账号和用途授权。新增型号如果已有 Responses 的文字、流式能力记录，界面默认使用 Responses；已保存的 Chat Completions 保持不变。只有原来保存过的旧配置，或证据另外声明支持 Chat Completions 的型号，可以在高级选项显式选择旧接口，系统不会因为一次失败而自动换协议或补发请求。

官方账号从列表选择型号。已有型号、固定候选及已核准的协议清单仍可选用。原先具备 Chat Completions 权限且 Responses 清单为空的企业，可在已获准读取目录的官方账号下点「获取模型列表」选择。撤回的 Responses 型号不能据此切换接口。

指定企业在启用注册账号普通聊天并打开 `allowManualChatCompletions` 后，可继续使用已保存的兼容渠道。新增时先点「获取模型列表」。仅当兼容服务明确不提供目录或返回空列表时可以手填。其他失败请按提示核对权限、账号或网络后重试。关闭开关会保留原记录并停止使用兼容渠道。

在已启用企业普通聊天的 `AIWorkbenchConfig` 中，可由运维填写 `registeredOfficialResponsesModels`。默认不填，不产生任何 Responses 资格。每条记录使用带日期的官方型号 ID（`model`），声明 `textOnly: true`、`streaming: true`、`reasoning: "none"`（显式发送）或 `"omit"`（不发送），另有旧协议能力证据时才填写 `chatCompletions: true`，并写入非空的 `evidenceRevision`。只在确认该型号的文字和流式行为之后填写；模型目录能查到、账号已保存都不是能力证据。证据变化后原选用须重新确认，不会自动回到旧接口。

型号的能力记录不代表该账号已经实际连通，也不授予平台自测调用或其他业务的付费权限。
