**English** · [简体中文](Architecture-and-Protocol-zh-CN)

# Architecture and Protocol

## Runtime topology

~~~mermaid
flowchart LR
  Client[Windows Client]
  LAN[LAN TCP 27200\nTLS 1.3 mutual auth]
  Discovery[UDP discovery 27201]
  Relay[frp STCP relay]
  Visitor[Client visitor\n127.0.0.1:27210]
  Server[IContext Server gateway]
  Milvus[Milvus\n127.0.0.1:19530]
  TEI[TEI / embedding\n127.0.0.1:8081]
  Prom[Prometheus\n127.0.0.1:9090]
  Grafana[Grafana optional\n127.0.0.1:3000]
  Client --> Discovery
  Discovery --> Server
  Client --> LAN --> Server
  Client --> Visitor --> Relay --> Server
  Server --> Milvus
  Server --> TEI
  Server --> Prom
  Prom --> Grafana
~~~

The Client races configured manual LAN addresses and discovered addresses. LAN selection has a 500 ms budget; discovery uses a 100 ms probe budget so TLS still has time to complete. If LAN selection fails, the existing session remains usable; otherwise the Client dials the relay within a one-second relay budget. A path manager reevaluates connectivity every 30 seconds and drains the old session after a path change.

## LAN discovery

Discovery uses a small UDP request and response, not JSON:

- Request: ICONTEXT-DISCOVER v1 followed by the server ID.
- Response: ICONTEXT-HERE v1 followed by the server ID and gateway port.

The actual protocol tokens are ASCII and the implementation rejects packets larger than 128 bytes. The default discovery port is UDP 27201. Manual addresses remain available when broadcast is blocked by a network.

## Mutual TLS gateway

The Server creates a TLS listener for TCP 27200. Client certificates are checked against the Server registry and the Client verifies the configured CA. The tunnel requires an explicit CA root and rejects insecure TLS settings. Connections are TLS 1.3 only.

After TLS handshake, the connection uses yamux multiplexing with keepalive enabled. The Client opens streams; the Server does not accept client-to-server reverse streams. Handshake and stream-header timeouts are 10 seconds. A backend target dial has a three-second timeout.

## Gateway stream header

Each yamux stream starts with:

1. One byte containing target-name length.
2. ASCII target name bytes.
3. One status byte from the gateway.

This is a binary framing rule, not a JSON envelope. Target names are 1–255 ASCII bytes. The gateway maps names to configured TCP targets such as Milvus, embedding, Prometheus, and update. Unknown targets return an explicit status; backend dial failures return a separate status.

## Embedding routing

With an empty EmbeddingConfig base_url, the Client exposes the local TEI endpoint through the tunnel as OPENAI_BASE_URL=`http://127.0.0.1:<embedPort>/v1`. An explicit http:// or https:// base_url is passed directly to an OpenAI-compatible service or Ollama, so the local embed listener can be disabled.

## Path upgrade and drain

When a better path replaces an active relay path, the manager keeps the old session long enough for active work to finish. Old relay streams are drained after five seconds of idleness, then the old session closes. This prevents an in-flight index request from being cut off during a LAN upgrade.

## Desktop shell and resource lifecycle

- Starting with `-minimized` keeps the process in the system tray without launching WebView2; closing hides the window immediately and reclaims WebView2 after 15 seconds idle.
- Minimized post-update health checks use a temporary hidden window (`/?probe=1`) that is reclaimed immediately after readiness is acknowledged.
- Polling, elapsed timers, count-up transitions, and CSS animations pause while hidden; inactive pages stop polling dashboard and local codebase endpoints; chart geometry is memoized.
- `app/third_party/wails-v3` bundles Wails v3.1.0 with lifecycle patches in `app/third_party/patches/` for explicit COM/GDI cleanup and non-fatal WebView2 initialization errors.
- Backend steady-state work uses batched client `LastSeen` persistence so authorization reads remain available during persistence I/O, atomic per-client traffic accounting, pooled HTTP connections for health and Prometheus queries, a single lightweight codebase inventory query, and event-driven relay and port checks.

## Update channel

The gateway exposes an update target through the same authenticated tunnel. The Client requests a manifest, compares build IDs, downloads a newer client bundle only when the manifest is newer, verifies the bundle, and uses the update guard before replacement. Failed updates are recorded for rollback and diagnosis.
