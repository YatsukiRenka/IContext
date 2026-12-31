[English](Architecture-and-Protocol) · **简体中文**

# 架构与协议

## 运行拓扑

~~~mermaid
flowchart LR
  Client[Windows Client]
  LAN[局域网 TCP 27200\nTLS 1.3 双向认证]
  Discovery[UDP 发现 27201]
  Relay[frp STCP 中继]
  Visitor[Client visitor\n127.0.0.1:27210]
  Server[IContext Server 网关]
  Milvus[Milvus\n127.0.0.1:19530]
  TEI[TEI / 嵌入\n127.0.0.1:8081]
  Prom[Prometheus\n127.0.0.1:9090]
  Grafana[可选 Grafana\n127.0.0.1:3000]
  Client --> Discovery
  Discovery --> Server
  Client --> LAN --> Server
  Client --> Visitor --> Relay --> Server
  Server --> Milvus
  Server --> TEI
  Server --> Prom
  Prom --> Grafana
~~~

Client 会并行尝试配置的手动 LAN 地址与自动发现地址。LAN 选择预算为 500 ms；发现探测预算为 100 ms，为 TLS 留出完成时间。LAN 选择失败时，现有会话仍可继续使用；否则 Client 在 1 秒 relay 预算内拨号中继。路径管理器每 30 秒重新评估连接，路径变化后排空旧会话。

## 局域网发现

发现协议使用小型 UDP 请求和响应，不使用 JSON：

- 请求：ICONTEXT-DISCOVER v1 加服务器 ID。
- 响应：ICONTEXT-HERE v1 加服务器 ID 和网关端口。

协议 token 使用 ASCII，实现拒绝大于 128 字节的数据包。默认发现端口是 UDP 27201。广播被网络阻止时，仍可使用手动地址。

## 双向 TLS 网关

Server 为 TCP 27200 创建 TLS 监听器。Server 根据注册表检查客户端证书，Client 根据配置的 CA 验证 Server。隧道要求明确的 CA 根证书，并拒绝不安全 TLS 设置。连接仅使用 TLS 1.3。

TLS 握手后，连接使用启用 keepalive 的 yamux 多路复用。由 Client 打开流；Server 不接受反向的客户端到服务端流。握手和流头超时均为 10 秒，后端目标拨号超时为 3 秒。

## 网关流头

每个 yamux 流依次包含：

1. 1 字节目标名称长度。
2. ASCII 目标名称字节。
3. 网关返回的 1 字节状态。

这是二进制 framing 规则，不是 JSON 封装。目标名称长度为 1–255 个 ASCII 字节。网关把名称映射到 Milvus、Embedding、Prometheus、update 等 TCP 目标。未知目标和后端拨号失败分别返回明确状态。

## Embedding 路由

EmbeddingConfig 的 base_url 为空时，Client 通过隧道暴露本地 TEI，并使用 OPENAI_BASE_URL=`http://127.0.0.1:<embedPort>/v1`。显式 http:// 或 https:// base_url 会直接传给 OpenAI 兼容服务或 Ollama，因此可以关闭本地 embed 监听器。

## 路径升级与排空

更好的路径替换活动 relay 路径时，管理器会保留旧会话，让正在执行的工作完成。旧 relay 流空闲 5 秒后排空，随后关闭旧会话，避免 LAN 升级时截断正在进行的索引请求。

## 桌面壳与资源生命周期

- 使用 `-minimized` 启动时进程驻留系统托盘且不启动 WebView2；关闭窗口会立即隐藏，并在托盘空闲 15 秒后回收 WebView2。
- 最小化更新后健康检查仅使用临时隐藏窗口（`/?probe=1`），在确认就绪后立即回收。
- 隐藏时暂停轮询、耗时计时、数字递增过渡与 CSS 动画；非活动页面停止轮询仪表板和本机代码库接口；图表几何计算使用记忆化缓存。
- `app/third_party/wails-v3` 内置带 `app/third_party/patches/` 生命周期补丁的 Wails v3.1.0，用于显式释放 COM/GDI 资源并将 WebView2 初始化失败设为非致命错误。
- 后端稳态运行采用批量持久化客户端 `LastSeen`，授权读取无需等待磁盘写入完成、单客户端原子流量统计、健康检查与 Prometheus 连接池复用、单次轻量代码库清点查询，以及事件驱动的中继与端口检查。

## 更新通道

网关通过同一认证隧道提供 update 目标。Client 请求 manifest，比较 build ID；只有 manifest 更新时才下载新的客户端包，并在替换前执行校验和更新保护。失败更新会被记录，用于回滚和诊断。
