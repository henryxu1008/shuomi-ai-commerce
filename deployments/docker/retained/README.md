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
## 隔离副本：FX 冷启动恢复

这不是普通启动命令。正式镜像保持原有空闲门禁。维护程序与只读前置检查都由原命令带 `shuomi_isolated_fx` 标签单独构建；旧安装必须将已评审改动最小回移至原版源码，记录原版、回移版和两个二进制摘要，不得用新主干程序冒充旧版本。

`version_pair.py` 的 `IsolatedColdFX` 由安装专属适配器调用，仓库不提供直接操作生产的适配器。适配器须全程持有该安装**原有发布锁**，不能以另一个文件锁、队列里没有 poller 或调用者勾选替代。合同如下：

1. `verify_isolated_original` 核实可恢复备份、原安装隔离副本的镜像对/入口/配置、两个 PostgreSQL 身份、卷/库名/角色、原身份签发方、Temporal 地址/命名空间和两个原 Run。排除其他 worker、发布者和任务发起者。Linux 隔离 netns 仅 loopback，原依赖共享该空间；不提供外联、代理、主机套接字、特权或可转发的服务。返回冻结安装证明的 SHA-256。
2. `check_original_non_fx_prerequisites` 执行已锁定的只读探针 `isolated-fx-prerequisites <原策略> <原应用profile>`。OIDC、SQL、默认 Temporal 等原前置条件均要通过，唯一剩余阻塞是原 FX 任务待领取。程序不会启动服务；实际领取前还要重新核验一次。
3. `original_receipt_dir` 为该安装固定、持久的回执目录，不可在 UNKNOWN 后另换目录。由 `frozen_helper_frame` 提供原 run/地址/定时事件、配置及二进制摘要；`start_isolated_original_helper` 只启动一次锁定的 `isolated-original-fx <原配置>`，提供二进制 stdin/stdout。握手超时、失联或非零退出时必须停止并核实**真正的子容器/进程**，不能把 CLI 退出算作 worker 已停；不自动重试。
4. 子程序独立读取真实历史和原发布回执，使用原 worker（2 个工作流、4 个活动）。允许原取汇率请求在物理断网下自然失败；不创建新汇率。必须原 Tick 正常完成、信号抵达同一 Coordinator、回到已知等待状态，无新准备/发布/查单，原价格版本不变。
5. `require_helper_exited_and_exclusive` 核实 worker 退出后，`check_original_full_idle` 再执行**原入口完整** `-check`。成功仅说明此隔离副本可恢复；不启动应用、不安装镜像、不修改计划，也不据此直接切换生产。

Temporal 1.31.2 的原 sticky 任务已超时却仍被近似积压统计计入时，仅允许上述双任务隔离恢复使用 `QueueEvidence`。私有适配器必须在原锁内用官方只读 `GetTaskQueueTasks` 和分区检查完整枚举原队列，并通过 `read_original_expired_fx_queue` 在启动前、nonce 确认时分别实时重读同一结构化证据；缺页、其他版本/分区/活动或证据变化均拒绝。只接受原 Tick、原 Coordinator 当前任务和同一 Coordinator 已超时的上一条任务，非普通启动旁路；后置原队列归零、SQL、历史及完整原门禁仍需通过。

离线单测不等于旧数据恢复成功。副本演练和正式切换需要分别验收。

## 原数据迁入新栈：先核离线清单

[restore_plan.py](restore_plan.py) **只生成私有盘点结果，不生成可执行的 Compose 或放行部署**。用受保护目录的既有回执，不读取 Docker，不读卷或备份正文，不会执行初始化、DDL、模型、FX worker 或端口切换。需要 Python 3.10+；核对新镜像时使用 Node 和已有的 [标准镜像选择检查](../verify-release-images.cjs)。命令在所有静态证据一致时也只返回 `executable=false`。

~~~text
python -B deployments/docker/retained/restore_plan.py PRIVATE_PROFILE.json INDEPENDENT_PROFILE_SHA256 NEW_PRIVATE_SUMMARY.json
~~~

私有 profile、原始回执和输出都放在仓库外的受限目录（Windows 使用原安装 ACL）。从已核定的独立来源取得 profile 摘要，不要把临时清单自己算出的摘要当成授权。命令只新建结果，不覆盖文件。完整、不含真实账户资料的输入例见 [fixture()](../../../tests/acceptance/retained/test_restore_plan.py)。关键输入：

- 在 profile 指定 `sourceCommit/sourceTree/originalProject/excludedProjects/issuerOrigin/appOrigin`、原 pair 两个槽名 `oldRoleSlots` 和原身份容器 ID。排除在用的其他项目；真实 Engine 的名字占用、宿主转发、证书与已登记回调仍须单独验收。
- `files` 把各证据键绑定到同目录 **JSON 文件名和原始字节 SHA-256**。必需：`manifest`（原只读备份清单）、`volumeMap`（独立冻结的原采集 alias/name 数组，不是从新 mapping 反推）、`mapping`（原 alias/source/archive、独立目标 project/newVolume）、`pair`（历史 pair-active）、`originalInspects`（原完整受保护 Docker inspect 数组）、`oldConfig/newConfig/migration`。迁移约定绑定旧/新 commit 与配置字节摘要；`remove` 为空或只含此前审过的 `/startupTimeoutSeconds`。其他字段含身份、权限及已有功能保持原样；绝不按新版报错自动删字段。
- `target` 绑定新版 `commit/tree`、受审服务 `serve`、按该发布**独立**固定的 `approvedImageIDs`、原始消费容器 `originalConsumers`、新 Compose 卷键到原归档 alias 的 `volumeAliases`。标准渲染的同项目默认卷名可明确映射到已核克隆，结果只记对应关系，不修改 Compose。验证新栈角色的挂载目的地、读写方式与原消费方一致；本来挂在旧容器而新服务不消费的卷也完整保留。手工管理的旧服务另附源端固定的 `originalPeers`（从历史 PEERS 导出的角色→准确原容器名）交叉核验唯一原 ID 和挂载；不以目标映射自证归属。新角色与手工 PEERS 键不同时须另附独立审过的 `roleCrosswalk`（精确旧/新 commit、原 PEERS/inspect 文件摘要、`roles: {新角色: 旧键}`）；不能猜名称、替换原 Compose 角色或使用一对多映射。可附原 `historicalSupport`（按角色的原 id/image/launch）单列旧启动回执。其不匹配保持 HISTORICAL_NO_GO，既不冒充原 pin，也不把旧启动回执当成新版数据归属或镜像的凭证。可提供独立截取的 `activeVolumeNames`（全量实际名称数组，含无项目标签的卷）拒绝命名碰撞；不提供则为未核实，即使提供也不代表切换时仍空闲。不要为凑齐镜像填入未经证明的原 support tag/旧 pin。
- 已获新镜像时一起输入 `baseRender/imageSelection/newRender`（标准入口生成的三份离线私有 render）、`buildReceipt`（标准 `All` 构建回执）、`newImageInspects`（按新栈服务键列出精确 image inspect）。缺这组时只能输出保全清单，不提供候选服务。主机 bind 内容的独立证据并不由镜像标签证明。
- 可附准确诊断的 `loaderBuild/loaderContainer/loaderResult`。若诊断共享隔离 holder，另附该 holder 的 `loaderHolder` 原始 inspect（无网络、无端口；绑定准确容器 ID）。失败且未绑定准确配置时只记为“已有拒绝、未绑定”；成功必须再有绑定同一候选配置、二进制与运行 ID、退出回执、标准输出摘要的 `loaderBinding` 及原始结构化 `loaderModules`，否则仅记“未绑定”。解析通过不等于数据库角色、已装模块、对象存储、当前账户、原任务或业务验收通过。二进制诊断不充当标准镜像。
- 返回的服务/挂载只是对照表，不含可运行命令、主机端口、私有绑定源或凭据；真实主机排他、独立副本与原安装保全、全套 SQL/Temporal idle、原功能及浏览器验收仍未执行。不会因此省略或改变现有启动门禁。

## 换版时核对模型自动维护

沿用原换版锁、只读数据库身份、已签核配对和备份流程。主机适配器从同一个已复核版本构建 `go build -trimpath -o <专用位置> ./cmd/retained-model-guard`，固定程序和 `model_guard.py` 的文件摘要。每次加锁操作创建一个 `Guard(绝对路径, 程序摘要)`。通过 `reader(sql)` 在原业务库的只读可重复读事务内执行程序返回的固定单条查询，返回一行 JSON。只将必要的公开能力和平台价格记录送入本地进程标准输入，禁止记录原文。程序无供应商调用或写库路径。

- 首次接入先核对以往的完整配对、原公开能力历史前缀、账号、门店、授权和账本，再用 `bootstrap(reader, 已核实的旧元数据)` 精确匹配原路由、历史和选项三份摘要。持久化并保护返回值。此后仅使用 `advance(reader, 已封存的元数据, 本阶段元数据)`，不得从当前数据库重新建立基准。元数据保留原有账号计数、门店和公开缓存计数，前三项路由摘要由同一次查询填入。准备、备份前后、停机前、恢复和验收均沿用此校验。跨进程接续上一个已核实阶段的结果，最终配对封存最新的 `modelSeal`。
- 所有未变范围继续精确比对。自动历史的每个新版本必须接在已核实的唯一末端。仅允许原发布服务的同价续期或容量更新、公开规格更新及官方美元汇率正常周更。按原发布规则重建整份结果，逐条检查已关联型号、用途、协议、费率、其余绑定与汇率。实际调价、手工修改、无依据缩短时效、首次关联、删除、回退、分叉、缺失证据和未知变更都暂停复核，保留现场。未来新增型号使用同一发布规则即可。
- 信任边界为原本受保护的数据库写入方、权限和已封存快照。历史自动报价不保留完整请求和凭据引用，无法独立重算其请求指纹。核对原发布者、命令、时间、父版本、内容摘要及重建结果，历史按行摘要保护。公开能力与周汇率另核对可重算的请求指纹。
- Temporal 仍需确认唯一原工作流、等待状态、未请求停止及原安全时间窗口。`FXHistory.observe(上次回执, 当前运行标识, 完整事件)` 核对同一运行的不可变历史前缀，允许已完成的调度增加事件。执行中或接近触发时先等待安全窗口，禁止发信号、暂停定时任务或跳过核对。
- 隔离 CI 通过 `critical_go.py` 自动发现该包，使用一次性 PostgreSQL 实测多型号续期、汇率和规格交错以及异常写入。`isolated-python.py retained` 验证跨阶段接续、不可回退和调度前缀。真实模型核验由用户发起。
