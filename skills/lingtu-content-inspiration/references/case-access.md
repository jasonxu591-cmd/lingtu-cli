# 案例链接读取与登录恢复

收到灵途案例链接或读取返回 401 / AUTH_REQUIRED 时使用本流程。认证失败只表示当前请求没有通过认证，不能当作案例不存在、链接失效或缺少原图；不要据此让用户重传完整截图和正文。

## 使用本机 CLI 读取原案例

1. 识别链接中的原案例 ID：`/api/agent/cases/<id>?format=markdown`、`/cases/<id>` 和旧 `/cases/<id>/markdown` 都指向同一案例。保留原 origin、环境与案例 ID，不另搜替代案例。
2. 按 SKILL.md 的首次使用流程检查/准备 CLI，要求 `auth login` 命令。复用返回的绝对路径，接下来示例 `lingtu` 均指该路径。本机 PATH 没有 lingtu 不等于没有安装。
3. 运行 `lingtu auth status --system create --json`。configured=true 时继续 `lingtu auth status --system create --verify --json`；verify 成功则直接读取案例。configured 只是本地有凭据，verified=false 不是已失效。浏览器已登录也不等于 CLI 已授权。
4. 未配置或 verify 明确返回认证失效时，由 Agent 执行 `lingtu auth login --system create`，向用户展示真实返回的授权链接与确认码，请其在网页确认。用普通输出启动命令，后台继续等待；及时读取并展示 stderr 中的授权链接，不等命令完成才显示。授权仍在等待时保留同一进程，不重复发起登录，也不编造固定授权 URL。没有自动打开浏览器的能力时可加 --no-browser 并展示同一链接。
5. 网页确认后 CLI 自动安全保存凭据。运行 `auth status --verify` 确认后，继续读取原案例，不要求用户重新发任务、粘贴 Key 或补传截图：

```sh
lingtu inspiration cases get <原案例ID> --format markdown --json
```

Markdown 在 `data.content`，操作标识在 `data.operation_id`。同次读取需重试时保留原操作标识并用 --operation-id；成功读取后不再为同一拆解重复请求 JSON。缺少 CLI/Skill 时按主入口准备，不复制系统凭证库内容到 curl。普通运营流程默认使用 CLI，它会在内部附带凭据；不要先做匿名 fetch/curl，再因 AUTH_REQUIRED 放弃。

仅高级用户已经通过安全环境提供本次对应 origin 的 Key 时，可直接用已公开 Bearer 接口；不要为了直读从凭证库导出 Key、读取其他项目 .env 或收集聊天中的密钥。非生产显式配置 origin，所有命令带同一 --env，不能借用生产凭据。

## 遇到实际障碍

- 网络错误、503 或凭证库错误不是“未登录”，先说明并处理实际障碍，不反复登录或重装。环境变量覆盖的旧凭据失效时按 CLI 的具体提示处理，不声称网页登录可自动覆盖。
- 用户拒绝网页授权、宿主确实无法运行 CLI/可信安装，或认证成功后原案例确实 404/资料不全，才说明具体原因并让用户选择截图/正文或另一个参考链接。不能在还未检查本机 CLI、还未尝试登录时直接采用这个退路。
- 等待用户网页授权时，可先实际分析已收到的商品图并记录颜色和不可变特征。授权完成后沿用本次素材，继续读取案例和策划。只有用户明确要求时才按 [商品图档案指南](product-materials.md#保存为产品档案) 存档。没有看到案例前不编造版式、文案，也不承诺已经能完成逐页生成。

对用户通常只需：“这个案例需要先授权读取。我已打开登录授权，确认后会自动继续；卫衣素材不用重传。”只有已经真实发起授权、取得链接时才能这样报告。
