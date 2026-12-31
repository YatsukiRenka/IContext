<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/icon-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/icon-light.png">
    <img src="assets/icon-light.png" alt="IContext 图标" width="88" height="88">
  </picture>

  <h1>IContext</h1>

  <p><strong>面向 Claude Code 代码语义检索的自托管加密隧道、Fluent 2 桌面仪表板与代码库索引管理器。</strong></p>

  <p>
    <a href="https://github.com/YatsukiRenka/IContext/releases"><img src="https://img.shields.io/github/v/release/YatsukiRenka/IContext?display_name=tag&style=flat-square" alt="Release"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0--only-blue?style=flat-square" alt="License: AGPL-3.0-only"></a>
    <a href="https://github.com/YatsukiRenka/IContext/stargazers"><img src="https://img.shields.io/github/stars/YatsukiRenka/IContext?style=flat-square" alt="GitHub Stars"></a>
    <a href="https://github.com/YatsukiRenka/IContext/issues"><img src="https://img.shields.io/github/issues/YatsukiRenka/IContext?style=flat-square" alt="GitHub Issues"></a>
    <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11%20%2B%20Docker-0078D4?style=flat-square" alt="Platform: Windows 10/11 + Docker">
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26">
    <img src="https://img.shields.io/badge/UI-Fluent%202%20%2F%20Wails%20v3-2563EB?style=flat-square&logo=react&logoColor=white" alt="UI: Fluent 2 / Wails v3">
  </p>

  <p>
    <a href="README.md">English</a> · <strong>简体中文</strong>
  </p>

  <p>
    <a href="#快速开始">快速开始</a> ·
    <a href="docs/AI-DEPLOY-PROMPT.zh-CN.md">AI 部署提示词</a> ·
    <a href="https://github.com/YatsukiRenka/IContext/wiki/Home-zh-CN">Wiki</a> ·
    <a href="docs/architecture.zh-CN.md">架构文档</a> ·
    <a href="https://github.com/YatsukiRenka/IContext/releases">下载 Release</a>
  </p>
</div>

<p align="center">
  <img src="assets/screenshots/server-overview-zh-light.png" alt="IContext Server 简体中文浅色主题总览">
</p>

IContext 通过私密、经过认证的隧道连接 Windows 桌面 Client 与 IContext Server。系统优先使用局域网直连；两台设备无法直接连接时，可切换到可选的自托管 frp 中继。Server 负责转发已授权服务，包括 Milvus 与嵌入端点；这些服务默认不会直接暴露到局域网。

## 架构

```mermaid
flowchart LR
  C[Windows Client] -->|UDP 发现 27201| S[IContext Server]
  C -->|局域网：TLS 1.3 双向认证 + yamux，TCP 27200| S
  C -->|备用路径| V[Client frp STCP visitor\n127.0.0.1:27210]
  V --> R[可选 frps 中继]
  R -->|认证 STCP| S
  S --> M[Milvus\n127.0.0.1:19530]
  S --> E[TEI 嵌入\n127.0.0.1:8081]
  S --> P[Prometheus\n127.0.0.1:9090]
  P --> G[可选 Grafana\n127.0.0.1:3000]
```

禁用 relay 时仍可在局域网内配对并直连，不需要远程 `frps` 主机。

## 快速开始

### 1. 一次粘贴，使用 AI 辅助部署

克隆仓库，在 Claude Code、Codex 或 Cursor 中打开仓库根目录，然后粘贴：

```text
从当前仓库部署 IContext。阅读 docs/AI-DEPLOY-PROMPT.zh-CN.md，并按其中步骤完成环境检查、健康检查、配对、索引和最终验证。不要在命令输出或报告中显示凭据和私钥。任何会发布凭据或把服务公开到网络的操作，都先征求我的确认。
```

完整提示词见[简体中文](docs/AI-DEPLOY-PROMPT.zh-CN.md)和[English](docs/AI-DEPLOY-PROMPT.md)。

### 2. 启动 Docker 服务

Windows 在仓库根目录运行：

```powershell
.\setup.ps1
```

常用 Windows 选项：

```powershell
.\setup.ps1 -Cpu
.\setup.ps1 -ExternalEmbed
.\setup.ps1 -WithGrafana
.\setup.ps1 -NoStart
```

Linux 或 macOS 运行 `./setup.sh`。对应选项为 `--cpu`、`--external-embed`、`--with-grafana` 和 `--no-start`。

默认服务栈使用 GPU TEI。没有受支持的 NVIDIA runtime 时选择 CPU 模式。使用 OpenAI 兼容端点或 Ollama 时选择外部嵌入；该路径不需要本地 embedding 监听器。需要时，setup 会从 `.env.example` 创建 `.env` 并生成 Milvus 密码。请妥善保管 `.env`，不要提交到版本库。

### 3. 配对 Windows Client 并注册 MCP

启动 IContext Server，创建 Client 条目并导出配对文件。通过可信渠道传输该文件，再导入 Windows Client。添加要索引的代码文件夹，选择嵌入提供方，然后把生成的 MCP 配置注册到代码客户端。

## 功能

- 局域网优先发现与认证 TCP 网关，可选 frp STCP 备用路径。
- 本地 Milvus 向量存储、GPU 或 CPU TEI 嵌入、Prometheus 指标，以及可选 Grafana 仪表板。
- 多代码库索引、进度和健康状态，以及索引修复。
- MCP 注册和带健康检查、支持回滚的 Client 更新。
- English 与简体中文桌面界面，语言选择包括 Follow system、English 和简体中文，主题支持 Light、Dark、System。
- Windows DPAPI 保护凭据，支持自动化使用的 headless 模式。
- 低内存系统托盘常驻：WebView2 窗口按需创建，在托盘空闲 15 秒后回收，并配合可见性与页面感知轮询。
- 除隧道中的本地 TEI 外，也可直接连接 OpenAI 兼容或 Ollama 嵌入端点。

## 界面截图

| Server | Client |
| --- | --- |
| ![Server 简体中文浅色主题总览](assets/screenshots/server-overview-zh-light.png) | ![Client English 浅色主题总览](assets/screenshots/client-overview-en-light.png) |
| ![Server English 浅色主题总览](assets/screenshots/server-overview-en-light.png) | ![Client English 深色主题总览](assets/screenshots/client-overview-en-dark.png) |
| ![Server English 深色主题总览](assets/screenshots/server-overview-en-dark.png) | ![Client 代码库 English 浅色主题](assets/screenshots/client-codebases-en-light.png) |
|  | ![Client Claude Code 设置 English 浅色主题](assets/screenshots/client-claude-code-en-light.png) |

## 文档

| 主题 | English | 简体中文 |
| --- | --- | --- |
| 架构与协议 | [Architecture](docs/architecture.md) | [架构](docs/architecture.zh-CN.md) |
| 安装与配置 | [Deployment](docs/deployment.md) | [部署](docs/deployment.zh-CN.md) |
| 信任边界与数据处理 | [Security](docs/security.md) | [安全](docs/security.zh-CN.md) |
| 常见故障 | [Troubleshooting](docs/troubleshooting.md) | [故障排除](docs/troubleshooting.zh-CN.md) |
| AI 辅助安装 | [Deployment prompt](docs/AI-DEPLOY-PROMPT.md) | [部署提示词](docs/AI-DEPLOY-PROMPT.zh-CN.md) |
| GitHub Wiki 页面 | [Wiki 首页](wiki/Home.md) | [Wiki 首页](wiki/Home-zh-CN.md) |

`wiki/` 目录包含扁平化的双语页面和发布到 GitHub Wiki 的说明，见 [wiki/README.md](wiki/README.md)。

## 平台、Windows 安全提示与源码构建

桌面版 Server 和 Client 面向 Windows。Docker 服务可运行在受支持的 Docker 主机上。未签名的 Windows 程序可能触发 SmartScreen 或杀毒软件提示。桌面程序还包含 frp，需要时会通过 UAC 添加防火墙规则，并支持自更新。运行下载的版本前，请核验发布来源以及发布页提供的校验和。要检查并从源码构建，请审阅本仓库，并在仓库根目录运行 [`app/scripts/build.ps1`](app/scripts/build.ps1)。

## 第三方鸣谢

第三方项目及其许可证见 [NOTICE.md](NOTICE.md)。

## 开源许可

Copyright © 2026 Yatsuki Renka

This project is licensed under the [GNU Affero General Public License v3.0 only](LICENSE) (AGPL-3.0-only). Contact the author on [GitHub](https://github.com/YatsukiRenka) to discuss separate closed-source licensing.

另见[致 Anthropic 的声明](ANTHROPIC.md)。该声明不改变现有许可条款。
