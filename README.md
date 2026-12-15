# DBX Portainer Plugin

把 Portainer 环境接进 [DBX](https://dbxio.com)：按堆栈或 Kubernetes 命名空间浏览容器、查看健康状态与资源占用、阅读日志，并把数据库容器直接映射成 DBX 连接参数。

DBX 是一个 20 MB 的跨平台数据库客户端，内置 90+ 种数据库驱动、AI 助手、CLI 与 MCP Server。本插件是它的一个第三方扩展。

## 功能

- **环境**：列出 Portainer 的全部 endpoint，含在线状态与类型；Docker 与 Kubernetes 环境自动识别
- **Docker 堆栈视图**：按容器的 `com.docker.compose.project` 标签分组，同时覆盖 Portainer 托管的堆栈与外部部署的 Compose 项目，显示运行数 / 总数与服务数
- **Kubernetes 命名空间视图**：Kubernetes 环境按 namespace 分组，Pod 内容器以 `pod/container` 展示；顶部 namespace 筛选器可快速聚焦单个命名空间
- **K8s 专属日志选项**：支持读取「上一轮容器日志」，便于定位 CrashLoopBackOff / OOMKilled 等重启问题
- **容器视图**：全量容器列表，支持按名称、镜像、服务名过滤，可只看数据库容器
- **状态徽章**：Docker 取自状态行；Kubernetes 由 Pod/容器状态与 Ready 条件推导 `healthy`、`unhealthy`、`starting`、`running` 等
- **数据库识别**：MySQL、MariaDB、Percona、TiDB、PostgreSQL（含 pgvector / Timescale）、Redis / Valkey、MongoDB、Elasticsearch / OpenSearch、ClickHouse、Neo4j、MinIO、SQL Server、Oracle、Kingbase、达梦、Nacos
- **连接参数**：Docker 从端口映射推导 host / port / 类型；Kubernetes 在无 HostPort 时使用 `<service>.<namespace>.svc.cluster.local` 与容器端口
- **日志面板**：自动刷新、自动换行、显示时间戳、获取范围（全部 / 最近 1 小时 / 24 小时 / 7 天）、搜索过滤、行数控制、下载、复制、复制所选行、取消选择；Docker 与 Kubernetes 日志参数自动适配
- **统计**：Docker 来自 container stats；Kubernetes 来自 metrics API，并结合 resource limits 计算百分比
- **检查**：镜像、状态、重启策略 / 次数、启动与结束时间、端口映射、挂载、网络、环境变量名；Kubernetes 额外显示 namespace、Pod、容器与节点
- **日志解码**：正确处理 Docker 的多路复用帧；Kubernetes 日志按纯文本原样读取
- **AI / MCP**：向 DBX 内置 AI 与外部 `dbx` MCP 服务器提供 23 个只读工具，按 7 个工具集分组，并由 DBX 统一管理授权与连接绑定

## 截图

容器视图（含健康徽章与端口映射）：

![容器视图](docs/screenshots/01-containers.png)

堆栈视图：

![堆栈视图](docs/screenshots/02-stacks.png)

堆栈内的服务容器：

![堆栈内容器](docs/screenshots/03-stack-containers.png)

日志面板：

![日志面板](docs/screenshots/05-logs.png)

## 只读设计

当前版本对 Portainer 只发起 `GET` 请求。**不包含任何写操作**：没有容器启停、删除、重建，也没有 `exec` 与 `attach`。

这个约束是有意为之：插件通常被指向生产环境，只读能把风险降到最低。如需写操作，请先开 issue 讨论。

## 安装

### 手动安装（当前方式）

1. 下载 Release 中的 `.dbxp` 包
2. 打开 DBX → 插件中心 → 第三方与开发者选项 → 开启「允许安装未签名开发包」
3. 安装该 `.dbxp` 文件

> 未签名包会以当前用户权限运行原生代码。该开关只影响手动安装的包，不会放宽官方商店的签名校验。

### 从官方商店安装

上架流程完成后可从 DBX 官方插件商店直接安装。

## 构建

需要 Node.js 22+ 与 Go 1.22+。

> **多平台**：DBX CLI 对带 Go 后端的插件强制 `--target` 等于构建主机，不能单机交叉打包。
> 五个平台（windows-x64 / darwin-x64 / darwin-arm64 / linux-x64 / linux-arm64）由
> `.github/workflows/plugin-release.yml` 在各自原生 runner 上构建并汇总为一个 Release；
> 打 `v<version>` tag 或到 Actions 手动触发即可。本机打包默认取当前平台。

```bash
npm install --global @dbx-app/plugin-cli@0.1.10
cd dbx-plugin-portainer
dbx-plugin package . --output-dir dist
# 显式指定 target（须与当前构建主机一致，否则 CLI 报错）：
# dbx-plugin package . --target linux-x64 --output-dir dist
```

产物（每个平台各一份）：

```
dist/<plugin-id>-<version>-<target>.dbxp
dist/<plugin-id>-<version>-<target>.artifact.json
```

`@dbx-app/plugin-cli` 自带 DBX 官方 Go SDK，打包时会生成 `go.work` 把 `backend/` 与 SDK 一起纳入 workspace。

### 发布到 DBX 商店

工作流会为每个平台构建产物，然后：

- `scripts/prepare-store-submission.py` 自动发现 `dist/` 下全部平台产物，逐个复校
  sha256/size，生成多 `artifacts` 的 `release-candidates.json` 与多 `targets` 的候选 PR；
- `scripts/github-publish.py` 上传每个平台的 `.dbxp` + `.artifact.json`，再加
  `release-candidates.json`（N 平台共 2N+1 个资产）。

手动重发已有 tag：

```bash
GITHUB_TOKEN=ghp_xxx python scripts/github-publish.py \
  --repo OWNER/REPO --tag v0.2.0 --release-only
```

随后向 `t8y2/dbx-store:main` 提交 `dist/store/candidates/<plugin-id>.json`；
`source` / `homepage` 以实际发布仓库为准（生成脚本会自动写入）。

### 提交前自检

```bash
gofmt -l backend                        # 应无输出
cd backend && go build ./... && go vet ./...
node --check ui/app.js
node tools/verify-manifest.mjs
```

`go build` 需要 `backend/third_party/dbx-plugin-sdk`（仓库内已包含），因此可以离线完成。

## 连接配置

新建连接时选择 **Portainer** 类型，填写：

| 字段 | 说明 |
| --- | --- |
| 协议 | `http` 或 `https`，默认 `http` |
| 主机 | Portainer 的主机名或 IP，不要带协议前缀 |
| 端口 | HTTP 常见 `8000` / `9000`，HTTPS 常见 `9443` |
| API 访问令牌 | 在 Portainer 的「我的账户 → 访问令牌」中创建 |
| 校验 TLS 证书 | 使用自签证书时可关闭，仅建议在可信内网使用 |

Kubernetes 环境以 CCE / k3s / kubeadm 的 Portainer NodePort 为例：若 Service 是 `9000:31772/TCP`、`9443:31970/TCP`，在 DBX 中应填 `31772`（HTTP）或 `31970`（HTTPS），不要填容器端口 `9000`。Ingress 地址是否能用取决于集群里是否真的配置了对应 Host/路径。

令牌保存在 DBX 的 Secret Store 中，不会写入插件配置、日志或事件。

插件同时支持 Portainer 的长期 access token（作为 `X-API-Key` 发送）与 `/api/auth` 签发的会话令牌（作为 `Bearer` 发送），按令牌形态自动选择。工作台启动时会调用宿主的 `host.reopenConnection` 重建 sidecar 会话，因此 DBX 重启、插件重装或同一连接开多个标签页后，日志和详情不会因会话丢失而报错。

## 目录结构

```
manifest.json               插件清单（connection-provider / workbench / mcp / context-menu）
dbx-plugin.toml             打包配置
assets/                     图标
ui/                         沙箱工作台（原生 HTML/CSS/JS，无构建步骤）
backend/main.go             Sidecar 分发、连接生命周期与工作台方法
backend/endpoint_routing.go Docker / Kubernetes endpoint 类型与代理路径路由
backend/logs.go             容器日志读取、过滤、上下文与 UTF-8 安全截断
backend/readonly_resources.go 系统、环境、Docker 与 Kubernetes 只读资源查询
backend/mcptools.go         暴露给 AI 客户端的 MCP 工具定义
backend/mcp/                通用 MCP 支撑包（零依赖，可复用到其他插件）
backend/third_party/        DBX 官方 Go SDK 本地副本（Apache-2.0）
tools/verify-manifest.mjs  清单与包结构校验，CI 使用
docs/screenshots/          界面截图
```

## 工作原理

```
DBX 宿主
  └─ 沙箱 iframe（ui/）          只通过 window.dbxPlugin 通信
       └─ Sidecar（backend/main.go）  JSON-RPC over stdio
            └─ Portainer REST API
                 ├─ /api/endpoints/{id}/docker/...      → Docker 环境
                 └─ /api/endpoints/{id}/kubernetes/...  → Kubernetes 环境
```

前端必须经 Sidecar 出网：Portainer 地址由用户自填，无法预先进入 `host.network` 白名单，且自签证书在浏览器沙箱内无法处理。

Sidecar 暴露的方法：

| 方法 | 用途 |
| --- | --- |
| `connection/test` `connect` `disconnect` | 连接生命周期 |
| `portainer/sessions` | 当前已建立的会话 |
| `portainer/endpoints` | 环境列表 |
| `portainer/containers` | 容器 / Pod 内容器列表（含 stack/namespace / service / health） |
| `portainer/stacks` | Docker 按 Compose 项目、Kubernetes 按 namespace 分组 |
| `portainer/namespaces` | Kubernetes namespace 列表（含容器数 / 运行数 / 健康状态） |
| `portainer/stackContainers` | 单个堆栈或 namespace 的容器 |
| `portainer/inspect` | 容器详情 |
| `portainer/stats` | 单次资源采样 |
| `portainer/logs` | 容器日志（支持 tail / since / range） |
| `mcp/tools` | 按 DBX 插件 MCP 契约列出只读工具 |
| `mcp/call` | 以宿主绑定的连接和 Secret 调用一个工具 |

## MCP 工具（AI 集成）

插件通过 Manifest 的 `mcp` contribution 声明 23 个只读工具，并按 DBX MCP 设置界面的 7 个 toolsets 分组：

| 工具集 | 工具 | 能力与主要参数 |
| --- | --- | --- |
| 环境 | `portainer_system_info` | Portainer 版本、平台、Agent 数量等安全服务器元数据 |
| 环境 | `portainer_list_environments` | 环境列表；支持在线状态与数量限制 |
| 环境 | `portainer_inspect_environment` | 单个环境的路由类型、平台、在线状态、Agent 与白名单快照 |
| 环境 | `portainer_overview` | 单个环境的容器组、运行/异常/数据库容器与引擎分布统计 |
| 堆栈 | `portainer_list_stacks` | 从容器标签或 namespace 聚合出的容器组；支持名称过滤 |
| 堆栈 | `portainer_list_portainer_stacks` | Portainer 托管堆栈；支持环境、名称、类型、状态过滤 |
| 堆栈 | `portainer_inspect_portainer_stack` | 单个托管堆栈的安全元数据；不返回 Compose 内容或密钥字段 |
| 容器 | `portainer_list_containers` | Docker / Kubernetes 容器列表；支持堆栈、状态、名称、镜像、服务和仅数据库过滤 |
| 容器 | `portainer_find_containers` | 按名称查找容器并给出歧义候选 |
| 容器 | `portainer_inspect_container` | 镜像、状态、重启策略、端口、挂载、网络与环境变量名 |
| 日志与统计 | `portainer_container_logs` | tail、range/since、时间戳、previous、stdout/stderr、字面搜索、RE2、忽略大小写、上下文与字节上限 |
| 日志与统计 | `portainer_container_stats` | 单次 CPU、内存、网络、块设备 I/O、PID 与时间戳采样 |
| 数据库 | `portainer_find_databases` | 数据库容器识别与 host / port / 引擎 / DBX 类型推导；支持引擎与运行状态过滤 |
| Docker 资源 | `portainer_docker_info` | Docker 引擎版本、系统、CPU/内存、容器/镜像计数与 Swarm 摘要 |
| Docker 资源 | `portainer_list_images` | 镜像标签、摘要、悬空状态、大小与使用数量；支持名称和悬空过滤 |
| Docker 资源 | `portainer_list_volumes` | 卷名称、驱动、作用域、创建时间、标签键与安全使用摘要 |
| Docker 资源 | `portainer_list_networks` | 网络 ID、名称、驱动、作用域与安全标志 |
| Kubernetes | `portainer_list_kubernetes_namespaces` | namespace 状态、创建时间、标签键；支持名称与 label selector |
| Kubernetes | `portainer_list_kubernetes_nodes` | 节点就绪状态、角色、地址、容量、可分配资源与条件 |
| Kubernetes | `portainer_list_kubernetes_services` | Service 类型、IP、selector、端口与元数据 |
| Kubernetes | `portainer_list_kubernetes_deployments` | Deployment 副本、镜像、策略、暂停状态与 selector 键 |
| Kubernetes | `portainer_list_kubernetes_node_metrics` | 从 metrics API 读取节点 CPU / 内存用量 |
| Kubernetes | `portainer_list_kubernetes_pod_metrics` | 从 metrics API 读取 Pod 与各容器 CPU / 内存用量 |

使用要点：

- 容器参数可传**名称或 ID**；模糊匹配命中多个时会报错并列出候选，不会猜。
- 除必要定位参数外均提供有界默认值；`limit`、时间范围与过滤参数可缩小查询。
- 结果有体积上限，超限会截断并给出缩小范围的提示。
- 所有 23 个工具都声明 `annotations.readOnlyHint: true`，不会调用 Portainer 写接口。
- 工具 schema 不包含密码或 API token；DBX 通过 `mcp/call` 的 `lifecycle` 载荷补齐连接配置与 Secret。
- 每次调用都会按最新 `lifecycle` 重建会话，因此 token 轮换或宿主隧道地址变化可在下一次调用生效。
- 返回字段采用白名单脱敏；不返回 Compose 内容、环境变量值、Webhook、Git 凭据、项目路径、TLS 配置、EdgeKey 或访问策略。

### 在 DBX 中启用

本版本要求 DBX `>=0.6.79`，以覆盖内置 AI 与外部 `dbx` MCP 的插件只读工具契约。

- **内置 AI**：在 DBX「插件中心 → 已安装 → 内置 AI 工具」中显式开启。只有已打开并附加到当前 AI 会话的 Portainer 连接才会提供工具；需要多连接时由 DBX 提供 `dbx_connection` 选择器。
- **外部 MCP**：Manifest 已声明 `external_tools: true`，工具会按 `dbx_<前缀>__<工具名>` 出现在外部 `dbx` MCP 服务器；需在 DBX 全局 MCP 设置中允许对应工具与连接。插件仍声明 `connectionId`，由宿主剥离并注入绑定值。
- **分组与授权**：7 个 toolsets 供 DBX MCP 设置界面分组、启停和配置访问级别；`manifest.json` 为每个工具声明 `access: "read"`。最终可见性与授权以 DBX 宿主设置为准。

### 复用这套接入（给其他插件）

`backend/mcp/` 是刻意写成通用的：它不认识 Portainer，只依赖 Go 标准库。把同样的能力搬到另一个 DBX 插件只需要三步：

1. 复制整个 `backend/mcp/` 目录
2. 新建一个工具文件，用 `mcp.NewRegistry()` 注册工具；处理器可以直接调用插件原有的 sidecar 方法，UI 与 AI 因此共享同一套业务逻辑
3. 在 sidecar 的 `Handle` 中加两个分支：

```go
case "mcp/tools":
    return p.tools.List(), nil
case "mcp/call":
    return mcp.CallAndWrap(p.tools, toStr(values["tool"]), values), nil
```

`mcp` 包提供：`ObjectSchema` / `Prop` / `PropWithDefault` / `PropInteger` / `PropStringRange` / `PropEnumWithDefault` 构造 JSON Schema；`StringValue` / `OptionalString` / `IntValue` / `OptionalInt` / `BoundedInt` / `BoolValue` / `OptionalBool` / `EnumArg` / `RequireString` / `RequireInt` 严格解析参数；`ReadOnlyTool` / `ReadOnlyAnnotations` / `ConnectionID` 处理 annotations 与连接绑定；`JSONResult` / `TextResult` / `ErrorResult` 封装 MCP 结果。
## 已知限制

- 只读：不含控制台（exec）与附加（attach）
- Kubernetes 统计依赖集群 metrics API（通常是 metrics-server）；未安装时容器列表、日志与详情仍可用，但统计接口会返回上游错误
- Kubernetes 数据库连接参数基于 Service DNS / HostPort 推导；若数据库没有 Service、端口与容器端口不一致，需要在连接表单里手动覆盖 host / port
- 一键创建 DBX 连接尚未接入宿主 API，目前提供参数展示与复制
- 单次日志最多返回 512 KiB，超大日志请调小行数或缩小时间范围
- 连接会话保存在 sidecar 进程内，DBX 重启后需要重新连接
- 容器 ID 会随重建变化，请以容器名作为稳定标识

## 许可

[Apache License 2.0](LICENSE)。第三方组件见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
