**English** · [简体中文](Home-zh-CN)

# IContext

IContext connects a Windows desktop client to a local or remote IContext Server. It keeps the LAN path fast and private, then fails over to an authenticated frp STCP relay when the client cannot reach the server directly.

Repository: https://github.com/YatsukiRenka/IContext

## What it provides

- LAN-first mutual TLS connections with UDP discovery on port 27201.
- Authenticated gateway traffic on TCP port 27200.
- frp STCP fallback with a local client visitor on 127.0.0.1:27210.
- Local Milvus, TEI embedding, Prometheus, and optional Grafana services.
- Visual multi-folder indexing, automatic repair, MCP registration, and health-checked client updates with rollback.
- English and Simplified Chinese UI, system/en/zh-CN language selection, and Light/Dark/System themes.
- DPAPI protection for Windows secrets and a headless mode for automation.

## Start here

- [[Quick Start|Quick-Start]] — bootstrap Docker services, pair a client, and index a codebase.
- [[AI-Assisted Deployment|AI-Assisted-Deployment]] — copy-paste deployment prompt for an AI coding agent.
- [[Architecture and Protocol|Architecture-and-Protocol]] — connection paths and gateway stream protocol.
- [[Remote Relay with frp|Remote-Relay-with-frp]] — optional self-hosted relay.
- [[Configuration Reference|Configuration-Reference]] — ports, settings, and embedding options.
- [[Security and Privacy|Security-and-Privacy]] — trust boundaries and secret handling.
- [[Troubleshooting|Troubleshooting]] — common Docker, network, pairing, and indexing failures.
- [[Development and Building|Development-and-Building]] — source builds and checks.

## Default local endpoints

| Component | Endpoint |
| --- | --- |
| Gateway | TCP 27200 |
| Discovery | UDP 27201 |
| Milvus | 127.0.0.1:19530 |
| Embedding / TEI | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000 (optional) |
| Client frp visitor | 127.0.0.1:27210 |

## License

Copyright © 2026 Yatsuki Renka

This project is licensed under the GNU Affero General Public License v3.0 only (AGPL-3.0-only).
