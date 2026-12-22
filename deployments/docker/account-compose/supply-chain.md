# 我的供应链可选装配

Account Compose 默认不启用供应链，也不会在启动或重启时初始化 Asset 数据库。需要启用时，由目标专用 Asset 库的维护者预建 `supply_asset_runtime` 角色，再从仓库根目录手动运行 [`cmd/supply-asset-init`](../../../cmd/supply-asset-init/main.go)。

`-dsn-file` 使用私有绝对路径，指向该库的本机连接配置；`-confirm-database` 必须与实际库名一致。只有首次安装全新空库才加 `-install-empty-schema`；已有合格 schema 仅补运行权限时省略。

[PowerShell 命令示例及完整启停步骤](../../../docs/operations/my-supply-chain-shein.md#初始化与正常启动)（含 Product、Asset、Store 的准备顺序）。
