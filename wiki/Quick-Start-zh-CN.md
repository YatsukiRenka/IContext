[English](Quick-Start) · **简体中文**

# 快速开始

## 环境要求

- Windows，用于桌面版 Server 和 Client。
- Docker Desktop 与 docker compose。
- 默认 TEI 镜像需要 NVIDIA Container Toolkit 和受支持的 GPU；也可使用 CPU 覆盖文件。
- 只有需要远程中继时才需要独立的 frps 主机；LAN-only 配对不需要 VPS。

## 1. 启动本地服务栈

在仓库根目录执行：

~~~powershell
./setup.ps1
~~~

常用选项：

~~~powershell
./setup.ps1 -Cpu
./setup.ps1 -ExternalEmbed
./setup.ps1 -WithGrafana
./setup.ps1 -NoStart
~~~

Linux 和 macOS 使用 ./setup.sh，并使用脚本文档中的长选项，例如 --cpu、--external-embed、--with-grafana。

脚本会检查 Docker，在需要时从脱敏模板创建 .env，生成高强度密码，启动统一服务栈，等待 Milvus 健康检查，并打印后续端点。不要提交 .env。

不使用本地 TEI 时，只启动外部嵌入路径需要的服务：

~~~bash
docker compose up -d milvus exporter prometheus
~~~

## 2. 启动 IContext Server

启动 Server，并保持局域网访问开启。网关监听 TCP 27200，服务发现监听 UDP 27201。默认本地服务为 Milvus 127.0.0.1:19530、TEI 127.0.0.1:8081、Prometheus 127.0.0.1:9090，以及可选 Grafana 127.0.0.1:3000。

## 3. 配对 Windows Client

在 Server 中添加客户端并导出 .icontext-pair 文件。通过可信渠道把文件交给 Client，再导入。文件包含客户端凭据和传输密钥，属于敏感材料；使用后应删除或撤销。

支持 LAN-only 配对。Server 禁用 relay 时，导出的文件记录 relay.enabled: false，relay 字段为空。Client 随后使用手动地址或 UDP 发现，不需要 frps。

## 4. 建立代码索引

打开 Client，确认连接路径，添加一个或多个文件夹并开始索引。Client 显示进度、健康状态、不完整索引和自动修复状态。custom_extensions 默认包含 .mjs,.cjs,.mts,.cts。

## 5. 配置嵌入与 MCP

Server 和 Client 设置都提供 EmbeddingConfig：

| 字段 | 默认值 |
| --- | --- |
| provider | OpenAI |
| api_key | local-tei（受保护存储） |
| model | papr-embed-code-1-0.6b |
| batch_size | 64 |
| custom_extensions | .mjs,.cjs,.mts,.cts |
| mcp_package | @zilliz/claude-context-mcp@0.1.16 |
| base_url | 空值，使用隧道中的本地 TEI |

base_url 为空时，Client 通过 IContext 隧道发送 OPENAI_BASE_URL=`http://127.0.0.1:<embedPort>/v1`。设置显式 http:// 或 https:// base_url 后，可直接使用 OpenAI 兼容 API 或 Ollama；该值直接传递，不需要本地 embed 隧道监听器。

索引完成后注册 MCP，再把生成的本地 MCP 配置交给代码客户端。

## 6. 可选 Grafana

~~~bash
docker compose --profile grafana up -d
~~~

Grafana 可选；桌面仪表板直接使用 Prometheus。
