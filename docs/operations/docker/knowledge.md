# 当前企业知识库（#557 Slice A）

依据 [冻结架构](../../architecture/domains/workbench/agent-knowledge-context.md) 和 [#557](https://github.com/qq550723504/task-processor/issues/557)。

本切片交付企业知识库与资料管理：创建、改名、停用、上传、版本替换、处理状态和正文预览。
每个知识库最多 4 份 ACTIVE 资料；TXT、Markdown 直接规范化，文本 PDF/DOCX 使用固定 Tika 4.0.0 提取。
不包含 OCR、模板、向量检索、Agent 选择或模型调用，资料不会自动用于 AI。

#558 的冻结执行上下文、Citation 与本地 dispatch permit 接口见
[Knowledge context 消费说明](../../engineering/knowledge-context-consumption.md)。
它仍不开放 Agent/模型入口；#559 负责后续接线。新 schema 仅用于新的空项目，
已初始化的 #557 试用项目继续使用其匹配镜像，不能就地追加本切片表或重建该保留实例。

## 启动与入口

对全新的空项目，按 [统一启动说明](modules.md) 在私有 `.env` 设置独立项目名、三个空闲端口和插件目录，准备同一发行版本的镜像。在 `deployments/docker/account-compose` 运行下面的启动命令；文末的 `go test` 和前端测试从仓库根目录开始。

```sh
sh ./compose-modules.sh start
```

知识库已包含在统一安装中。旧的知识库专项实例继续使用原固定版本、私密配置与卷，不要改成新清单。

首次启动会生成私密凭据。按[账户手册](account-compose.md)的说明私下交接该实例的初始登录凭据；不要将卷中的密码复制到 Issue、PR 或聊天。
登录后在当前企业打开配置的应用地址下的 `/workbench/ai/knowledge`。
MinIO / mc 从[官方 MinIO Release](https://github.com/minio/minio/releases/tag/RELEASE.2025-04-22T22-12-26Z)和
[官方 mc Release](https://github.com/minio/mc/releases/tag/RELEASE.2025-04-16T18-13-26Z)的固定二进制构建，
Dockerfile 校验各架构已固定的官方 SHA256；首次构建需要访问 GitHub Release，提供 amd64 / arm64。
本轮实际构建运行的是 amd64，arm64 构建未执行。
原 Quay 固定镜像与 DockerHub 同版本镜像在开发验证时无法拉取，不作为启动依赖。
本地 bootstrap 管理员允许管理；常规 `listingkit_admin/platform_admin` 可管理，
`listingkit_operator` 只读且页面隐藏管理控件，`listingkit_viewer` 不可读取。每次读取和写入都重新验证企业授权。

1. 创建知识库，打开详情。
2. 选择一份文件并确认资料名称；请求总大小不超过 10 MiB、文件名不超过 255 UTF-8 字节、资料名最多 120 字符。
   浏览器为有界 multipart 元数据保守预留 4 KiB；临界文件须缩小后提交，API 总请求上限仍为 10 MiB。
3. 查看真实处理状态；AVAILABLE/PARTIAL 可预览纯文本，PARTIAL 会显示原因。
4. 重新上传会建立新版本。新版本处理或失败时仍可预览旧的可读版本。
5. 停用资料释放一个有效资料名额；停用资料或整个知识库立即禁止预览，V1 不提供恢复或删除。
6. 若写请求结果不确定，点击“重试同一次操作”。页面保留原键与原命令；不要关闭页面后另起同一创建操作。
   原请求未确认时，重试的权限拒绝不能证明前次未发生；页面保留原键，恢复访问后再确认同一次操作。
7. 当前企业读取权限撤销或读取返回授权错误时，页面隐藏缓存名称、文件名和正文并取消旧读取；授权错误保持到点击“重新确认”并重新取数。未确认写操作的原键继续保留。

## 数据与运行边界

- 应用 PostgreSQL 实例中的独立 `knowledge` database 保存事实、解析正文和租约。
- `knowledge_owner` 只用于显式 Goose schema-init；运行角色 `knowledge_runtime` 最多 4 连接，
  只有所需 SELECT/INSERT/可变列 UPDATE，无 DDL、TEMP、跨业务库 CONNECT 或角色继承。
- 原文件保存在私有 MinIO 卷的 `knowledge/knowledge/*` 命名空间，运行凭据只允许该前缀 GetObject/PutObject。
  重复写入复用确定对象身份并先检查摘要与大小；浏览器没有对象 URL 或 key。
  合成集成检查已用实际 bootstrap/policy 的非 root 运行凭据验证缺失对象、首次上传、不可覆盖、读回、禁止删除与前缀外写入。
  本文件 policy 对应固定 MinIO；若单独配置 AWS S3，必须按[官方 HeadObject 权限要求](https://docs.aws.amazon.com/AmazonS3/latest/API/API_HeadObject.html)
  为专用私有 bucket 配置 `s3:ListBucket` 以区分缺失对象的 404 与拒绝访问的 403。生产 S3 仍为 NOT_RUN。
  对象 endpoint 留空使用 AWS 默认 HTTPS；自定义外部地址必须 HTTPS。HTTP 仅允许固定 `knowledge-objects` 服务、localhost、loopback 或私网 IP。
  知识库专属 HTTP 客户端禁止所有重定向，且不使用环境代理；配置错误须修正原 endpoint，不能自动转发签名请求或正文。
- Tika 只连接 internal Docker network，无公开端口、凭据或宿主目录；非 root、只读 rootfs、256 MiB 临时盘、
  2 CPU/2 GiB/128 PID，仅 PDF/OOXML parser，关闭 OCR/嵌入文档/请求配置。
  [官方配置说明](https://tika.apache.org/docs/4.0.x/configuration/index.html)与[服务端边界](https://tika.apache.org/docs/4.0.x/using-tika/server/index.html)。
- 后台每 5 秒最多领取 2 个立即可运行任务（合同上限 4），租约 30 秒、处理截止 20 秒、最多 3 次解析尝试。
  重启从数据库恢复；缺失对象标记 UPLOAD_INCOMPLETE，相同上传键与字节可恢复原 Revision。
- 企业切换时清空旧企业数据、请求与预览。结果不确定的写操作先用原键收敛后才能切换企业。
- 打开详情每 5 秒同步知识库与资料状态，其他管理员的改名/停用会反映在页面；停用后移除正文预览、替换等操作。启用原文件删除时，满足资格的已停用资料仍可显示原文件管理。

对按统一入口新装的项目，在同一目录运行 `sh ./compose-modules.sh stop` / `sh ./compose-modules.sh start`；如启用过可选功能，沿用原选项。停止不会删除资料或凭据。现有未启用知识库的实例不能就地追加 schema；这里不授权改动共享实例或卷。

## 原文件删除 V1 的启用条件

默认关闭。仅在使用当前空安装 schema、已启用企业容量计量、已固定部署 ID 的专用非版本化 MinIO 实例中启用。
当前 [#1103 架构](../../architecture/domains/workbench/knowledge-original-file-deletion.md)定义资格、存储证明和续行合同。

1. 由环境负责人核对桶及私有前缀无版本化、对象锁、保留、生命周期或复制路径。启用和未结操作期间固定原桶与部署身份，并限制同一前缀的写删身份。
2. 停止旧 writer，撤销其写凭据，并用旧凭据确认 PUT 被拒绝。为支持当前协议的 writer 使用独立新凭据。为删除端创建单独身份并仅绑定 [V1 删除策略](../../../deployments/docker/account-compose/knowledge-original-delete-policy.json)。
3. 由 Knowledge schema owner 在空安装的 `public.knowledge_original_generation` 写入 `(singleton=true, generation=<新 UUID>)`。运行账户只读该记录。使用相同 UUID 配置服务私密配置中的 `knowledge.originalDeletion.generation`。把删除身份凭据放入该配置段的 `accessKeyId`、`secretAccessKey`，并设 `allowNew: true`。
4. 关闭新增入口用 `allowNew: false`。保留原代际配置、支持该代际的 writer 和删除核验身份，以便核实已受理操作。需要停用且没有支持此合同的回滚镜像时，停止相关 writer，由当前协议修复前进。

从「我的知识库」打开仍在使用的知识库，先停用测试资料，再从「原文件管理」永久删除。回执完成后从「资源与额度」查看用量。
当前已安装环境的就地 schema 变更、凭据轮换和真实数据操作单独准入。

## 开发检查与验收边界

开发检查使用隔离 PostgreSQL、合成文件和私有 Tika；不使用企业真实文档。

```powershell
go test ./internal/knowledge/... ./internal/integration/documentparser/tika ./internal/integration/s3 ./internal/authz
go test -tags=integration ./internal/integration/persistence/knowledge ./internal/app/httpapi -run "TestKnowledge|TestCurrentKnowledge" -count=1
go test -tags=integration ./internal/integration/s3 -run TestKnowledgeMinIORuntimeMissingObjectAndImmutableRoundTrip -count=1
# 可选：仅指向独立 localhost Tika 开发实例
$env:KNOWLEDGE_TIKA_TEST_URL = "http://127.0.0.1:29998"
go test -tags=integration ./internal/integration/documentparser/tika -run TestTikaPinned -count=1
cd web/listingkit-ui
pnpm.cmd typecheck
pnpm.cmd test src/lib/server/knowledge-proxy.test.ts src/components/workbench/knowledge/knowledge-page.test.tsx
pnpm.cmd build
```

实现自检与 CI 不等于用户验收。真实企业文档、生产 S3/Tika、完整登录浏览器用户试用和 Agent/模型消费均为 NOT_RUN；
用户或指定独立验证者确认实际使用效果后才可接受本切片。PR 不自动合并或关闭 Issue。
