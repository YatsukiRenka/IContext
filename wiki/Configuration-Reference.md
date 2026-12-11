**English** · [简体中文](Configuration-Reference-zh-CN)

# Configuration Reference

Settings are stored in server.json and client.json under each application's data directory. Secret fields are protected before disk storage on Windows. Missing fields receive defaults when loaded, preserving older configuration and pairing files.

## Server defaults

| Setting | Default |
| --- | --- |
| language | system |
| theme | system |
| gateway_port | 27200 |
| lan_enabled | true |
| discovery_port | 27201 |
| Milvus target | 127.0.0.1:19530 |
| embedding target | 127.0.0.1:8081 |
| Prometheus target | 127.0.0.1:9090 |
| Grafana target | 127.0.0.1:3000 |

## Client defaults

| Setting | Default |
| --- | --- |
| language | system |
| theme | system |
| auto_update | true |
| auto_repair_enabled | true |
| discovery_port | 27201 |
| visitor_port | 27210 |
| Milvus listener | 19530, enabled |
| embedding listener | 8081, enabled |
| Grafana listener | 3000, disabled |

Language accepts system, en, or zh-CN. System follows the operating-system/browser language. Theme accepts Light, Dark, or System.

## EmbeddingConfig

The same structure is available on Server and Client:

| Field | Default and behavior |
| --- | --- |
| provider | OpenAI |
| api_key | local-tei; protected at rest |
| model | papr-embed-code-1-0.6b |
| batch_size | 64 |
| custom_extensions | .mjs,.cjs,.mts,.cts |
| mcp_package | @zilliz/claude-context-mcp@0.1.16 |
| base_url | empty; route through local TEI tunnel |

An explicit base_url must use http:// or https://. Empty base_url sets OPENAI_BASE_URL to `http://127.0.0.1:<embedPort>/v1` and requires the local embed listener. An explicit URL is passed directly to an OpenAI-compatible endpoint or Ollama and does not require that listener.

## Secret fields

Relay token, STCP secret key, Milvus password, embedding API key, and private keys are secret fields. Windows uses DPAPI protection for saved configuration. Pairing files are transfer files and contain credentials in their payload; keep them out of shared storage.

## Port map

| Name | Port | Scope |
| --- | ---: | --- |
| Gateway | 27200/TCP | LAN gateway |
| Discovery | 27201/UDP | LAN discovery |
| Milvus | 19530/TCP | loopback by default |
| TEI | 8081/TCP | loopback by default |
| Prometheus | 9090/TCP | loopback by default |
| Grafana | 3000/TCP | optional, loopback by default |
| Client visitor | 27210/TCP | loopback |
