**English** · [简体中文](troubleshooting.zh-CN.md) · [README](../README.md)

# Troubleshooting

Use the smallest relevant check first. Do not paste expanded Compose configuration, credential-bearing environment values, private keys, pairing files, or unredacted logs into an issue.

## Setup cannot find Docker or Compose

Confirm Docker is installed, running, and exposes the docker compose command in the current shell. Run setup from the repository root. If the setup script reports that a service is unhealthy, inspect that service's status and sanitized logs before changing application configuration.

## GPU TEI fails to start

The default compose file reserves an NVIDIA GPU for TEI. Confirm that the host GPU and Docker runtime support that image. Choose a compatible TEI_IMAGE tag for the GPU architecture, or use the CPU override:

~~~powershell
.\setup.ps1 -Cpu
~~~

~~~bash
./setup.sh --cpu
~~~

The CPU stack uses TEI_CPU_IMAGE. If model startup is still failing, check that the configured model identifier can be downloaded and that the TEI cache volume has available storage. Avoid deleting the volume as a first troubleshooting step.

## External embedding requests fail

For local TEI, leave EmbeddingConfig base_url empty and confirm the embed service is healthy and reachable at 127.0.0.1:8081 on the Server host. For OpenAI-compatible APIs or Ollama, set an explicit http:// or https:// base_url. External routing connects directly and does not need the local embed listener. Verify endpoint reachability, provider, model, batch size, and API key without printing the key.

When external embedding is selected, start the required Docker services without TEI:

~~~bash
docker compose up -d milvus exporter prometheus
~~~

## Milvus does not become healthy or rejects credentials

Check Docker service state and sanitized Milvus logs. Confirm Milvus is reachable at 127.0.0.1:19530. A fresh instance initially uses root:Milvus; setup rotates that password on first boot through /v2/vectordb/users/update_password to MILVUS_PASSWORD from .env. Do not display the password while checking it.

A reused Milvus data volume can contain credentials from an earlier setup. Do not assume the initial password or remove the volume to force initialization. Confirm the existing credentials and data ownership before changing authentication.

## Prometheus or Grafana is unavailable

Prometheus is published on 127.0.0.1:9090. Grafana is optional, published on 127.0.0.1:3000, and starts only with the grafana Compose profile or the matching setup option. Check service state and the configured profile. The desktop dashboard can use Prometheus without Grafana.

## A port is already in use

Check for a process using the affected endpoint before changing settings. IContext uses gateway TCP 27200, discovery UDP 27201, Milvus 127.0.0.1:19530, TEI 127.0.0.1:8081, Prometheus 127.0.0.1:9090, optional Grafana 127.0.0.1:3000, and the Client frp visitor 127.0.0.1:27210. Stop or reconfigure only the conflicting service, then restart the affected component.

## Client cannot discover or connect to Server

Confirm both computers can reach each other on the LAN, Server LAN access is enabled, and the host firewall permits UDP 27201 and gateway TCP 27200 from the intended network. If broadcast discovery is unavailable, configure a manual LAN address. Then check the pairing file, Server client registration, Client server identity, and certificate trust. Do not edit private keys or certificates manually.

If the computers are on separate networks, direct LAN may be impossible. Configure the optional frp STCP relay, then export a new pairing file so the Client receives the current relay settings. LAN-only deployments should keep relay disabled and do not need an frps host.

## Pairing or gateway reports a target error

Create a fresh pairing file after changing Server identity or relay configuration, and transfer it through a trusted channel. Import the complete file into Client. A gateway status of 1 means the target name is unknown; status 2 means the backend dial failed. Verify the requested target and corresponding service health. The gateway header is a length byte plus an ASCII target name, not JSON.

## Index is incomplete or MCP registration fails

Inspect the failed folder and error detail in Client, confirm the selected connection and embedding service health, then run the available repair action. Check folder access, path availability, provider and model, and extension filtering. Custom extensions include .mjs,.cjs,.mts,.cts by default. Register the configured MCP package after indexing and verify the generated client configuration points to the expected local executable or package command.

## Windows blocks an application or update

SmartScreen or antivirus software may flag an unsigned build. Verify the download source and any published checksum or signature. The package embeds frp, can request UAC approval for a firewall rule, and supports self-updates. For a local source build, inspect the repository and use app/scripts/build.ps1. If an update fails its health check, inspect the reported failure and use the supported rollback path instead of manually replacing files.

## Reopening from the system tray takes a moment

To reduce idle memory usage, IContext reclaims its WebView2 window after 15 seconds in the system tray. Reopening creates a fresh window and typically takes about 0.5–1.5 seconds. WebView2 launch failures are non-fatal, so background gateway and client services stay active in the tray while you inspect or repair the WebView2 runtime.

## Headless mode exits or times out

Use the application's documented headless option with a bounded timeout and an isolated data directory for automation. Check validation errors on stderr and confirm that the selected service endpoints are reachable. Do not reuse production credentials or pairing files in an automated test environment.
