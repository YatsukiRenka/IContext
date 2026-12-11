[English](Security-and-Privacy) · **简体中文**

# 安全与隐私

IContext 面向 Windows Client 与 Server 之间的私密、认证连接。最终哪些数据离开本机，仍取决于部署选择。

## 信任边界

- 局域网网关连接使用带客户端和服务端证书的 TLS 1.3。
- Server 只接受客户端注册表中登记的客户端证书。
- Client 使用配对 CA 验证 Server 证书；不安全 TLS 设置会被拒绝。
- 本地 Docker 服务默认只发布回环地址。
- frp 中继通过经过认证的 STCP proxy 与 visitor 传输加密网关流量。

## 密钥存储

Server 和 Client 将 relay token、STCP secret key、Milvus password、embedding API key 和私钥作为受保护字段保存。Windows 使用 DPAPI。普通 JSON 字段不写入密钥明文，诊断输出会脱敏。

配对文件不同：它是传输材料，包含客户端密钥、证书、启用 relay 时的中继凭据、Milvus 凭据和嵌入设置。只通过可信渠道传输，短期保存，丢失后撤销或替换客户端。

## 嵌入数据流

EmbeddingConfig 的 base_url 为空时，请求通过 IContext 隧道发送到本地 TEI，地址为 `http://127.0.0.1:<embedPort>/v1`。显式 http:// 或 https:// base_url 会直接向该端点发送嵌入请求，例如 OpenAI 兼容 API 或 Ollama。选择外部端点前，先检查提供方的数据保留与访问政策。

索引只读取 Client 选择的文件夹。只添加适合该部署的目录，并排除凭据、私钥、生成数据和无关个人文件。

## 网络暴露

除非网络设计明确需要，否则保持 Milvus、TEI、Prometheus、Grafana 绑定回环地址。用主机防火墙限制网关 TCP 27200 和发现 UDP 27201。使用 frps 时，只允许预期的 Client 与 Server 网络访问其 bind 端口。

## 更新与二进制文件

Client 更新在替换前执行健康检查、校验和保护。失败更新会保留，用于回滚和诊断。Windows SmartScreen 或杀毒软件可能标记新构建的未签名二进制；放行前确认产物来源和签名策略。

## 许可证

Copyright © 2026 Yatsuki Renka。IContext 采用 AGPL-3.0-only 许可。
