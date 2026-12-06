# 按任务来源认证

## 图片及视频生成：灵途创作

默认 origin 为 https://create.ailingtu.cn，系统标识 create。使用 auth status --system create --json 检查，已有登录可 --verify；缺登录时由 Agent 执行 login --system create，展示真实链接与确认码，网页确认后安全保存凭据。不索取或回显 Key。高级自动化使用 LINGTU_CLI_KEY；非生产 LINGTU_<ENV>_CREATE_API_KEY。不支持旧 idea 标识。

灵途创作登录和应用算力使用分别授权；缺权限时在授权页开通，不逐次确认预算。workspace current 核对已选工作区；仅一个可用工作区自动选择，多个让用户按名称选择。已有任务按 ref 原工作区恢复，不因切换而重建。素材上传可能公开，先明确素材用途，不上传明确私密图片。
