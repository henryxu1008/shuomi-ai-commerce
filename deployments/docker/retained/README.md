# 保留 Docker 实例的启动与换版

本目录供已存在的 Docker 试用实例接入。Linux 容器入口和只读启动检查位于 [cmd/retained-entry](../../../cmd/retained-entry/)，两服务换版与回退事务位于本目录，验收放在 [tests/acceptance/retained](../../../tests/acceptance/retained/)。镜像构建仍沿用仓库的构建入口，现有实例的 Docker 连接、共享锁、版本回执、备份和私有配置由实例 adapter 管理。

目录重组后，已登记的实例必须沿用记录的锁定 checkout、原 Compose 文件路径、原私有环境与镜像回执；不得改用新空项目的 [统一入口](../README.md) 进行重建或任意替换挂载路径。

## 容器入口

从仓库根目录构建 Linux 入口。镜像的原有构建与初始化流程保持独立。

~~~powershell
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
go build -trimpath -o retained-entry ./cmd/retained-entry
~~~

实例把批准的入口二进制和启动策略作为只读目录挂入容器。原命令及参数放在分隔符后。入口等依赖通过后用原进程替换自身。维护时可用相同参数加 `-check`，省略原命令以只执行检查。正式实例应记录入口二进制、启动策略和所核验实例配置的摘要，以及挂载、命令和实际镜像 ID。

~~~text
/opt/retained/entry -config /opt/retained/policy.json -profile frontend -- /original/entrypoint original-arguments
~~~

策略使用 JSON。测试使用的最小策略见 [合成健康检查](../../../tests/acceptance/retained/policy.json)。实际地址和应用配置在私有实例中填写。

- `profiles` 下每个 profile 是有序的 `checks`。`http` 需要 `url` 和预期 `status`。健康探测使用 GET、限制到私网或回环地址，保持 TLS 证书校验。HTTP 重定向会失败，探测绕过代理并拒绝连接公共地址。前端 profile 指向后端的实际就绪端点，即使 Docker 同时拉起两个容器，前端也会等后端可用。
- `postgres` 需要回环 `address` 和 `database`。仅核对服务是否接受 PostgreSQL 启动交换，入口不提交凭据。
- 后端 `/usr/local/bin/current-application -config <绝对路径>` 必须使用先检查 `oidc`、最后检查 `idle` 的 profile。原命令的配置路径须与 `application.configFile` 一致。`application` 提供原应用配置文件 `configFile`、`databasePort`、`databases`（`acquisition`、`productAgent`、`imageAgent`、`commercial`）、`identityIssuer`、`temporalAddress`、`temporalNamespace` 和 `fxNamespace`。证书沿用原容器的信任配置。OIDC 核验实际 HTTPS discovery 和 issuer，已有应用身份和数据库角色保持不变。
- `idle` 使用现有应用凭据，运行固定的只读 PostgreSQL 查询及只读 Temporal RPC。检查包括刊登、采集、图像、模型调用、预留和相关队列。查询出错、可见性不全或存在未处理工作时不启动业务进程。通常要求无未结模型调用。确有原流程核验过的静止历史调用时，实例可提供 `retainedInvocationsSHA256`，并且仍须满足现有固定的保留断言。仓库不记录该值，也不接受策略提供的 SQL。
- 可选 `pauseFile` 是实例约定的绝对路径。该路径存在会暂缓启动。策略和应用配置都在启动时读取；应用的私钥、口令和运行配置不能放入仓库。

## 两服务换版与回退

[version_pair.py](version_pair.py) 接受调用方提供的 Docker adapter、记录目录、两服务名称和回调。它不发现 Docker context，不打开宿主机 Docker socket，不执行初始化，不从镜像标签推断发布授权。实例保有当前二进制摘要、源及目标镜像回执、安装参数、已有数据检查和外部操作边界。升级保留现有入口、原命令、健康检查、网络、身份与挂载。

事务借用实例现有锁。旧配对和候选的确切身份先写进收据；候选使用 `restart: no`。旧配对均解除自启后按顺序停车并保留，先起后端，健康后再起前端。健康收据写入磁盘后，只给新现役配对启用自启。回退先核对原配对、候选的 ID、启动参数以及待处理业务。活动状态无法确认时保持现场，供持锁的操作者再次核验。已完成换版如需降回前一版，重新核验现役配对、数据兼容和目标镜像，按一次新的换版执行。

### 实例 adapter 接口

- 在持有该实例原发布锁的完整时段内调用 `PairChange.apply(source, targets, admitted)` 或 `recover()`。`admitted` 传入实例已核实的两份容器 inspect 快照。通过环境已审核的镜像 ID/版本、ACL、配置摘要和实际运行配对绑定 `before_stage`；在 `before_stop` 再核对业务空闲和受保护依赖。`targets` 按 `current-application` 和 `listingkit-ui` 提供精确不可变镜像 ID 及已批准的标签。
- Docker adapter 提供 `inspect_container`、`create_container_from_config`、`update_container`、`rename`、`start` 和 `stop`。找不到指定容器时转换为 `version_pair.MissingContainer`，其他 Docker 请求错误转换为会使事务失败的异常。
- `before_start` 使用现有只读业务守卫。`wait`、`verify`、`verify_rollback` 用实际健康检查和依赖核验。`rollback_admission` 只允许身份已确认且可以安全停止的候选进入回退。`completion` 把 arm 后的证据写到实例现有格式的活动发布收据。主机具体地址、容器名、回滚归属、数据库备份和挂载凭据仍由实例所有者维护。

## 验证

~~~powershell
go test ./cmd/retained-entry ./tests/acceptance/retained/...
python -B -m unittest discover -s tests/acceptance/retained -p 'test_*.py'
go test -tags integration ./cmd/retained-entry -run '^Test(ListingAttempt|PreparationBatch|ImageSlot)StartupGuardPostgres$'
~~~

PostgreSQL 测试使用独立临时容器，验证刊登终态、已取消准备批次的子项与计数，以及图像结算和发布凭据的判断。

真正的冷启动试验使用无外网的独立内层 Docker 守护进程。显式传入本机 Docker context、和本机 Engine 版本一致的 Linux 工具目录、已缓存的 glibc 镜像和测试镜像。工具目录需要 `docker`、`dockerd`、`containerd`、`containerd-shim-runc-v2`、`runc`、`docker-init` 和 `docker-proxy`。在 Docker Desktop 上可以从已经安装的同版本 ISO 提取这些文件。依赖可以从本机 Go 缓存构建，试验不会拉取镜像或触碰现役实例。

~~~powershell
python -B tests/acceptance/retained/cold.py --context <local-context> --engine-tools <tools-dir> --engine-image <cached-glibc-image> --fixture-image <cached-Alpine-image> --evidence <new-directory>
~~~

试验外层需要运行内层 Engine 的权限，但不挂载宿主 Docker socket，容器网络关闭。脚本比对内外 Engine 身份，每次写入只允许指定的合成试验目标。用同一事务测试健康失败回退、未确认活动阻断回退，以及新镜像继承入口和数据卷。只重启内层 Engine，核对只有新现役实例恢复，且后端未就绪时前端业务进程不会启动。主机实例不会被启停。
