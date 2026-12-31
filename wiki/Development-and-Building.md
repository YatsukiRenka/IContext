**English** · [简体中文](Development-and-Building-zh-CN)

# Development and Building

## Repository areas

- app/ — Go desktop Server and Client plus the React/Vite web UI.
- app/third_party/wails-v3 and app/third_party/patches/ — patched Wails v3.1.0 runtime for explicit COM/GDI cleanup and non-fatal WebView2 initialization errors.
- deploy/ — Milvus, monitoring, exporter, Grafana, and frp templates.
- docker-compose.yml and docker-compose.cpu.yml — unified GPU and CPU service stacks.
- setup.ps1 and setup.sh — bootstrap and health verification.
- docs/ and wiki/ — bilingual documentation.

Do not commit generated data, local .env files, private keys, pairing files, or build output.

## Go checks

Run from app/:

~~~bash
gofmt -l cmd internal scripts third_party
go vet ./...
go test -count=1 ./...
~~~

gofmt should produce no filenames across app/ Go sources, including the bundled Wails runtime. Tests cover configuration migration, DPAPI behavior on Windows, pairing, discovery, TLS tunnel selection, indexing, updates, desktop lifecycle, and headless mode.

## Web checks

Run from app/web/:

~~~bash
npm test
npm run check
npm run build
~~~

The web UI includes English and Simplified Chinese locales, language and theme selectors, embedding settings, dashboards, pairing screens, and client indexing views.

## Docker checks

Validate both service definitions with sample environment values:

~~~bash
docker compose config --quiet
docker compose -f docker-compose.yml -f docker-compose.cpu.yml config --quiet
~~~

Run exporter tests from the repository root:

~~~bash
python -m unittest discover -s deploy/monitor/exporter
~~~

## Windows build

Use scripts/build.ps1 for the packaged desktop binaries. Keep build and dist clean after verification. Windows SmartScreen or antivirus can flag unsigned local builds; use the project's release and signing process for distribution.

## Headless development

Server and Client accept -headless for automation. Use -data to isolate test state and -timeout to bound a smoke test. Pairing export/import can be exercised without opening a window.

## Documentation and license

Keep English and Simplified Chinese pages synchronized in meaning. The project is Copyright © 2026 Yatsuki Renka and licensed under AGPL-3.0-only. Third-party notices belong in NOTICE.md.
