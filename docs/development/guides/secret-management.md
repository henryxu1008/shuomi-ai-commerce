# 凭据管理

生产凭据不得写入仓库，包括 `.env`、配置、Kubernetes Secret manifest、临时脚本、文档示例和调试输出。配置使用私密注入与准确作用域，不打印凭据或把它传入可观察的命令参数。

## 当前配置入口

- Go 应用使用显式绝对路径的私有 JSON manifest，见[当前入口地图](../repository-structure.md#current-entrypoint-map)与[配置退休边界](../repository-structure.md)。
- Console 的身份与 BFF 配置见[前端 README](../../../web/listingkit-ui/README.md)和 [Account Compose](../../../deployments/docker/account-compose/README.md)。UI 需要的 `ZITADEL_ISSUER_URL`、`ZITADEL_CLIENT_ID`、`ZITADEL_CLIENT_SECRET` 与 redirect URI 由相应私密环境提供；本目录没有需要复制的前端 `.env.example`。
- 当前 AI 读取已发布 route 所属组织的准确凭据。全局 `openai:`、仓库自有 `TASK_PROCESSOR_OPENAI_` 以及成员/全局凭据回退已按 [当前系统边界](../../architecture/project-boundaries.md)退休；凭据物理表、明确作用域的 Get/Save、引用与版本合同不变。
- 旧 `listingkit.zitadel.*`、allowlist 和 RabbitMQ 配置示例不能恢复已退休授权或输入；拒绝旧字段的陷阱仍按[当前配置说明](../repository-structure.md)保留。

## 已退役的部署配置

硕米当前不使用 Kubernetes 部署。仓库不再提供集群清单、集群凭据配置或相应的发布脚本；不要为本地 Docker 启动创建集群或导入集群凭据。历史 ExternalSecret 及凭据轮转约定见[退役前版本](https://github.com/henryxu1008/shuomi-ai-commerce/blob/c96d28372b34db9f3c62ec4f2bded487b96e655a/docs/development/guides/secret-management.md)。本次源码退役不会删除、轮换或发布任何既有实例的凭据。

删除当前文档中的明文不代表 Git 历史或既有凭据已失效。实际轮转、历史重写与实例配置变更分别沿明确范围处理。
