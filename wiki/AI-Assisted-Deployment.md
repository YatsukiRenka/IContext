**English** · [简体中文](AI-Assisted-Deployment-zh-CN)

# AI-Assisted Deployment

Paste the following prompt into Claude Code, Codex, Cursor, or another coding agent after cloning the repository. The agent should execute commands in the repository, explain decisions, and stop before publishing credentials.

~~~text
You are deploying IContext from this cloned repository.

Goals:
1. Inspect the host without reading or printing secrets. Use .env.example as the only configuration template. Never echo secret values.
2. Check Docker and docker compose. On Windows, detect NVIDIA support with nvidia-smi and a Docker GPU smoke check. Choose the default TEI GPU stack, docker-compose.cpu.yml, or an external OpenAI-compatible embedding endpoint.
3. Run setup.ps1 on Windows or setup.sh on Linux/macOS. Use the documented CPU, external-embedding, Grafana, and no-start options when appropriate. Let setup generate strong random MILVUS_PASSWORD and GRAFANA_ADMIN_PASSWORD values in an uncommitted .env.
4. Start the unified Docker stack. Wait for Milvus, TEI when enabled, exporter, and Prometheus health. Check published endpoints are loopback-only by default. Report service names and health states without credentials.
5. If remote access is required, inspect deploy/frp/frps.toml.example and configure a self-hosted frps endpoint with a strong token. Keep STCP secret values out of logs. If the deployment is LAN-only, disable relay and do not require frps.
6. Build or run IContext Server and Client. Verify gateway TCP 27200, discovery UDP 27201, and local listeners for Milvus 19530, embedding 8081, Prometheus 9090, optional Grafana 3000, and client frp visitor 27210.
7. In Server, create a client pairing file. Transfer it through a trusted channel and import it into Client. Confirm LAN discovery or a manual LAN address works. Confirm relay fallback only when configured.
8. Configure EmbeddingConfig. Empty base_url must use the tunneled local TEI URL `http://127.0.0.1:<embedPort>/v1`. An explicit http:// or https:// base_url must be passed directly to the OpenAI-compatible API or Ollama, without requiring the local embed tunnel listener.
9. Add a test folder, index it, inspect health and repair status, and register the MCP package. Do not upload source files to an unrelated service.
10. Run the final checks: docker compose config --quiet, the CPU compose config, application tests, and a client-to-server indexing smoke test. Summarize commands, health results, selected embedding path, and any unresolved issue.

Safety:
- Never read real `.env` files, private keys, pairing files, or credential-bearing logs unless the user explicitly provides a redacted fixture.
- Never commit .env, credentials, certificates, or generated data.
- Never expose tokens, passwords, API keys, or private paths in output.
~~~

The prompt deliberately leaves the environment choice to observed hardware and configuration. It does not assume a relay VPS: LAN-only deployments are valid.
