[English](Configuration-Reference) · **简体中文**

# 配置参考

设置保存在各应用数据目录下的 server.json 和 client.json。Windows 上，密钥字段写入磁盘前会受到保护。加载时会为缺失字段补充默认值，以兼容旧配置和旧配对文件。

## Server 默认值

| 设置 | 默认值 |
| --- | --- |
| language | system |
| theme | system |
| gateway_port | 27200 |
| lan_enabled | true |
| discovery_port | 27201 |
| Milvus 目标 | 127.0.0.1:19530 |
| embedding 目标 | 127.0.0.1:8081 |
| Prometheus 目标 | 127.0.0.1:9090 |
| Grafana 目标 | 127.0.0.1:3000 |

## Client 默认值

| 设置 | 默认值 |
| --- | --- |
| language | system |
| theme | system |
| auto_update | true |
| auto_repair_enabled | true |
| discovery_port | 27201 |
| visitor_port | 27210 |
| Milvus 监听器 | 19530，启用 |
| embedding 监听器 | 8081，启用 |
| Grafana 监听器 | 3000，禁用 |

language 接受 system、en、zh-CN。system 跟随操作系统或浏览器语言。theme 接受 Light、Dark、System。

## EmbeddingConfig

Server 和 Client 都提供相同结构：

| 字段 | 默认值与行为 |
| --- | --- |
| provider | OpenAI |
| api_key | local-tei，静态受保护 |
| model | papr-embed-code-1-0.6b |
| batch_size | 64 |
| custom_extensions | .mjs,.cjs,.mts,.cts |
| mcp_package | @zilliz/claude-context-mcp@0.1.16 |
| base_url | 空值，通过本地 TEI 隧道路由 |

显式 base_url 必须使用 http:// 或 https://。空值会把 OPENAI_BASE_URL 设置为 `http://127.0.0.1:<embedPort>/v1`，并需要本地 embed 监听器。显式 URL 会直接传给 OpenAI 兼容端点或 Ollama，不需要该监听器。

## 密钥字段

Relay token、STCP secret key、Milvus password、embedding API key 和私钥属于密钥字段。Windows 使用 DPAPI 保护已保存配置。配对文件是传输文件，载荷包含凭据；不要放入共享存储。

## 端口表

| 名称 | 端口 | 范围 |
| --- | ---: | --- |
| Gateway | 27200/TCP | 局域网网关 |
| Discovery | 27201/UDP | 局域网发现 |
| Milvus | 19530/TCP | 默认回环 |
| TEI | 8081/TCP | 默认回环 |
| Prometheus | 9090/TCP | 默认回环 |
| Grafana | 3000/TCP | 可选，默认回环 |
| Client visitor | 27210/TCP | 回环 |
