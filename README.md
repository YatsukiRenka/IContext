<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/icon-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/icon-light.png">
    <img src="assets/icon-light.png" alt="IContext icon" width="88" height="88">
  </picture>

  <h1>IContext</h1>

  <p><strong>Self-hosted private tunnel, Fluent 2 desktop dashboard, and codebase indexer for Claude Code semantic search.</strong></p>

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
    <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
  </p>

  <p>
    <a href="#quick-start">Quick Start</a> ·
    <a href="docs/AI-DEPLOY-PROMPT.md">AI Deploy Prompt</a> ·
    <a href="https://github.com/YatsukiRenka/IContext/wiki">Wiki</a> ·
    <a href="docs/architecture.md">Architecture</a> ·
    <a href="https://github.com/YatsukiRenka/IContext/releases">Releases</a>
  </p>
</div>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/server-overview-en-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/screenshots/server-overview-en-light.png">
    <img src="assets/screenshots/server-overview-en-light.png" alt="IContext Server overview">
  </picture>
</p>

IContext connects a Windows desktop Client to an IContext Server over a private, authenticated tunnel. It prefers direct LAN access and can use an optional self-hosted frp relay when the two devices cannot connect directly. The Server routes approved services, including Milvus and embedding endpoints, without exposing those services to the LAN by default.

## Architecture

```mermaid
flowchart LR
  C[Windows Client] -->|UDP discovery 27201| S[IContext Server]
  C -->|LAN: TLS 1.3 mTLS + yamux, TCP 27200| S
  C -->|fallback| V[Client frp STCP visitor\n127.0.0.1:27210]
  V --> R[Optional frps relay]
  R -->|authenticated STCP| S
  S --> M[Milvus\n127.0.0.1:19530]
  S --> E[TEI embedding\n127.0.0.1:8081]
  S --> P[Prometheus\n127.0.0.1:9090]
  P --> G[Optional Grafana\n127.0.0.1:3000]
```

LAN pairing and direct connections work with relay disabled. A remote `frps` host is optional.

## Quick Start

### 1. AI-assisted one-paste setup

Clone the repository, open its root in Claude Code, Codex, or Cursor, then paste:

```text
Deploy IContext from this repository. Read docs/AI-DEPLOY-PROMPT.md and follow it from environment inspection through health checks, pairing, indexing, and final verification. Keep credentials and private keys out of command output and reports. Ask before any step that would publish credentials or expose a service publicly.
```

The complete prompt is available in [English](docs/AI-DEPLOY-PROMPT.md) and [简体中文](docs/AI-DEPLOY-PROMPT.zh-CN.md).

### 2. Bootstrap Docker services

On Windows, run from the repository root:

```powershell
.\setup.ps1
```

Common Windows options:

```powershell
.\setup.ps1 -Cpu
.\setup.ps1 -ExternalEmbed
.\setup.ps1 -WithGrafana
.\setup.ps1 -NoStart
```

On Linux or macOS, run `./setup.sh`. Its corresponding flags are `--cpu`, `--external-embed`, `--with-grafana`, and `--no-start`.

The default stack uses GPU TEI. Use the CPU option when a supported NVIDIA runtime is unavailable. Use external embedding when configuring an OpenAI-compatible endpoint or Ollama; the local embedding listener is not required for that path. Setup creates `.env` from `.env.example` when needed and generates the Milvus password. Keep `.env` private and out of source control.

### 3. Pair a Windows Client and register MCP

Start IContext Server, create a Client entry, and export its pairing file. Transfer that file through a trusted channel and import it into the Windows Client. Add the code folders to index, choose an embedding provider, then register the generated MCP configuration in your coding client.

## Features

- LAN-first discovery and authenticated TCP gateway, with optional frp STCP fallback.
- Local Milvus vector storage, GPU or CPU TEI embeddings, Prometheus metrics, and optional Grafana dashboards.
- Multiple codebase indexing, progress and health reporting, and index repair.
- MCP registration and health-checked Client updates with rollback support.
- English and Simplified Chinese desktop UI, with Follow system, English, and 简体中文 language choices and Light, Dark, or System themes.
- DPAPI-protected Windows credentials and a headless mode for automation.
- Low-memory system tray residency: the WebView2 window is created on demand and reclaimed after 15 seconds idle in the tray, with visibility- and page-aware polling.
- Direct OpenAI-compatible or Ollama embedding endpoints, alongside tunneled local TEI.

## Screenshots

| Server | Client |
| --- | --- |
| ![Server overview, English light theme](assets/screenshots/server-overview-en-light.png) | ![Client overview, English light theme](assets/screenshots/client-overview-en-light.png) |
| ![Server overview, English dark theme](assets/screenshots/server-overview-en-dark.png) | ![Client overview, English dark theme](assets/screenshots/client-overview-en-dark.png) |
| ![Server overview, Simplified Chinese light theme](assets/screenshots/server-overview-zh-light.png) | ![Client codebases, English light theme](assets/screenshots/client-codebases-en-light.png) |
|  | ![Client Claude Code settings, English light theme](assets/screenshots/client-claude-code-en-light.png) |

## Documentation

| Topic | English | 简体中文 |
| --- | --- | --- |
| Architecture and protocol | [Architecture](docs/architecture.md) | [架构](docs/architecture.zh-CN.md) |
| Installation and configuration | [Deployment](docs/deployment.md) | [部署](docs/deployment.zh-CN.md) |
| Threat boundaries and data handling | [Security](docs/security.md) | [安全](docs/security.zh-CN.md) |
| Common failures | [Troubleshooting](docs/troubleshooting.md) | [故障排除](docs/troubleshooting.zh-CN.md) |
| AI-assisted installation | [Deployment prompt](docs/AI-DEPLOY-PROMPT.md) | [部署提示词](docs/AI-DEPLOY-PROMPT.zh-CN.md) |
| GitHub Wiki pages | [Wiki home](wiki/Home.md) | [Wiki 首页](wiki/Home-zh-CN.md) |

The Wiki directory contains flat, bilingual pages and instructions for publishing them to GitHub Wiki. See [wiki/README.md](wiki/README.md).

## Platform, Windows security prompts, and source builds

The desktop Server and Client target Windows. Docker services can run on a supported Docker host. Windows may show SmartScreen or antivirus warnings for unsigned executables. The desktop package also includes frp, adds a firewall rule through UAC when needed, and supports self-updates. Verify release provenance and any published checksums before running a downloaded build. To inspect and build from source, review this repository and run [`app/scripts/build.ps1`](app/scripts/build.ps1) from the repository root.

## Third-party credits

Third-party projects and their licenses are listed in [NOTICE.md](NOTICE.md).

## Open-source license

Copyright © 2026 Yatsuki Renka

This project is licensed under the [GNU Affero General Public License v3.0 only](LICENSE) (AGPL-3.0-only). Contact the author on [GitHub](https://github.com/YatsukiRenka) to discuss separate closed-source licensing.

The [request to Anthropic](ANTHROPIC.md) is voluntary and leaves the license terms unchanged.
