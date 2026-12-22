# 本地 Docker 启动

在本目录运行日常命令：`sh ./compose-modules.sh start`。可将 `start` 换成 `check`（只检查配置）、`status` 或 `stop`。

专项配置按职责归入 [Docker 目录分组](../README.md#部署目录按职责分组)，不在本目录混放。短信、个人/企业核验、Chatwoot、公开 CRL 和公网入口默认都不开。需要时在同一命令加[对应选项](../../../docs/operations/docker/modules.md#optional-integrations)，例如 `sh ./compose-modules.sh --sms-volume check`。

四个短命令都先核对私有发布镜像清单。缺失、未选全或误改服务配置时，不启动、停止或查询容器。`check` 只做离线检查，不验证镜像是否已下载。宿主需有 Node.js 18+ 和支持 `config --no-env-resolution` 的 Docker Compose，无需 npm 安装。

首次启动新空项目，先按[启动手册](../../../docs/operations/docker/modules.md#build-and-start)准备独立项目、端口、插件和私有镜像配置。完整的[账户与模块说明](../../../docs/operations/docker/account-compose.md#daily-start)集中在 `docs/operations/docker/`。

已有实例沿用原项目、发行版、配置和卷，参见[保留实例说明](../retained/README.md)。不要用新安装命令升级旧实例。

`cmd/supply-asset-init` 是供应链 Asset 数据库的独立维护程序，不随日常启动自动运行；见[供应链初始化与正常启动](../../../docs/operations/my-supply-chain-shein.md#初始化与正常启动)。
