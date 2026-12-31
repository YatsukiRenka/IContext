**English** · [简体中文](Troubleshooting-zh-CN)

# Troubleshooting

## Docker does not start

Check Docker Desktop and docker compose first:

~~~bash
docker compose config
docker compose -f docker-compose.yml -f docker-compose.cpu.yml config
~~~

Use the CPU override when no supported NVIDIA runtime is available. Use -ExternalEmbed when embedding is supplied by an explicit OpenAI-compatible base_url. Check container health before changing application settings.

## Milvus or TEI is unhealthy

Check the container logs without printing credential-bearing environment values. Confirm Milvus is reachable at 127.0.0.1:19530 and TEI at 127.0.0.1:8081. Confirm the configured model can be downloaded or is present in the TEI cache. Restart only the affected service after correcting its configuration.

## Port already in use

The Server and Client report listener conflicts. Check which process owns TCP 27200, UDP 27201, TCP 19530, TCP 8081, TCP 9090, TCP 3000, or TCP 27210. Either stop the conflicting process or change the corresponding setting, then restart the affected application.

## Client cannot discover Server

Confirm both devices are on the same LAN, UDP 27201 is permitted by the host firewall, and Server LAN access is enabled. Broadcast may be blocked by a managed network; add a manual LAN address using the Server gateway port 27200. If the LAN path still fails, inspect the certificate pairing before enabling a relay.

## TLS or pairing failure

Export a fresh .icontext-pair file after changing Server identity, relay settings, or Milvus credentials. Import it into Client and ensure the file was not truncated or modified in transit. Do not edit certificates or private keys by hand. Check Server client registration and Client server ID.

## Relay path is offline

Confirm frps is listening on its configured bind port, both IContext endpoints can reach it, and token and STCP secret key match. Confirm Server relay is enabled and Client imported a pairing file containing relay settings. If LAN-only is intended, disable relay and verify manual or discovery addresses instead.

## Embedding requests fail

For local TEI, leave base_url empty and confirm the Client embed listener is enabled on 8081. For OpenAI-compatible API or Ollama, set an explicit http:// or https:// base_url and do not require the local embed listener. Verify provider, model, batch size, API key, and network policy. A stale OPENAI_BASE_URL often means an old listener setting or pairing file is still active.

## Index is incomplete

Open Client indexing status, inspect the failed folder and error detail, then run automatic repair. Check file permissions, path availability, extension filters, and embedding health. Avoid changing the folder while repair is running. Re-index only after the underlying error is fixed.

## Update or launch warning on Windows

Health-checked updates retain failure details and can roll back. If SmartScreen or antivirus blocks a freshly built binary, verify its source and hash, review the local signing policy, and use a trusted release artifact when available.

## Reopening from the system tray takes a moment

To reduce idle memory usage, IContext reclaims its WebView2 window after 15 seconds in the system tray. Reopening creates a fresh window in about 0.5–1.5 seconds. WebView2 launch failures are non-fatal, so background gateway and client services remain active in the tray while the WebView2 runtime is checked or repaired.

## Headless mode exits immediately

Headless entry points require -headless. Use -timeout with a non-negative duration, -data for a portable data directory, and no positional arguments. Check stderr for validation errors before inspecting service health.
