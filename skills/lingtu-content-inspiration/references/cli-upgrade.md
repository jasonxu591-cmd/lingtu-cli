# CLI 升级与 Skill 同步

适用于用户明确要求升级灵途 CLI，包括仅说“帮我升级灵途 CLI”。由 Agent 完成，不把安装命令交回用户手动执行。使用本 Skill 随包安装器及其绑定的签名公钥、stable 地址，不猜版本号；先用 schema 确认本机是否提供 update 命令。

## 确认现有位置

先执行包内只读检查，记录升级前版本与绝对 CLI 路径：

```sh
python3 <本Skill实际安装目录>/scripts/setup_cli.py --check --capability inspiration --require-command auth login
```

`ready` 和 `upgrade_required` 均继续显式升级；`missing` 按首次安装准备，升级前版本记为“未安装”；`check_failed` 先诊断，不覆盖异常程序。当前程序位于非默认目录时，使用检查返回路径的父目录，不能另装到默认路径后误报原程序已升级。符号链接或多个安装位置不明确时先定位用户当前使用的安装，不能盲目覆盖或修改 PATH。

确定当前宿主的业务 Skill 安装根目录：优先本次已确认的宿主/安装位置或当前实际加载的已安装 Skill 的父目录；例如 Codex 的 ~/.codex/skills、WorkBuddy 的 ~/.workbuddy/skills、Claude 的 ~/.claude/skills。不能把开发源码目录或临时导出目录当作宿主安装目录。仅在无法确定且存在多个候选时询问宿主或位置，不重复询问已授权的升级。

## 优先使用 CLI 升级命令

已有 CLI 时，先运行 `lingtu schema update --json`（lingtu 指上文检测到的绝对路径）。支持该命令就直接运行：

```sh
lingtu update --skills-directory <已确认的当前宿主Skills根目录绝对路径> --json
# 已明确使用标准 Codex 安装目录时也可用：
lingtu update --agent codex --json
```

`update` 默认只更新当前 CLI，因此升级请求包含 Skill 同步时要显式指定宿主或目录。`update --check` 只查新版，不能代替用户明确要求的升级。同版会同步选定 Skill，本机版本较新时保留本机版本，不降级；网络/验签错误停止，不退回其他源。退出码为零且 data.skill.state=ready 后，再核对 data.version 与 CLI/Skill 实际状态。

新命令需要 Python 3.9+，升级还需 OpenSSL 3+。没有 update 命令的旧版才使用下面的兼容安装器流程；不能把新命令执行失败当作“旧版缺命令”而换方式反复重试。

## 旧版兼容：获取线上最新版并安装

使用独立安装模式，**不带 `--check`、`--ensure`**，以便即使旧版仍兼容，也读取线上 stable 签名清单并安装其指定版本：

```sh
python3 <本Skill实际安装目录>/scripts/setup_cli.py --directory <已检测CLI的父目录绝对路径> --skills-directory <当前宿主Skills根目录绝对路径> --json
```

未安装时 CLI 目录使用默认 ~/.local/bin 的展开绝对路径。安装器负责验签、归档哈希/长度验证、原子安装与回退，并用新 CLI 中嵌入的内容同步业务 Skill；不另选其他产品安装源。默认不降级；本地版本高于 stable 时说明当前是较新版本，不自行加 `--allow-downgrade`。网络/验签/权限失败时停止并说明实际结果，不反复下载安装，不绕过验证。开发模板未绑定发布信息时说明尚不能从该模板升级，不传入猜测的公钥或下载地址。

用户要求升级包含本机 CLI 和当前宿主配套业务 Skill 的同步；沿用当前配置和登录状态，不读取/重导入用户密钥，不修改未选宿主的 Skill，不触发付费任务。安装器保留上一程序，并在替换旧业务 Skill 前备份。

## 核对与报告

新命令解析 data 内的 `cli`、`version`、`skill.state` 与 `skill.directory`；兼容安装器则解析顶层同名字段。仅 `ok=true` 且 `skill.state=ready` 才能报告 CLI 与业务 Skill 均完成；CLI 成功但 Skill 未就绪时分别说明，不把部分成功说成全部完成。`agent_required`/`existing_skill` 等状态按实际返回处理，不反复覆盖已有文件。

使用安装返回的绝对 CLI 路径，运行 `version --json`、`capabilities --json` 和 `schema auth login --json`，确认版本与安装结果一致、所需能力存在；核对业务 Skill 的实际安装目录。不要用搜索或生成来验证升级，也不因升级要求重新登录、收集 API Key、充值或授权算力。

最终简短报告“旧版本 → 新版本，CLI 与 Skill 已更新”；版本相同则说明“当前已是最新版，配套 Skill 已同步”。只有安装器和本地验证完成才能这么报告；宿主需要重新发现 Skill 时提示新开会话，不宣称当前会话已热加载新版指令。
