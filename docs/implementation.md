# 公开版验收记录

## v0.1.0-preview.49-public.2

统一公开仓库、README、命令帮助和发布页的产品名称为「灵途 CLI」。源码仓库迁移到 `jasonxu591-cmd/lingtu-cli`，Go 模块路径与仓库地址一致。

## v0.1.0-preview.49-public.1

此源码版本以官网已发布的 `v0.1.0-preview.49` 为基线。公开仓库从独立的初始提交开始。

- `make check`、`make build` 与 `make test` 通过。Go 回归启用竞态检测。在带 Pillow 的隔离环境中，162 项 Python 测试全部通过。
- 本地测试密钥签名验证成功。完成 macOS、Linux、Windows 的 ARM64 与 x64 共六种目标构建。macOS ARM64 隔离目录完成签名安装和卸载，Go 回归覆盖签名升级与失败回退。
- 源码发布验证使用本地与模拟环境。Windows 与 Intel Mac 实机及真实生成、扣费和平台发布仍待对应环境验收。
