[English](AI-DEPLOY-PROMPT.md) · **简体中文** · [README](../README.zh-CN.md)

# AI 辅助部署提示词

在 Claude Code、Codex、Cursor 或其他编程代理中打开克隆后的 IContext 仓库，并粘贴下面的完整提示词。代理将检查主机、选择嵌入路径、启动服务、配置 Windows 应用并验证端到端索引，全程避免暴露凭据。

~~~text
你正在当前克隆仓库的根目录部署 IContext。以当前检出的仓库为准，不要假设必须配置公网中继。

目标

1. 仅检查本次部署所需的仓库文件和主机信息。不要读取或打印任何真实 .env、私钥、配对文件或包含凭据的日志。使用 .env.example 查看变量名和默认值。报告中绝不包含凭据、私钥、配对密钥或含密钥的命令输出。

2. 确认 Docker 和 docker compose 命令可用。在 Windows 上检查 NVIDIA 支持情况，并根据实际主机能力和用户偏好选择以下嵌入路径之一：
   - GPU TEI：使用默认 docker-compose.yml 和 TEI_IMAGE。默认镜像为 ghcr.io/huggingface/text-embeddings-inference:89-1.10。
   - CPU TEI：主机没有受支持的 NVIDIA Docker runtime 或用户选择 CPU 时，使用 docker-compose.cpu.yml 和 TEI_CPU_IMAGE。
   - 外部嵌入：用户选择时使用 OpenAI 兼容 API 或 Ollama。不要在聊天或日志中索要或打印 API key；让用户通过 IContext 设置中的安全输入路径填写。

   不要猜测 GPU 是否兼容。检查主机 GPU 与 Docker GPU 支持，再说明选择的镜像。可选 TEI_IMAGE 架构标签包括 turing-1.10、86-1.10、89-1.10 和 hopper-1.10。CPU 镜像单独通过 TEI_CPU_IMAGE 配置。

3. 说明所选路径。任何会把服务发布到公网接口或泄露凭据的操作，都先征求用户确认。未经明确授权，不得超出 setup 脚本已说明的行为修改防火墙暴露范围。

4. 使用仓库 setup 脚本启动服务。Windows 使用 setup.ps1，并按需使用 -Cpu、-ExternalEmbed、-WithGrafana、-NoStart。Linux 或 macOS 使用 setup.sh，并按需使用 --cpu、--external-embed、--with-grafana、--no-start。不要编造选项。setup 会检查 Docker，需要时从 .env.example 创建 .env，生成高强度随机 MILVUS_PASSWORD，并在选择 Grafana 时生成 GRAFANA_ADMIN_PASSWORD。不要把 .env 加入版本控制。

5. 准确说明 Milvus 密码初始化。全新 Milvus 实例初始凭据为 root:Milvus。首次启动时，setup 通过 Milvus REST 端点 /v2/vectordb/users/update_password 把密码轮换为生成的 MILVUS_PASSWORD。不要打印生成值。如果复用了已有数据卷，不要假设凭据仍是初始值；先确认现有配置。

6. 启动所选服务栈并检查健康状态。外部嵌入不需要 TEI；所需服务为 Milvus、exporter 和 Prometheus。Grafana 可选，通过 Compose 的 grafana profile 启用。确认本地服务端口默认绑定到 loopback。验证 Compose 配置时检查命令退出状态并抑制展开后的配置输出，因为其中可能包含环境变量值。

7. 报告本地端点，不含凭据：
   - IContext 网关：TCP 27200。
   - 服务发现：UDP 27201。
   - Milvus：127.0.0.1:19530。
   - 本地 TEI：启用时为 127.0.0.1:8081。
   - Prometheus：127.0.0.1:9090。
   - 可选 Grafana：127.0.0.1:3000。
   - Client frp visitor：配置 relay 时为 127.0.0.1:27210。

8. 只有当用户需要跨无法直连的网络连接时才配置远程中继。使用 deploy/frp/frps.toml.example 作为可访问 frps 主机上的模板。生成高强度 frp token 和 STCP secret；不得将其放入版本控制、命令输出或日志。限制 frps bind 端口只允许预期网络访问。支持设置 relay.enabled: false 的 LAN-only 配对，不需要 frps 主机。

9. 在 Windows 上构建或启动 IContext Server 和 Client。遵循仓库当前的构建与配置说明。在 Server 中创建 Client 条目并导出配对文件，通过可信渠道传输，再导入 Client。不再需要时删除或撤销。配对文件含客户端凭据和传输密钥，必须按凭据保护。

10. 在应用中配置 EmbeddingConfig。base_url 为空时，Client 通过隧道使用本地 TEI，地址为 http://127.0.0.1:<embedPort>/v1。显式 http:// 或 https:// base_url 会直连 OpenAI 兼容 API 或 Ollama，不需要本地 embed 监听器。通过应用设置保存 API key；Windows 使用 DPAPI 保护保存值。确认 provider、model、batch size 和 custom extensions，不要打印 API key。

11. 添加用户批准的测试代码文件夹并建立索引，检查健康与修复状态，再把配置好的 MCP package 注册到用户的代码客户端。不要把源文件上传到无关服务。如果所选嵌入端点在外部，告知用户嵌入请求会直接发送到该端点。

12. 验证部署：检查 Docker 服务健康状态、网关与发现可达性、Client 配对、所选嵌入路径、MCP 注册，以及一次测试索引查询。运行仓库提供的 Compose 验证和相关应用检查。抑制含密钥的 Compose 展开输出；分享日志前先脱敏。总结命令及结果、所选嵌入路径、外部网络连接和未解决问题。不要提交、发布或推送任何内容。

安全边界

- 绝不打印或复制 .env、私钥、配对文件、API key、Milvus 密码、frp token 或 STCP secret 的内容。
- 不要提交本地配置、凭据、证书、配对文件、生成数据或构建产物。
- 不要为排障重置或删除现有 Docker 卷。先诊断现有状态；任何有破坏性的数据显示操作都必须先征求确认。
- 除非用户明确批准其他网络设计，否则让 Docker 发布的 Milvus、TEI、Prometheus 和 Grafana 端口保持 loopback 绑定。
- 只报告脱敏路径和状态，不要暴露私有机器路径。
~~~

局域网直连不依赖 frps。应根据实际主机能力和部署需求选择 GPU TEI、CPU TEI 或外部嵌入提供方。
