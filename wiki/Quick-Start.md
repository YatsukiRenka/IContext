**English** · [简体中文](Quick-Start-zh-CN)

# Quick Start

## Requirements

- Windows for the desktop Server and Client.
- Docker Desktop with docker compose.
- NVIDIA Container Toolkit and a supported GPU for the default TEI image, or the CPU override.
- A separate frps host only when remote relay is required. LAN-only pairing does not need a VPS.

## 1. Start the local stack

From the repository root:

~~~powershell
./setup.ps1
~~~

Useful setup choices:

~~~powershell
./setup.ps1 -Cpu
./setup.ps1 -ExternalEmbed
./setup.ps1 -WithGrafana
./setup.ps1 -NoStart
~~~

Linux and macOS use ./setup.sh with corresponding long options documented by the script, such as --cpu, --external-embed, and --with-grafana.

The setup script checks Docker, creates a sanitized .env when needed, generates strong passwords, starts the unified stack, waits for Milvus health, and prints next endpoints. Do not commit .env.

Without local TEI, start only services required by external embedding:

~~~bash
docker compose up -d milvus exporter prometheus
~~~

## 2. Start IContext Server

Launch Server and keep LAN access enabled. The gateway listens on TCP 27200; discovery listens on UDP 27201. Default local services are Milvus at 127.0.0.1:19530, TEI at 127.0.0.1:8081, Prometheus at 127.0.0.1:9090, and optional Grafana at 127.0.0.1:3000.

## 3. Pair a Windows Client

In Server, add a client and export an .icontext-pair file. Transfer it through a trusted channel, then import it in Client. The file contains client credentials and transfer secrets; treat it as sensitive and delete or revoke it after use.

LAN-only pairing is supported. When relay is disabled on Server, the exported file records relay.enabled: false with empty relay fields. Client then uses manual addresses or UDP discovery and does not require frps.

## 4. Index a codebase

Open Client, verify the selected connection path, add one or more folders, and start indexing. Client exposes progress, health, incomplete indexes, and automatic repair. Custom extensions default to .mjs,.cjs,.mts,.cts in addition to built-in indexer rules.

## 5. Configure embeddings and MCP

EmbeddingConfig is available in both Server and Client settings:

| Field | Default |
| --- | --- |
| provider | OpenAI |
| api_key | local-tei (stored protected) |
| model | papr-embed-code-1-0.6b |
| batch_size | 64 |
| custom_extensions | .mjs,.cjs,.mts,.cts |
| mcp_package | @zilliz/claude-context-mcp@0.1.16 |
| base_url | empty; use tunneled local TEI |

With an empty base_url, Client sends OPENAI_BASE_URL=`http://127.0.0.1:<embedPort>/v1` through the IContext tunnel. Set an explicit http:// or https:// base_url for an OpenAI-compatible API or Ollama; the value is passed directly and the local embed tunnel listener is not required.

Register MCP after indexing, then use generated local MCP configuration in your coding client.

## 6. Optional Grafana

~~~bash
docker compose --profile grafana up -d
~~~

Grafana is optional; desktop dashboards use Prometheus directly.
