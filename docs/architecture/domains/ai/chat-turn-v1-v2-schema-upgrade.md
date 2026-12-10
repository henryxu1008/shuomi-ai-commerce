# Chat Turn 的 V1 到 V1/V2 约束升级

**Design Basis · Independent Architecture · IMPLEMENTATION_READY。独立复核绑定设计提交 `54a82c6e7bd5c9a574966a329a7bf33cf86c6679` 和 blob `4a16ea8dcdfb7c790d674646c55f6902f139ec1d`，准入见 #1781。** 设计基线 `6d51e9acfe5d98739ddcb3a97405e947d1b461b0`。依据 [#1781 已确认的 P0 范围](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781#issuecomment-7550343470)、[当前系统边界](../../../product/greenfield-no-legacy-migration.md)和[原 Chat Turn 冻结与预算合同](dynamic-agent-model-allocation.md)。只恢复原显式安装入口对当前系统一个准确旧约束的升级能力。原文「已安装的 V1 约束原样拒发」由此设计替代的唯一范围是经明确批准的 owner 安装操作。运行服务不自动升级。

后续 [#1842 保留库直接内容准备](../workbench/unified-saved-product-content.md)复用同一 owner 命令。下文的唯一约束指本设计的 V1 输入升级。当前入口还可更新准确的旧命令 CHECK，输入与命令定义都已是现行时才只读返回。

## 结果、边界与复用

现有 Chat 留在同一数据库并保留消息、原任务、请求键、草稿和原费用/待核实回执。管理员完成获准升级后，当前运行服务能够接受现行 V2 记录。业务运行、计费、权限和恢复合同继续由 Workbench、Invocation 和 Resource 持有。用户可继续查看原消息及已发回执。未发旧请求没有新增发送资格。

原 `cmd/ai-workbench-schema-init --chat-turn-only` → 获准数据库连接的名称、服务器地址和端口核验 → Workbench owner 的 `InstallChatTurnSchema` → PostgreSQL 约束 → 原 `CanChatTurns` 和 Workbench 使用路径。复用本仓库当前 `pgschema.SchemaConstraintEqual`、作用域受限的 PostgreSQL 安装入口、现有事务和 ACL 验证。新框架及迁移工具评估归 #1871。此次无 schema 版本表、新运行角色或数据变更，现有商品/模型预算与资料和历史执行兼容无扩展。

## 安装分支和原子验证

- 执行 owner 命令必须指定准确的数据库名、数据库端实际地址与端口及 `ai_workbench_runtime`。数据库目标及有效 owner 由执行 DDL 的同一事务核验。运行角色不能执行 owner 操作。继续使用有界命令超时、5 秒锁等待上限和按数据库命名的原事务级 advisory lock。复用原有受限 ACL 与 runtime 角色身份检查，异常时拒绝。
- 未安装的已知当前基础布局按原首次安装处理。已完整符合现行 V1/V2 布局且权限正确时原样返回，不修改数据库。其余情况只有原验证覆盖的四列定义、完整启用且已验证的约束、原请求与工具唯一键和运行权限均匹配，且唯一差别为 `commands_turn_input_check` 等于已知 V1 定义时，才进入升级。拒绝其他同名定义、缺约束、未验证或失效的约束触发器、相关三张表上的自定义触发器，以及作用于 Chat Turn 版本列的附加 CHECK。运行时 `CanChatTurns` 始终只按当前完整 V1/V2 定义判定。
- 对候选命令表取得排他锁，关联消息和草稿表取得阻止并发 DDL 的锁，在锁内重核旧布局和 ACL。用一个现有 owner 事务替换唯一 CHECK，沿当前表达式和 98304 字节限制，直接验证整表，无 `NOT VALID` 延迟。SQL NULL 仍可保存。缺少 `version` 或 JSON null 的旧对象会因当前 `IS TRUE` 校验失败而回滚，不修数据、不丢行。DDL 后复查全部现行约束、结构、权限。锁超时、数据或任一验证失败回滚原约束。没有表重写、业务 DML、DDL 之外的外部动作或 schema owner 变更。
- 两次协作安装由原 advisory lock 序列化。第一次成功后第二次走当前布局校验；连接/提交确认丢失后，按原入口在同一已批准目标重跑能确认安装结果。两个版本的原请求身份、状态、用量和已发恢复仍由原 owner 读取。

## 切换与验收

隔离测试覆盖原首次安装、精确 V1→V1/V2、重复运行经当前约束 OID 读回为零 DDL、V1 消息关联/原内容/原键保留、受限运行角色用正常 Chat Turn 入口写 V2。覆盖缺 version 与 JSON null、未知或漂移约束、错误数据库目标与角色、事务中止及锁争用后原约束仍在。复用原部署动作和原测试数据库，生产权限和真实试用另行绑定。

受影响写者先停止接收新轮，原发送和 UNKNOWN 保持原键查账。核验目标、当前定义、保全方式和锁影响后才允许真实安装，安装成功后才打开匹配的新写者。出现不明结果按当前 schema 与回执重核。启用新版写者之前可安全停止并按原布局授权决定回退。出现持久 V2 后，不降低 CHECK、不启动只懂 V1 的写者、不用整库回退覆盖较新回执。使用懂 V2 的读回保全记录，恢复发送须前滚到验证通过的版本。实际 35444 读查历史仅作设计证据，本阶段不操作该实例。
