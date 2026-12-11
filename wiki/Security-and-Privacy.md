**English** · [简体中文](Security-and-Privacy-zh-CN)

# Security and Privacy

IContext is designed for private, authenticated links between a Windows Client and Server. Deployment choices still determine which data leaves the local machine.

## Trust boundaries

- LAN gateway connections use TLS 1.3 with client and server certificates.
- Server accepts only client certificates registered in its client registry.
- Client verifies the Server certificate against the paired CA; insecure TLS settings are rejected.
- Local Docker services publish loopback addresses by default.
- An frp relay carries encrypted gateway traffic through an authenticated STCP proxy and visitor.

## Secret storage

Server and Client save relay tokens, STCP secret keys, Milvus passwords, embedding API keys, and private keys as protected secret fields. Windows uses DPAPI. Secret values are omitted from normal JSON fields and are redacted from diagnostic output.

Pairing files are different: they are transfer artifacts and contain the client key, certificates, relay credentials when enabled, Milvus credentials, and embedding settings. Transfer them only through a trusted channel, store them briefly, and revoke or replace the client after loss.

## Embedding data flow

An empty EmbeddingConfig base_url routes requests to local TEI through the IContext tunnel at `http://127.0.0.1:<embedPort>/v1`. An explicit http:// or https:// base_url sends embedding requests directly to that endpoint, such as an OpenAI-compatible API or Ollama. Review the provider's retention and access policy before selecting an external endpoint.

Indexing reads the folders selected in Client. Add only folders appropriate for the deployment. Exclude credentials, private keys, generated data, and unrelated personal files from indexed folders.

## Network exposure

Keep Milvus, TEI, Prometheus, and Grafana bound to loopback unless a deliberate network design requires otherwise. Restrict gateway TCP 27200 and discovery UDP 27201 with the host firewall. For frps, restrict its bind port to the expected Client and Server networks.

## Updates and binaries

Client updates are health-checked, verified, and guarded before replacement. A failed update is retained for rollback and diagnosis. Windows SmartScreen or antivirus may flag a newly built unsigned binary; verify the artifact source and signature policy before allowing it.

## License

Copyright © 2026 Yatsuki Renka. IContext is licensed under AGPL-3.0-only.
