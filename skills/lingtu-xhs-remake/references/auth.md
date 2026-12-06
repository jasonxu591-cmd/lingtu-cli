# 灵途创作认证与工作区

生产 origin 为 https://create.ailingtu.cn；CLI 系统标识为 create。

```sh
lingtu auth status --system create --json
lingtu login --system create
lingtu auth status --system create --verify --json
lingtu workspace list --json
lingtu workspace current --json
lingtu workspace use '<用户选定的ID>' --json
```

复用已有有效登录，不索取或回显 Key。登录经账号中心设备授权；应用访问与算力扣费权限分别授权。缺少生成权限时在授权页开通灵途创作算力使用并设置限额；登录本身不代表允许扣费。多个工作区不代猜。CLI 提交前只读预览归属和费用；用户限制须遵守。

高级自动化可用 LINGTU_CLI_KEY；非生产为 LINGTU_<ENV>_CREATE_API_KEY。系统凭证库按环境、系统、origin 隔离，凭据不跨 origin 复制。其他环境显式设置 origin 并使用同一 --env；不加载别的项目 .env 或凭据。仅支持 create，不读取旧标识的配置、凭据或环境变量，不恢复旧标识任务引用。
