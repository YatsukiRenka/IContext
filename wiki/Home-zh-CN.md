[English](Home) · **简体中文**

# IContext

IContext 将 Windows 桌面客户端连接到本地或远程 IContext Server。客户端优先使用快速、私密的局域网路径；无法直连时，自动切换到经过认证的 frp STCP 中继。

仓库：https://github.com/YatsukiRenka/IContext

## 提供的功能

- 基于双向 TLS 的局域网优先连接，使用 UDP 27201 自动发现。
- TCP 27200 认证网关。
- frp STCP 备用路径，客户端 visitor 监听 127.0.0.1:27210。
- 本地 Milvus、TEI 向量嵌入、Prometheus，以及可选 Grafana。
- 可视化多文件夹索引、自动修复、MCP 注册，以及带健康检查和回滚的客户端更新。
- English 与简体中文界面，支持 system / en / zh-CN 语言选择，以及 Light/Dark/System 主题。
- Windows DPAPI 保护密钥，支持无窗口 headless 模式。

## 从这里开始

- [[快速开始|Quick-Start-zh-CN]]：启动 Docker 服务、配对客户端、建立代码索引。
- [[AI 辅助部署|AI-Assisted-Deployment-zh-CN]]：供 AI 编程代理复制使用的部署提示词。
- [[架构与协议|Architecture-and-Protocol-zh-CN]]：连接路径与网关流协议。
- [[使用 frp 远程中继|Remote-Relay-with-frp-zh-CN]]：可选的自托管中继。
- [[配置参考|Configuration-Reference-zh-CN]]：端口、设置与嵌入配置。
- [[安全与隐私|Security-and-Privacy-zh-CN]]：信任边界与密钥处理。
- [[故障排除|Troubleshooting-zh-CN]]：Docker、网络、配对与索引问题。
- [[开发与构建|Development-and-Building-zh-CN]]：源码构建与检查。

## 默认本地端点

| 组件 | 端点 |
| --- | --- |
| 网关 | TCP 27200 |
| 服务发现 | UDP 27201 |
| Milvus | 127.0.0.1:19530 |
| Embedding / TEI | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000（可选） |
| 客户端 frp visitor | 127.0.0.1:27210 |

## 许可证

Copyright © 2026 Yatsuki Renka

本项目采用 GNU Affero General Public License v3.0 only（AGPL-3.0-only）。
