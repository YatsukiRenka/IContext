[English](AI-Assisted-Deployment) · **简体中文**

# AI 辅助部署

克隆仓库后，把下面的提示词粘贴给 Claude Code、Codex、Cursor 或其他编程代理。代理应在仓库内执行命令，说明选择，并在输出凭据前停止。

~~~text
你正在从这个克隆的仓库部署 IContext。

目标：
1. 检查主机，但不要读取或打印密钥。只使用 .env.example 作为配置模板。绝不回显密钥值。
2. 检查 Docker 和 docker compose。在 Windows 上使用 nvidia-smi 与 Docker GPU 冒烟检查检测 NVIDIA 支持。根据结果选择默认 TEI GPU 栈、docker-compose.cpu.yml，或外部 OpenAI 兼容嵌入端点。
3. Windows 运行 setup.ps1，Linux/macOS 运行 setup.sh。按需使用 CPU、外部嵌入、Grafana、no-start 选项。让 setup 在未提交的 .env 中生成高强度 MILVUS_PASSWORD 与 GRAFANA_ADMIN_PASSWORD。
4. 启动统一 Docker 服务栈。等待 Milvus、启用时的 TEI、exporter、Prometheus 健康。确认默认发布端口只绑定回环地址。报告服务名称和健康状态，但不要报告凭据。
5. 需要远程访问时，检查 deploy/frp/frps.toml.example，配置带强 token 的自托管 frps 端点。不要把 STCP 密钥写入日志。LAN-only 部署则禁用 relay，不需要 frps。
6. 构建或运行 IContext Server 和 Client。确认网关 TCP 27200、发现 UDP 27201，以及 Milvus 19530、Embedding 8081、Prometheus 9090、可选 Grafana 3000、客户端 frp visitor 27210。
7. 在 Server 创建客户端配对文件。通过可信渠道传输并在 Client 导入。确认 LAN 发现或手动 LAN 地址可用；仅在配置 relay 时确认中继备用路径。
8. 配置 EmbeddingConfig。base_url 为空时，必须使用隧道中的本地 TEI URL `http://127.0.0.1:<embedPort>/v1`。显式 http:// 或 https:// base_url 必须直接传给 OpenAI 兼容 API 或 Ollama，不需要本地 embed 隧道监听器。
9. 添加测试文件夹并索引，检查健康和修复状态，注册 MCP 包。不要把源文件上传到无关服务。
10. 执行最终检查：docker compose config --quiet、CPU compose 配置、应用测试、客户端到服务端的索引冒烟测试。总结命令、健康结果、选定的嵌入路径和未解决问题。

安全要求：
- 除非用户明确提供脱敏 fixture，否则不要读取真实 `.env` 文件、私钥、配对文件或包含凭据的日志。
- 不要提交 .env、凭据、证书或生成数据。
- 不要在输出中暴露 token、密码、API key 或私有路径。
~~~

该提示词把环境选择交给实际硬件和配置，不假设必须有 relay VPS；LAN-only 部署完全有效。
