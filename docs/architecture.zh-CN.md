[English](architecture.md) · **简体中文** · [README](../README.zh-CN.md)

# 架构与协议

IContext 由 Windows 桌面版 Client 和 Server 组成，使用局域网优先的认证网关。运行在 Docker 主机上的向量存储和嵌入服务默认只绑定 loopback；Client 通过 Server 隧道访问已配置的目标。

## 运行拓扑

~~~mermaid
flowchart LR
  C[Windows Client] -->|UDP 发现 27201| D[IContext Server discovery]
  C -->|TCP 27200，TLS 1.3 双向认证，yamux| G[IContext Server gateway]
  C -->|本地 visitor 127.0.0.1:27210| V[frp STCP visitor]
  V --> R[可选 frps 中继]
  R --> G
  G --> M[Milvus 127.0.0.1:19530]
  G --> E[TEI 127.0.0.1:8081]
  G --> P[Prometheus 127.0.0.1:9090]
  P --> F[可选 Grafana 127.0.0.1:3000]
~~~

局域网路径不需要中继。Client 可通过 UDP 发现局域网中的 Server，也可使用配置好的手动地址。启用 relay 时，Client 使用 frp STCP visitor 作为备用路径。

## 连接与信任

网关监听 TCP 27200，并接受经过 TLS 1.3 双向认证的连接。Server 根据注册信息校验 Client 证书；Client 使用配对时取得的证书颁发机构校验 Server。连接使用 yamux，在单个认证会话上传输并行服务流。

服务发现使用 UDP 27201。发现只用于定位可达的 Server；之后建立网关会话仍须通过 TLS 证书校验。LAN-only 配对可设置 relay.enabled: false，因此不需要 frps 主机。

## 网关流帧格式

每个 yamux 流以二进制头开始，随后由网关返回一个状态字节：

1. 1 字节表示目标名称长度。
2. 接下来相应长度的 ASCII 字节表示目标名称，不使用 JSON。
3. Server 返回 1 字节状态码：0 表示成功，1 表示目标未知，2 表示后端拨号失败。

目标名称指向已配置的 TCP 服务，例如 Milvus、embedding、Prometheus 或 update。网关只转发已知目标。Docker 发布的服务端口默认绑定 loopback；隧道目标通过经过认证的网关访问。

## 中继路径与升级

可选中继使用 frp STCP。Server 通过 STCP proxy 发布网关，Client 在 127.0.0.1:27210 运行对应 visitor。frp token 用于认证 frp 控制连接；proxy 和 visitor 必须使用相同 STCP secret。relay 设置通过 Client 配对流程传递。

连接从 relay 改善为 LAN 后，路径管理器会在 5 秒空闲后排空旧 relay 流，让正在执行的工作完成，再关闭旧路径。禁用 relay 时，Client 使用发现或手动配置的局域网地址。

## 嵌入路径

Server 和 Client 都有 EmbeddingConfig，字段包括 provider、DPAPI 保护的 api_key、可选 base_url、model、batch_size、custom_extensions 和 mcp_package。

- base_url 为空时，嵌入请求通过 IContext 隧道路由到本地 TEI，地址为 http://127.0.0.1:<embedPort>/v1。
- 显式设置 http:// 或 https:// base_url 时，直接连接 OpenAI 兼容 API 或 Ollama；此模式不需要本地 embed 监听器。

所选路径决定嵌入输入在哪里处理。使用外部端点前，请阅读[安全](security.zh-CN.md)。

桌面 GUI 支持 English 与简体中文。语言选择器提供 Follow system、English 和简体中文；外观选择器提供 Light、Dark 和 System。

## 桌面壳与资源生命周期

- **按需创建 WebView2 窗口**：使用 `-minimized` 启动时进程驻留系统托盘且不启动 WebView2。关闭窗口会立即隐藏，并在托盘空闲 15 秒后回收 WebView2 资源。
- **隐藏式更新后探针**：最小化状态下的更新后健康检查仅打开临时隐藏验证窗口（`/?probe=1`），在前端确认就绪后立即回收。
- **可见性与页面感知界面**：窗口隐藏时暂停轮询、耗时计时、数字递增过渡与 CSS 动画，非活动页面停止轮询仪表板和本机代码库接口，并缓存图表几何计算结果。
- **内置 Wails 运行时**：`app/third_party/wails-v3` 提供带本地生命周期补丁（位于 `app/third_party/patches/`）的 Wails v3.1.0 运行时，用于显式释放 COM/GDI 资源并将 WebView2 初始化失败设为非致命错误，避免界面启动失败中断后台服务。
- **后端稳态效率**：客户端 `LastSeen` 采用批量持久化，授权读取无需等待磁盘写入完成，单客户端流量统计使用原子计数器，健康检查与 Prometheus 查询复用连接池，代码库清点使用单次轻量查询，中继与端口检查改为事件驱动并带冷却期。

## 本地服务端点

| 服务 | 默认端点 |
| --- | --- |
| 网关 | TCP 27200 |
| 服务发现 | UDP 27201 |
| Milvus | 127.0.0.1:19530 |
| TEI 嵌入 | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000，可选 |
| Client frp visitor | 127.0.0.1:27210，启用 relay 时 |

启动说明见[部署](deployment.zh-CN.md)。
