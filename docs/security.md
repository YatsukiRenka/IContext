**English** · [简体中文](security.zh-CN.md) · [README](../README.md)

# Security and Privacy

IContext protects connections between its Windows Client and Server with mutual TLS. Security and privacy also depend on the machine, indexed folders, embedding provider, and optional relay that an operator chooses.

## Connection security

- The gateway uses TLS 1.3 mutual authentication. The Server checks Client certificates against its registry; the Client checks the Server using its paired certificate authority.
- Gateway traffic is multiplexed with yamux after the TLS handshake. A stream's target header is one length byte followed by an ASCII target name; it is not a JSON message.
- UDP discovery on port 27201 finds a local Server. Discovery does not replace gateway authentication.
- The frp STCP relay is optional. LAN-only pairing works with relay disabled. When used, the frp token and STCP secret must remain private and match the configured proxy and visitor.

## Local network exposure

Milvus, TEI, Prometheus, and optional Grafana publish on loopback by default:

| Service | Default binding |
| --- | --- |
| Milvus | 127.0.0.1:19530 |
| TEI | 127.0.0.1:8081 |
| Prometheus | 127.0.0.1:9090 |
| Grafana | 127.0.0.1:3000 |

The Server gateway uses TCP 27200 and local discovery uses UDP 27201. Restrict those ports with the host firewall to the intended devices and networks. Do not publish database, embedding, or monitoring ports to an untrusted interface.

## Credentials and pairing files

The Docker setup script generates a strong MILVUS_PASSWORD and stores it in the local .env file. A fresh Milvus instance starts with root:Milvus and setup rotates that password on first boot through /v2/vectordb/users/update_password. The .env file is a credential store: protect it with host access controls, keep it out of version control and backups that are not appropriately protected, and suppress expanded Compose output when validating configuration.

Windows application settings protect saved secrets with DPAPI, including the embedding API key. A Client pairing file contains credentials and transfer secrets, and may contain relay and Milvus settings. Transfer it only through a trusted channel, limit its retention, and revoke or replace the Client if it is lost or exposed.

Do not share logs, screenshots, support bundles, command transcripts, or configuration dumps until you have checked them for passwords, tokens, API keys, private keys, pairing data, and private paths.

## Indexed data and embedding providers

Only add folders that are appropriate for indexing. Exclude credentials, private keys, generated output, and unrelated personal files. Indexing processes selected source content to create embeddings and store vectors in Milvus.

With an empty EmbeddingConfig base_url, embedding requests travel through the authenticated IContext tunnel to local TEI on the Server host. With an explicit http:// or https:// base_url, requests go directly to the configured OpenAI-compatible endpoint or Ollama; they do not use the local embed listener. Requests derived from indexed source may disclose code content to an external provider. Review that provider's retention and access terms before selecting it.

## Windows binaries and updates

Windows SmartScreen or antivirus software may flag unsigned executables. The desktop package embeds frp, may request UAC approval to add a firewall rule, and supports self-updates. Before running a downloaded executable, verify that it came from the expected release source and compare any published checksums or signatures. For an auditable local build, inspect the source and use app/scripts/build.ps1.

## License

Copyright © 2026 Yatsuki Renka

This project is licensed under the GNU Affero General Public License v3.0 only (AGPL-3.0-only).
