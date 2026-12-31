[English](troubleshooting.md) · **简体中文** · [README](../README.zh-CN.md)

# 故障排除

先执行范围最小的检查。不要把展开后的 Compose 配置、含凭据的环境变量、私钥、配对文件或未脱敏日志粘贴到 issue。

## Setup 找不到 Docker 或 Compose

确认 Docker 已安装并运行，且当前 shell 可以使用 docker compose 命令。在仓库根目录运行 setup。如果脚本报告服务不健康，先查看对应服务状态和已脱敏日志，再修改应用配置。

## GPU TEI 无法启动

默认 Compose 文件为 TEI 预留 NVIDIA GPU。确认主机 GPU 和 Docker runtime 支持该镜像。为 GPU 架构选择兼容的 TEI_IMAGE 标签，或使用 CPU 覆盖：

~~~powershell
.\setup.ps1 -Cpu
~~~

~~~bash
./setup.sh --cpu
~~~

CPU 服务栈使用 TEI_CPU_IMAGE。若模型仍无法启动，检查配置的模型标识能否下载，以及 TEI 缓存卷是否有足够空间。不要一开始就删除缓存卷。

## 外部嵌入请求失败

使用本地 TEI 时，保持 EmbeddingConfig 的 base_url 为空，并确认 Server 主机上的 embed 服务健康且可通过 127.0.0.1:8081 访问。使用 OpenAI 兼容 API 或 Ollama 时，设置显式 http:// 或 https:// base_url。外部路径直接连接端点，不需要本地 embed 监听器。检查端点连通性、provider、model、batch size 和 API key，不要打印密钥。

选择外部嵌入时，可启动不包含 TEI 的必要 Docker 服务：

~~~bash
docker compose up -d milvus exporter prometheus
~~~

## Milvus 不健康或拒绝凭据

检查 Docker 服务状态和已脱敏的 Milvus 日志。确认 Milvus 可通过 127.0.0.1:19530 访问。全新实例初始凭据为 root:Milvus；首次启动时 setup 会通过 /v2/vectordb/users/update_password，把密码轮换为 .env 中的 MILVUS_PASSWORD。核对时不要显示密码。

复用的数据卷可能保存了此前设置的凭据。不要假设密码仍是初始值，也不要删除数据卷来强制重新初始化。更改认证前，先确认现有凭据和数据归属。

## Prometheus 或 Grafana 不可用

Prometheus 发布在 127.0.0.1:9090。Grafana 是可选服务，发布在 127.0.0.1:3000，只有使用 grafana Compose profile 或对应 setup 选项才会启动。检查服务状态和启用的 profile。桌面仪表板可直接使用 Prometheus，不需要 Grafana。

## 端口已被占用

修改设置前，先确认哪个进程占用了对应端点。IContext 使用网关 TCP 27200、发现 UDP 27201、Milvus 127.0.0.1:19530、TEI 127.0.0.1:8081、Prometheus 127.0.0.1:9090、可选 Grafana 127.0.0.1:3000，以及 Client frp visitor 127.0.0.1:27210。只停止或重新配置冲突服务，再重启受影响组件。

## Client 无法发现或连接 Server

确认两台电脑能在局域网互通、Server 已启用 LAN 访问，且主机防火墙允许预期网络访问 UDP 27201 和网关 TCP 27200。广播发现不可用时配置手动 LAN 地址。随后检查配对文件、Server 客户端注册、Client Server 身份和证书信任。不要手工修改私钥或证书。

两台电脑位于不同网络时可能无法直接 LAN 连接。配置可选 frp STCP 中继，再导出新的配对文件，让 Client 获取当前 relay 设置。LAN-only 部署应保持 relay 禁用，不需要 frps 主机。

## 配对或网关报告目标错误

更改 Server 身份或 relay 配置后，重新生成配对文件并通过可信渠道传输。将完整文件导入 Client。网关状态 1 表示目标名称未知；状态 2 表示后端拨号失败。确认请求目标和对应服务健康状态。网关头是长度字节加 ASCII 目标名称，不是 JSON。

## 索引不完整或 MCP 注册失败

在 Client 中查看失败文件夹和错误详情，确认连接路径与嵌入服务健康，再运行可用的修复操作。检查文件夹权限、路径可用性、提供方与模型以及扩展名过滤。默认自定义扩展包含 .mjs,.cjs,.mts,.cts。完成索引后再注册配置的 MCP package，并确认生成的客户端配置指向预期的本地可执行文件或 package 命令。

## Windows 阻止程序或更新

SmartScreen 或杀毒软件可能标记未签名构建。核验下载来源以及发布页提供的校验和或签名。程序包内嵌 frp，可能请求 UAC 批准添加防火墙规则，并支持自更新。从源码构建时请检查仓库并使用 app/scripts/build.ps1。更新未通过健康检查时，查看报告的错误并使用支持的回滚路径，不要手工替换文件。

## 从系统托盘重新打开窗口有短暂加载

为降低后台空闲内存占用，IContext 在系统托盘空闲 15 秒后会回收 WebView2 窗口。重新打开时会创建新窗口，通常需要约 0.5–1.5 秒。WebView2 启动失败属于非致命错误，排查或修复 WebView2 运行时期间后台网关与客户端服务仍会在托盘继续运行。

## Headless 模式退出或超时

自动化使用应用文档说明的 headless 选项，设置有限时长并使用隔离的数据目录。检查 stderr 中的校验错误，并确认所选服务端点可达。自动化测试环境不要复用生产凭据或配对文件。
