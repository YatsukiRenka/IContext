**English** · [简体中文](architecture.zh-CN.md) · [README](../README.md)

# Architecture and Protocol

IContext uses a Windows desktop Client and Server with a LAN-first authenticated gateway. Docker-hosted vector storage and embedding services stay bound to loopback; the Client reaches configured targets through the Server tunnel.

## Runtime topology

~~~mermaid
flowchart LR
  C[Windows Client] -->|UDP discovery 27201| D[IContext Server discovery]
  C -->|TCP 27200, TLS 1.3 mTLS, yamux| G[IContext Server gateway]
  C -->|local visitor 127.0.0.1:27210| V[frp STCP visitor]
  V --> R[Optional frps relay]
  R --> G
  G --> M[Milvus 127.0.0.1:19530]
  G --> E[TEI 127.0.0.1:8081]
  G --> P[Prometheus 127.0.0.1:9090]
  P --> F[Optional Grafana 127.0.0.1:3000]
~~~

The LAN path is available without relay. UDP discovery helps the Client find a Server on the local network; configured manual addresses are also supported. When relay is enabled, the Client uses an frp STCP visitor as the alternate path.

## Connection and trust

The gateway listens on TCP 27200 and accepts TLS 1.3 mutual-authenticated connections. The Server validates registered Client certificates, and the Client validates the Server against its paired certificate authority. Connections use yamux to carry concurrent service streams over one authenticated session.

Discovery uses UDP port 27201. Discovery only identifies a reachable Server; the subsequent gateway session still requires the TLS certificate checks. LAN-only pairing can set relay.enabled to false, so no frps host is required.

## Gateway stream framing

Each yamux stream begins with a binary header and a one-byte gateway response:

1. One byte gives the length of the target name.
2. That many ASCII bytes contain the target name. This is not JSON.
3. The Server replies with one status byte: 0 means success, 1 means unknown target, and 2 means the backend dial failed.

The target selects a configured TCP service such as Milvus, embedding, Prometheus, or update. The gateway routes only known targets. Service ports published by Docker are loopback-bound by default; the gateway is the authenticated access path for tunneled targets.

## Relay path and upgrades

The optional relay uses frp STCP. The Server publishes its gateway through an STCP proxy, and the Client runs the matching visitor on 127.0.0.1:27210. The frp token authenticates frp control connections; the STCP secret must match between proxy and visitor. Relay settings travel through the Client pairing flow.

When connectivity improves from relay to LAN, the path manager drains idle relay streams after five seconds. This lets active work finish before the old path closes. With relay disabled, the Client uses discovery or manually configured LAN addresses.

## Embedding routes

Server and Client each have an EmbeddingConfig. It includes provider, DPAPI-protected api_key, optional base_url, model, batch_size, custom_extensions, and mcp_package.

- Empty base_url routes embedding requests through the IContext tunnel to local TEI at http://127.0.0.1:<embedPort>/v1.
- An explicit http:// or https:// base_url connects directly to an OpenAI-compatible API or Ollama. In this mode, the local embed listener is not needed.

The chosen route determines where embedding input is processed. See [Security](security.md) before using an external endpoint.

The desktop GUI supports English and Simplified Chinese. Its language selector offers Follow system, English, and 简体中文; its appearance selector offers Light, Dark, and System.

## Desktop shell and resource lifecycle

- **On-demand WebView2 window**: Starting with `-minimized` keeps the process in the system tray without launching WebView2. Closing the window hides it immediately and reclaims WebView2 resources after a 15-second grace period in the tray.
- **Hidden post-update probe**: Minimized post-update health checks open a temporary hidden verification window (`/?probe=1`) and reclaim it immediately after readiness is acknowledged.
- **Visibility- and page-aware UI**: Polling, elapsed timers, count-up transitions, and CSS animations suspend while hidden, inactive pages stop polling dashboard and local codebase endpoints, and chart geometry is memoized.
- **Bundled Wails runtime**: `app/third_party/wails-v3` provides a patched Wails v3.1.0 runtime (patches in `app/third_party/patches/`) for explicit COM/GDI cleanup and non-fatal WebView2 initialization errors so background services stay available if the WebView2 runtime fails to start.
- **Backend steady-state efficiency**: Client `LastSeen` persistence is batched so authorization reads remain available during persistence I/O, per-client traffic accounting uses atomic counters, health and Prometheus checks reuse pooled HTTP connections, codebase inventory uses a single lightweight query, and relay and port checks are event-driven with cooldowns.

## Local service endpoints

| Service | Default endpoint |
| --- | --- |
| Gateway | TCP 27200 |
| Discovery | UDP 27201 |
| Milvus | 127.0.0.1:19530 |
| TEI embedding | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000, optional |
| Client frp visitor | 127.0.0.1:27210, when relay is enabled |

For setup instructions, see [Deployment](deployment.md).
