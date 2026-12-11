[English](security.md) · **简体中文** · [README](../README.zh-CN.md)

# 安全与隐私

IContext 使用双向 TLS 保护 Windows Client 与 Server 之间的连接。安全与隐私也取决于操作系统、索引文件夹、嵌入提供方和用户选择的可选中继。

## 连接安全

- 网关使用 TLS 1.3 双向认证。Server 根据注册表检查 Client 证书；Client 使用配对时取得的证书颁发机构校验 Server。
- TLS 握手后，网关流量通过 yamux 多路复用。流目标头由 1 字节长度和 ASCII 目标名称组成，不是 JSON 消息。
- UDP 27201 服务发现用于定位局域网 Server，不取代网关认证。
- frp STCP 中继为可选项。禁用 relay 时可仅使用局域网连接。启用中继时，frp token 和 STCP secret 必须保密，并与 proxy 和 visitor 配置匹配。

## 本地网络暴露

Milvus、TEI、Prometheus 和可选 Grafana 默认发布到 loopback：

| 服务 | 默认绑定地址 |
| --- | --- |
| Milvus | 127.0.0.1:19530 |
| TEI | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000 |

Server 网关使用 TCP 27200，局域网发现使用 UDP 27201。使用主机防火墙将这些端口限制到预期设备和网络。不要把数据库、嵌入或监控端口发布到不可信接口。

## 凭据与配对文件

Docker setup 脚本会生成高强度 MILVUS_PASSWORD，并将其写入本地 .env。全新 Milvus 实例初始凭据为 root:Milvus；setup 首次启动时通过 /v2/vectordb/users/update_password 轮换密码。.env 是凭据存储：通过主机访问控制保护它，不要提交到版本库或放入保护不足的备份；验证 Compose 配置时抑制展开后的输出。

Windows 应用设置使用 DPAPI 保护保存的密钥，包括嵌入 API key。Client 配对文件包含凭据和传输密钥，也可能包含 relay 和 Milvus 设置。只通过可信渠道传输，限制保留时间；文件丢失或泄露时撤销或替换 Client。

分享日志、截图、支持包、命令记录或配置转储前，检查其中是否包含密码、token、API key、私钥、配对数据和私有路径。

## 索引数据与嵌入提供方

只添加适合索引的文件夹，排除凭据、私钥、生成文件和无关个人文件。索引过程会处理所选源文件内容以生成嵌入，并将向量保存到 Milvus。

EmbeddingConfig 的 base_url 为空时，嵌入请求通过经过认证的 IContext 隧道发送到 Server 主机上的本地 TEI。设置显式 http:// 或 https:// base_url 后，请求会直接发往配置的 OpenAI 兼容端点或 Ollama，不经过本地 embed 监听器。根据索引源文件生成的请求可能会向外部提供方披露代码内容。选择外部服务前，请检查其数据保留与访问条款。

## Windows 程序与更新

Windows SmartScreen 或杀毒软件可能标记未签名程序。桌面包内嵌 frp，可能请求 UAC 批准以添加防火墙规则，并支持自更新。运行下载的程序前，请核验其来自预期发布源，并检查发布页提供的校验和或签名。要审计并本地构建，可检查源码并使用 app/scripts/build.ps1。

## 许可证

Copyright © 2026 Yatsuki Renka

This project is licensed under the GNU Affero General Public License v3.0 only (AGPL-3.0-only).
