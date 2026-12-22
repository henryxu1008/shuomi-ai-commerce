# 脚本入口

要启动本地完整业务环境，请用 [Docker 启动手册](../deployments/docker/README.md)。这里的本地 UI、测试和构建工具都不是部署入口。

| 日常开发 | 做什么 |
| --- | --- |
| [test-fast.ps1](test-fast.ps1) | 跑常用 Go 包和边界测试；Git pre-push 也用这条入口。 |
| [test-all.ps1](test-all.ps1) | 运行整个根 Go 模块的测试。 |
| [start-listingkit-local-ui.ps1](start-listingkit-local-ui.ps1) | 单独启动本地开发 UI，不启动后端或数据库。 |

| 专项任务 | 去哪里 |
| --- | --- |
| 构建镜像、安装包或采集插件包 | [release/](release/)；[镜像构建](../docs/operations/application-image-build.md)、[本地安装包](../docs/operations/runbooks/local-installation-management.md)。构建不等于发布。 |
| 安装或迁移数据库结构 | [schema/](schema/)；按对应模块选择单项脚本，先确认目标和授权，不会随日常启动自动执行。 |
| 本地批量导入、保留实例准备、调用恢复或凭据配置 | [operations/](operations/)；这些是有条件的人工操作，不是启动步骤。 |
| 代码健康检查、依赖分析及基线 | [tools/quality/](../tools/quality/)；日常 CI 入口仍为 `make code-health-verify`。 |
| 开发机 Git hooks、独立 Temporal 开发容器 | [tools/dev/](../tools/dev/)；[Temporal 启停](../tools/dev/temporal/) 仅供专用开发环境，不用于保留实例。 |
| 从本地 GeoNames 原始文件重建地域目录 | [tools/geography/](../tools/geography/)；[数据来源与生成说明](../docs/architecture/platform/identity/account-region-catalog.md)。 |
| 运行专项验收或脚本回归 | [tests/acceptance/](../tests/acceptance/)、[tests/docker/](../tests/docker/)、[tests/scripts/](../tests/scripts/)；需要 Docker、数据库、浏览器的验收并非离线单元测试。 |

以下两个原路径是已有调用约定，不是日常启动入口：

- [issue357-runtime.mjs](issue357-runtime.mjs) 是隔离验收的控制命令。UI 和运行工具可来自不同的准确 Git 版本；保留唯一入口，才能用所属版本检查或收尾。实现模块和测试放在 [tests/acceptance/issue357/](../tests/acceptance/issue357/)。
- 旧 [build-push-deploy-listingkit-workbench.ps1](build-push-deploy-listingkit-workbench.ps1) 必须无条件拒绝发布和回滚，不是可用的发布命令。
