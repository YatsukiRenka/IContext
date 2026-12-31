[English](Troubleshooting) · **简体中文**

# 故障排除

## Docker 无法启动

先检查 Docker Desktop 和 docker compose：

~~~bash
docker compose config
docker compose -f docker-compose.yml -f docker-compose.cpu.yml config
~~~

没有受支持的 NVIDIA runtime 时使用 CPU 覆盖。嵌入由显式 OpenAI 兼容 base_url 提供时使用 -ExternalEmbed。修改应用设置前先检查容器健康状态。

## Milvus 或 TEI 不健康

检查容器日志，但不要打印包含凭据的环境值。确认 Milvus 可通过 127.0.0.1:19530 访问，TEI 可通过 127.0.0.1:8081 访问。确认模型可以下载或已存在于 TEI 缓存。修正配置后只重启受影响的服务。

## 端口已被占用

Server 和 Client 会报告监听器冲突。检查 TCP 27200、UDP 27201、TCP 19530、TCP 8081、TCP 9090、TCP 3000 或 TCP 27210 的占用进程。停止冲突进程或修改对应设置，再重启受影响的应用。

## Client 找不到 Server

确认两台设备位于同一局域网，主机防火墙允许 UDP 27201，且 Server 已启用局域网访问。托管网络可能阻止广播；使用网关端口 27200 添加手动 LAN 地址。LAN 仍失败时，先检查证书配对，再考虑启用中继。

## TLS 或配对失败

更改 Server 身份、relay 设置或 Milvus 凭据后重新导出 .icontext-pair 文件，并在 Client 导入。确认文件传输时没有截断或修改。不要手工编辑证书或私钥。检查 Server 客户端注册表和 Client server ID。

## Relay 路径离线

确认 frps 正在配置的 bind 端口监听，两端都能访问它，且 token 与 STCP secret key 匹配。确认 Server 已启用 relay，Client 导入的配对文件包含 relay 设置。若目标是 LAN-only，则禁用 relay，改为验证手动地址或发现地址。

## 嵌入请求失败

使用本地 TEI 时保持 base_url 为空，并确认 Client embed 监听器在 8081 启用。使用 OpenAI 兼容 API 或 Ollama 时设置显式 http:// 或 https:// base_url，不需要本地 embed 监听器。检查 provider、model、batch size、API key 和网络策略。过时的 OPENAI_BASE_URL 常表示旧监听器设置或旧配对文件仍在生效。

## 索引不完整

打开 Client 索引状态，查看失败文件夹和错误详情，再运行自动修复。检查文件权限、路径可用性、扩展名过滤器和嵌入健康状态。修复运行期间不要修改文件夹。底层错误修好后再重新索引。

## Windows 更新或启动警告

健康检查更新会保留失败详情并支持回滚。SmartScreen 或杀毒软件阻止新构建二进制时，确认来源和哈希，检查本地签名策略，并在可用时使用可信发布产物。

## 从系统托盘重新打开窗口有短暂加载

为降低后台空闲内存占用，IContext 在系统托盘空闲 15 秒后会回收 WebView2 窗口。重新打开会创建新窗口，约需 0.5–1.5 秒。WebView2 启动失败为非致命错误，检查或修复 WebView2 运行时期间后台网关和客户端服务仍会在托盘保持运行。

## Headless 模式立即退出

Headless 入口需要 -headless。使用非负时长的 -timeout、-data 指定便携数据目录，并且不要提供位置参数。检查 stderr 中的校验错误，再检查服务健康状态。
