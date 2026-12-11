[English](Development-and-Building) · **简体中文**

# 开发与构建

## 仓库目录

- app/：Go 桌面版 Server、Client，以及 React/Vite Web UI。
- deploy/：Milvus、监控、exporter、Grafana 和 frp 模板。
- docker-compose.yml 与 docker-compose.cpu.yml：统一 GPU 和 CPU 服务栈。
- setup.ps1 与 setup.sh：启动和健康检查。
- docs/ 与 wiki/：双语文档。

不要提交生成数据、本地 .env、私钥、配对文件或构建产物。

## Go 检查

在 app/ 中执行：

~~~bash
gofmt -l .
go vet ./...
go test -count=1 ./...
~~~

gofmt -l . 不应输出文件名。测试覆盖配置迁移、Windows DPAPI、配对、发现、TLS 隧道选路、索引、更新和 headless 模式。

## Web 检查

在 app/web/ 中执行：

~~~bash
npm test
npm run check
npm run build
~~~

Web UI 包含 English 与简体中文语言包、语言和主题选择器、嵌入设置、仪表板、配对界面和客户端索引界面。

## Docker 检查

使用示例环境值验证两份服务定义：

~~~bash
docker compose config --quiet
docker compose -f docker-compose.yml -f docker-compose.cpu.yml config --quiet
~~~

在仓库根目录运行 exporter 测试：

~~~bash
python -m unittest discover -s deploy/monitor/exporter
~~~

## Windows 构建

使用 scripts/build.ps1 构建桌面安装产物。验证后保持 build 和 dist 清洁。Windows SmartScreen 或杀毒软件可能标记未签名本地构建；分发时使用项目的发布和签名流程。

## Headless 开发

Server 和 Client 接受 -headless 进行自动化。使用 -data 隔离测试状态，使用 -timeout 限制冒烟测试时长。配对导入导出可以在无窗口模式下执行。

## 文档与许可证

保持 English 和简体中文页面语义同步。项目 Copyright © 2026 Yatsuki Renka，采用 AGPL-3.0-only。第三方声明放在 NOTICE.md。
