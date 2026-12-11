[English](deployment.md) · **简体中文** · [README](../README.zh-CN.md)

# 部署

本文介绍 Docker 服务栈、首次启动、嵌入方案、Windows 配对和可选中继。桌面版 Server 与 Client 面向 Windows；Docker 服务运行在 Docker 支持的主机上。

## 环境要求

- 已安装 Docker，并可使用 docker compose 命令。
- 默认 TEI 镜像需要受支持的 NVIDIA GPU 和 Docker GPU runtime；也可使用 CPU 覆盖文件。
- 可访问容器镜像下载源；首次使用时还需下载配置的 TEI 模型。
- IContext 桌面版 Server 与 Client 运行于 Windows。
- 只有在无法局域网直连且需要中继时才需要可访问的 frps 主机。

## 选择嵌入路径

| 路径 | 服务 | 适用情况 |
| --- | --- | --- |
| GPU TEI | Milvus、TEI、exporter、Prometheus | 主机具有受支持的 NVIDIA Docker runtime。 |
| CPU TEI | Milvus、CPU TEI、exporter、Prometheus | 没有受支持的 NVIDIA runtime，或用户选择 CPU。 |
| 外部 API 或 Ollama | Milvus、exporter、Prometheus | 使用 OpenAI 兼容端点或 Ollama 提供嵌入；不需要本地 TEI。 |

默认 GPU 镜像为 ghcr.io/huggingface/text-embeddings-inference:89-1.10。根据 GPU 选择 .env 中兼容的 TEI 镜像标签：turing-1.10、86-1.10、89-1.10 或 hopper-1.10。CPU 镜像单独通过 TEI_CPU_IMAGE 配置。

## 一条命令启动

在仓库根目录运行。Windows：

~~~powershell
.\setup.ps1
~~~

可用开关：

~~~powershell
.\setup.ps1 -Cpu
.\setup.ps1 -ExternalEmbed
.\setup.ps1 -WithGrafana
.\setup.ps1 -NoStart
~~~

Linux 或 macOS 运行 ./setup.sh；支持 --cpu、--external-embed、--with-grafana 和 --no-start。

脚本会检查 Docker 和 Compose，需要时从 .env.example 创建 .env，生成高强度随机 Milvus 密码，除非使用 -NoStart / --no-start，否则启动所选服务并等待 Milvus 健康检查。选择 Grafana 时，脚本也会生成 GRAFANA_ADMIN_PASSWORD。不要提交 .env，也不要将其内容放进诊断信息。

## 手动 Compose 命令

启动默认 GPU 服务栈：

~~~bash
docker compose up -d
~~~

使用 CPU TEI：

~~~bash
docker compose -f docker-compose.yml -f docker-compose.cpu.yml up -d
~~~

使用外部嵌入端点并跳过本地 TEI：

~~~bash
docker compose up -d milvus exporter prometheus
~~~

启用 Grafana：

~~~bash
docker compose --profile grafana up -d
~~~

使用 docker compose ps 查看服务状态。Compose 配置会展开环境变量；验证时应抑制其输出，避免凭据进入终端记录或共享报告。Docker 发布的服务端口默认绑定到 loopback。

## 环境变量

需要时，setup.ps1 和 setup.sh 会从 .env.example 创建 .env。模板包含以下变量：

| 变量 | 默认值或行为 |
| --- | --- |
| MILVUS_USER | root |
| MILVUS_PASSWORD | 由 setup 脚本生成。全新实例首次启动时，初始 Milvus 密码 root:Milvus 会通过 /v2/vectordb/users/update_password 轮换为该值。 |
| TEI_IMAGE | ghcr.io/huggingface/text-embeddings-inference:89-1.10 |
| TEI_CPU_IMAGE | ghcr.io/huggingface/text-embeddings-inference:cpu-1.8 |
| TEI_MODEL_ID | papr-ai/papr-embed-code-1-0.6b |
| TEI_MAX_BATCH_SIZE | 128 |
| GRAFANA_ADMIN_PASSWORD | 可选；使用 grafana profile 时由 setup 生成。 |

TEI 会把配置模型下载到 tei-cache 卷。不要让凭据进入 shell 记录或日志。复用的 Milvus 数据卷可能已有其他凭据，不要假设它仍使用全新实例的初始值。

## 本地端点与端口

| 组件 | 地址 |
| --- | --- |
| 网关 | TCP 27200 |
| 服务发现 | UDP 27201 |
| Milvus | 127.0.0.1:19530 |
| Embedding / TEI | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000（可选） |
| Client frp visitor | 127.0.0.1:27210（配置 relay 时） |

只有本地 TEI 路径使用 127.0.0.1:8081。Prometheus 和 Grafana 不是应用运行的必需项；配置 Prometheus 后，桌面仪表板可直接使用它。

## 配置 Client 与嵌入

在 Server 中添加 Client 并导出配对文件。通过可信渠道传输，再在 Windows Client 中导入。配对文件含客户端凭据和传输密钥；应安全保管，若文件泄露则撤销或替换客户端。

Server 和 Client 设置中都提供 EmbeddingConfig，字段包括 provider、api_key、可选 base_url、model、batch_size、custom_extensions 和 mcp_package。保存 API key 时使用 Windows DPAPI 保护。

默认设置如下：

| 字段 | 默认值 |
| --- | --- |
| provider | OpenAI |
| api_key | local-tei（本地 TEI 标记；保存值会受到保护） |
| base_url | 空值；路由到本地 TEI |
| model | papr-embed-code-1-0.6b |
| batch_size | 64 |
| custom_extensions | .mjs,.cjs,.mts,.cts |
| mcp_package | @zilliz/claude-context-mcp@0.1.16 |

- base_url 为空时，通过隧道把 http://127.0.0.1:<embedPort>/v1 路由到本地 TEI。
- 设置显式 http:// 或 https:// base_url 时，直接连接 OpenAI 兼容 API 或 Ollama；此路径不需要本地 embed 监听器。

选择提供方和模型后，添加代码文件夹并运行索引，检查健康状态，再把配置的 MCP package 注册到代码客户端。

## 可选远程中继

设置 relay.enabled: false 时可在局域网内配对，不需要 VPS。Client 无法直连 Server 时，可使用单独可访问的 frps 主机，并以 deploy/frp/frps.toml.example 为模板配置。使用高强度 frp token 和 STCP secret，只允许预期网络访问 frps bind 端口，并通过 Server 配对流程分发设置。不要提交包含实际凭据的 relay 配置。

连接路径见[架构](architecture.zh-CN.md)，凭据与网络边界见[安全](security.zh-CN.md)。
