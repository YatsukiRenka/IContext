[English](Remote-Relay-with-frp) · **简体中文**

# 使用 frp 远程中继

中继是可选功能。当 Client 与 Server 位于无法直连的网络时使用。LAN-only 部署保持 relay 禁用，不需要 frps 主机。

## 角色

- frps 运行在可访问的中继主机，用 token 认证 frp 客户端。
- IContext Server 为本地网关运行 frp STCP proxy。
- IContext Client 运行 STCP visitor，并把本地 visitor 绑定到 127.0.0.1:27210。
- proxy 与 visitor 必须使用相同的 STCP secret key。frp token 用于认证每条 frp 控制连接。

## 1. 准备 frps

把 deploy/frp/frps.toml.example 复制到中继主机并设置高强度 token。不要把 token 放进源码控制或日志。frps bind 端口填写在 Server relay 设置中，与 IContext 网关端口 27200 分开。

配置形状示例：

~~~toml
bindPort = 7000

[auth]
method = "token"
token = "replace-with-a-random-token"
~~~

以中继主机实际安装的 frp 版本和语法为准。使用主机防火墙限制 frps bind 端口，只允许预期的 Client 和 Server 网络访问。

## 2. 配置 Server

在 Server relay 设置中启用 relay，并填写：

- frps 地址和端口。
- frp token。
- STCP secret key。
- 可选 proxy name，默认值为 icontext-gateway。

Server 通过 STCP proxy 发布本地网关。proxy 后端仍位于 Server 本地，不会成为公开 TCP 监听器。

## 3. 配对 Client

完成 relay 设置后重新导出 .icontext-pair 文件，并在 Client 导入。配对文件携带 relay 地址、token、STCP secret 和 proxy name，Client 据此创建匹配的 STCP visitor。

Server 禁用 relay 时，导出文件记录 relay.enabled: false，relay 字段为空。Client 会跳过 frp，使用 LAN 发现或手动地址。

## 4. 验证路径

1. 启动 frps，确认两端的控制连接都能接受。
2. 启动 Server，确认 relay 状态为 running。
3. 启动 Client，确认 visitor 绑定 127.0.0.1:27210。
4. 确认只有 LAN 不可用或健康检查失败时 Client 才报告 relay 路径。
5. 恢复 LAN 连通性，确认路径管理器升级到 LAN；旧 relay 流空闲 5 秒后排空。

## 安全说明

STCP 可避免后端出现在普通 TCP 扫描中，但 token 和 secret key 仍需足够强。轮换时修改 Server relay 设置，重新生成配对文件，并在每个 Client 导入。不要把凭据提交到 Git 中的 frps 配置。
