# 本地 Docker 启动

在本目录运行日常命令：`sh ./compose-modules.sh start`。可将 `start` 换成 `check`（只检查配置）、`status` 或 `stop`。

首次启动新空项目，先按[启动手册](../../../docs/operations/docker/modules.md#build-and-start)准备独立项目、端口、插件和私有镜像配置。完整的[账户与模块说明](../../../docs/operations/docker/account-compose.md#daily-start)集中在 `docs/operations/docker/`。

已有实例沿用原项目、发行版、配置和卷，参见[保留实例说明](../retained/README.md)。不要用新安装命令升级旧实例。
