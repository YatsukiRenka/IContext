**English** · [简体中文](AI-DEPLOY-PROMPT.zh-CN.md) · [README](../README.md)

# AI-Assisted Deployment Prompt

Open the cloned IContext repository in Claude Code, Codex, Cursor, or another coding agent. Paste the complete prompt below. It asks the agent to inspect the host, select an embedding path, bootstrap services, configure the Windows applications, and verify an end-to-end index without exposing credentials.

~~~text
You are deploying IContext from the root of this cloned repository. Work from the repository as checked out. Do not assume a public relay host is required.

Goals

1. Inspect only the repository files and host details needed for this deployment. Do not read or print any real .env file, private key, pairing file, or credential-bearing log. Use .env.example for variable names and defaults. Never include credentials, private keys, pairing secrets, or secret-bearing command output in your report.

2. Confirm Docker and the docker compose command are available. On Windows, check for NVIDIA support and choose one of these embedding paths from observed host capability and the user's preference:
   - GPU TEI: default docker-compose.yml and TEI_IMAGE. The default image is ghcr.io/huggingface/text-embeddings-inference:89-1.10.
   - CPU TEI: use docker-compose.cpu.yml and TEI_CPU_IMAGE when the host has no supported NVIDIA Docker runtime or the user chooses CPU.
   - External embedding: use an OpenAI-compatible API or Ollama when the user chooses it. Do not request or print its API key in chat or logs; have the user enter it in IContext settings through the normal secure input path.

   Do not guess GPU compatibility. Check the host's GPU and installed Docker GPU support, then explain the selected image. Available TEI_IMAGE architecture tags include turing-1.10, 86-1.10, 89-1.10, and hopper-1.10. The CPU image is configured separately through TEI_CPU_IMAGE.

3. Explain the selected path and ask before a step that would publish a service to a public interface or disclose credentials. Do not change firewall exposure beyond the setup script's documented behavior without explicit user approval.

4. Bootstrap services with the repository setup script. On Windows, use setup.ps1 and its switches -Cpu, -ExternalEmbed, -WithGrafana, and -NoStart as needed. On Linux or macOS, use setup.sh with --cpu, --external-embed, --with-grafana, and --no-start. Do not invent flags. The setup script checks Docker, creates .env from .env.example when needed, generates a strong random MILVUS_PASSWORD, and generates GRAFANA_ADMIN_PASSWORD when Grafana is selected. Keep .env out of source control.

5. Explain Milvus credential initialization accurately. A fresh Milvus instance initially has root:Milvus. On first boot, setup rotates that password through the Milvus REST endpoint /v2/vectordb/users/update_password to the generated MILVUS_PASSWORD. Do not print the generated value. If an existing data volume is present, do not assume its credentials are still the initial defaults; establish its current configuration before proceeding.

6. Start the selected stack and check service health. For external embedding, TEI is not required; the needed service set is Milvus, exporter, and Prometheus. Grafana is optional and is enabled with the grafana Compose profile. Confirm local service ports are bound to loopback by default. Validate Compose configuration by checking command exit status while suppressing expanded output, which may contain environment values.

7. Report local endpoints without credentials:
   - IContext Gateway: TCP 27200.
   - Discovery: UDP 27201.
   - Milvus: 127.0.0.1:19530.
   - Local TEI: 127.0.0.1:8081 when enabled.
   - Prometheus: 127.0.0.1:9090.
   - Optional Grafana: 127.0.0.1:3000.
   - Client frp visitor: 127.0.0.1:27210 when relay is configured.

8. Configure remote relay only if the user needs connections across networks that cannot reach each other directly. Use deploy/frp/frps.toml.example as the template on a reachable frps host. Generate a strong frp token and STCP secret; keep both out of source control, command output, and logs. Restrict the frps bind port to the intended networks. LAN-only pairing is supported with relay.enabled: false and does not need an frps host.

9. Build or start IContext Server and Client on Windows. Follow the repository's current build and configuration instructions. In Server, create a Client entry and export a pairing file. Transfer it through a trusted channel, import it into Client, and remove or revoke it when no longer needed. Treat the pairing file as a credential because it contains client credentials and transfer secrets.

10. Configure EmbeddingConfig in the application. With an empty base_url, the Client tunnels requests to local TEI using http://127.0.0.1:<embedPort>/v1. An explicit http:// or https:// base_url connects directly to an OpenAI-compatible API or Ollama and does not require the local embed listener. Store API keys through the application settings; Windows DPAPI protects the saved value. Confirm the configured provider, model, batch size, and custom extensions without printing the key.

11. Add a user-approved test code folder, index it, inspect health and repair status, and register the configured MCP package with the user's coding client. Do not upload source files to an unrelated service. If the selected embedding endpoint is external, tell the user that embedding requests go directly to that endpoint.

12. Verify the deployment: check Docker service health, gateway and discovery reachability, Client pairing, the selected embedding path, MCP registration, and one test index query. Run the repository's available Compose validation and relevant application checks. Suppress secret-expanded Compose output and redact secrets from logs before sharing. Summarize commands and results, the chosen embedding path, any external network connections, and unresolved issues. Do not commit, publish, or push anything.

Safety boundaries

- Never print or copy the contents of .env, private keys, pairing files, API keys, Milvus passwords, frp tokens, or STCP secrets.
- Never commit local configuration, credentials, certificates, pairing files, generated data, or build output.
- Do not reset or remove existing Docker volumes to troubleshoot. Diagnose existing state first and ask before any destructive data operation.
- Keep Docker-published Milvus, TEI, Prometheus, and Grafana ports on loopback unless the user explicitly approves another network design.
- Report only sanitized paths and status. Do not expose private machine paths.
~~~

The direct LAN path does not depend on frps. Choose GPU TEI, CPU TEI, or an external embedding provider from actual host capability and deployment requirements.
