---
name: lingtu-shared
description: Advanced CLI diagnostics and manual setup. Not required by business Skills. Configure and diagnose the Lingtu Zaowu CLI, manage account-center user API Keys, inspect available capabilities, and export CLI Skills. Use for explicit CLI upgrades and uninstallation, CLI setup, shared output/error rules and task handling; capability-specific workflows belong to their own Skills.
---

# 灵途造物 CLI 公共规则

## 安装与配置的用户回复

安装、首次准备 CLI 或缺少凭证时，按 [安装结果与配置引导](references/setup-response.md) 回复：默认只说安装结果和用户当前要做的一步。灵途 AI 缺 Key 时，直接给创建页面、当前系统打开终端的方法、真实 CLI 的隐藏导入命令和粘贴回车说明；已解决的排障过程、版本校验和能力清单留在内部。灵途创作缺授权时由 Agent 发起网页登录，展示实际链接与确认码。只安装时不展开算力限额或计费说明。

用户可以先安装 Skill，再由 Agent 准备 CLI。每个会话首次使用先运行包内只读检查（路径以本 Skill 实际安装位置为准）：

Windows 将下方 `python3` 改为 `py -3`（或已验证的 Python 3.9+）；默认 CLI 在 `%LOCALAPPDATA%\Lingtu\bin\lingtu-cli.exe`。PowerShell 执行带引号的 CLI 绝对路径时使用 `& "<cli路径>" <参数>`。包内 Python 引导安装仍需 OpenSSL 3+，可指定 `--openssl`；新版原生 install/update/uninstall 不依赖 Python 或外部 OpenSSL，不跳过签名检查。

```sh
python3 <本Skill目录>/scripts/setup_cli.py --check
```

`ready` 时复用返回的绝对 `cli` 路径，不要求用户修改 PATH。缺少程序或所需能力时，在允许执行本地安装的环境中，由 Agent 用 `--ensure` 协助一次签名安装/升级；已有兼容版本不重装。可通过 `--capability inspiration --require-command inspiration search` 检查指定能力。检查不联网、不读取密钥或调用业务 API。

用户明确说“帮我升级灵途 CLI”时，`ready` 不能终止升级，`--ensure` 只保证兼容也不能代替升级。记录检查返回的旧版本与路径，先用 schema update 确认命令；支持时用 update --skills-directory <已确认宿主Skills根目录> --json 更新 CLI 与 Skill，--check 不能代替升级。仅旧版缺命令时用包内 setup_cli.py 的独立安装模式（不带 --check/--ensure），指定 `--directory <原CLI父目录>`、`--skills-directory <已确定的当前宿主Skills根目录>`、`--json` 获取签名 stable 版本并同步业务 Skill；未安装使用本平台默认目录（macOS/Linux 为 ~/.local/bin，Windows 为 %LOCALAPPDATA%\Lingtu\bin）。宿主不明确时才询问位置，不写入源码或临时导出目录。核对返回 cli 的 version/capabilities/schema 与 skill.state=ready 后报告前后版本；版本未变说明已是最新版。本地比 stable 新时不自动降级，失败按实际状态说明；仅升级不进入登录或算力授权。

`check_failed` 时先诊断已有程序；安装源未发布、验签失败或发布版本仍缺能力时说明原因并停止，不反复重装、不切换其他来源。包内 setup_cli.py 需要 Python 3.9+，通过该工具安装还需要 OpenSSL 3+；新版 CLI 原生维护命令无需它们，不跳过校验。安装后继续使用返回的绝对路径，不改 shell 配置或覆盖别处的 CLI。

CLI 就绪后运行 `lingtu capabilities --json` 确认当前版本的真实能力。灵途内容灵感发现使用 `lingtu-content-inspiration`；灵途 AI 创作使用 `lingtu-content-create`（content-create 能力、content 命令）。未列出的能力不可调用，不猜测命令或用其他产品代替。下文 `lingtu` 均指检测到的实际路径。

## 配置与凭证

1. 用 `lingtu --help`、`lingtu schema --json` 和子命令帮助确认当前版本的真实参数。
2. 接入产品后，以 `lingtu config set --system <系统名> --origin <HTTPS origin>` 配置生产地址。本地开发必须显式指定 `--env development`，仅本机回环地址允许 HTTP。
   `idea` 系统生产默认地址为 `https://create.ailingtu.cn`；显式配置可覆盖，非生产不继承该地址。
3. idea 业务用户优先使用 lingtu login --system create 点击网页授权；无需手动复制密钥。以下手动方式保留给高级用户和自动化。用户在账号中心 `https://login.lingtuzaowu.com/account/api-keys` 创建并授权用户 API Key。CLI 不需要产品 `client_secret`。
4. `lingtu auth import --system <系统名>` 使用隐藏输入写入系统凭证库；非交互环境可经安全通道使用 `--stdin`，不要将密钥写进命令参数、聊天或日志。
5. 生产自动化分别提供 `LINGTU_CLI_KEY`（idea）和 `LINGTUAI_KEY`（lingtuai）；旧 `LINGTU_API_KEY` 完全停用。非生产使用 `LINGTU_<环境>_<系统>_API_KEY`（大写，连字符改为下划线），不会复用生产环境变量。
6. `lingtu status` 汇总各产品状态及地址，追加 `--verify` 使用只读身份接口；`auth status` 默认只检查是否已配置，`verified:false` 不能解释为服务端已验证。`auth logout` 只删除本地凭证，不清除环境变量或撤销中心授权。
   首次使用先查本机状态，`configured=true` 就复用，不要求用户重新提供密钥；凭证库不可用不是“尚未配置”。

## 输出与错误

脚本和 Agent 使用 `--json`。成功 JSON 写 stdout，错误 JSON 写 stderr。判断 `ok` 和进程退出码，不依赖文案。

- 0 成功；2 参数错误；3 配置/认证/授权问题；4 网络或提交结果未知；5 内部错误/响应不兼容；7 本地等待超时；130 中断；其余业务错误为 1。
- `outcome_unknown` 不等于生成失败。先核对服务端记录，不自动重提可能扣费的请求。
- 能力接入后，提交成功只表示任务已受理，检查 `status` 才能确认生成完成。保留提交结果的 `ref`。
- 等待超时和 Ctrl+C 不会取消服务端任务；后续使用同一环境和 `ref` 继续查询。不得猜测取消接口。
- 各系统自己限流；CLI 等待遵守系统返回的退避时间。不要改换系统、模型或密钥来绕过限制。
- 结果下载失败不改变生成成功状态；重新下载会先获取新链接，已有文件默认不覆盖。

## Skills

`lingtu skills list --json` 列出当前版本携带的 Skills。`lingtu skills export --directory <新目录>` 仅导出文件；根据用户选择安装到对应 Agent 的 Skill 目录，不自动覆盖已有 Skills。


## 卸载

用户只询问卸载方法时提供命令，不直接卸载。用户明确要求卸载时，先检查 `schema uninstall --json`，用 `uninstall --dry-run --json` 展示当前安装的具体路径，按已授权范围执行 `uninstall --yes --json`。用户也要求卸载宿主 Skill 时才带 `--agent codex|workbuddy|claude` 或明确的 `--skills-directory`；默认保留 Skill。Skill 会移出宿主并备份，凭据、配置、本地任务和远端产品资料都保留。不要推断需要 purge 或删除其他安装。JSON 模式未带 --yes 只返回计划，不能称为卸载成功。旧版没有命令时说明兼容限制，不猜新命令可用。

灵途 AI 使用独立的 https://api.ailingtu.com 与 x-api-key，密钥在 https://ailingtu.com/api-keys 管理，login --system lingtuai 可保存到凭证库。该来源不支持 auth login 网页授权；支持 login --system lingtuai 隐藏导入并验证，以及 auth status --system lingtuai --verify 只读验证，不使用账号中心共享算力授权替代其认证或账务。

## 遇到问题与反馈

遇到安装、登录、接口调用或任务执行问题时，向用户说明具体错误、当前任务状态和可行的下一步；仍阻塞使用或需要人工排查时，提示：**遇到问题请联系开发者：yh8000m**。

反馈可附操作步骤、CLI 版本、错误码和脱敏后的错误信息；不要提供 API Key、授权领取令牌、完整授权链接或其他凭据。提交结果未知或本地等待超时时，保留原任务引用并先查询状态，不为排障重复提交可能扣费或发布的请求。
