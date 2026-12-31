# Vendored Wails v3.1.0 Runtime Subset

This nested module replaces `github.com/wailsapp/wails/v3 v3.1.0` via the
version-scoped `replace` directive in `app/go.mod`.

## Upstream Provenance

- Module: `github.com/wailsapp/wails/v3`
- Version: `v3.1.0`
- `app/go.sum` module checksum: `h1:ld0AXSicXiTTsIvmTq3qNn9FzCP8vIHRSJdkRLgaAo8=`
- `app/go.sum` `go.mod` checksum: `h1:tzDY3W1jzN3ksSqfGalTt7K3PwnGfIqtl+IgIXlXz0I=`
- `../patches/wails-v3.1.0.patch` SHA-256: `a90eace009b0f45679115b8f1a4da039a20100d3fa6a9554880abe156924d9d0`
- `../patches/wails-v3.1.0-integration.patch` SHA-256: `9518897c80d2e69479a98bc467fc92b6d46849cf5288f81fc436a88f214b4a44`

## Runtime Snapshot Boundary

Copied from the Go module cache (`github.com/wailsapp/wails/v3@v3.1.0`):

- Root metadata and license: `go.mod`, `go.sum`, `LICENSE`
- Nested licenses: `internal/go-common-file-dialog/LICENSE`, `internal/webview2/webviewloader/LICENSE`
- Runtime source across build tags (`.go`, `.h`, `.m`, `.c`, `.s`, `.js`, `.png`, `.ico`, `.html`, `.txt`), excluding tests, docs, CLI tooling, examples, and templates:
  - `pkg/`: `application` (with `assets/`), `errs`, `events`, `icons`, `mac`, `updater` (with `assets/`), `w32`
  - `internal/`: `assetserver` (with `defaults/`, `bundledassets`, `webview`), `browser`, `buildguard`, `capabilities`, `dbus/menu`, `dbus/notifier`, `debounce`, `debug`, `devruntime`, `fileexplorer`, `git`, `go-common-file-dialog/cfd`, `hash`, `lo`, `mailbox`, `operatingsystem`, `optional`, `runtime`, `signal`, `sliceutil`, `tint`, `userpaths`, `uuid`, `version`
  - `internal/webview2/`: `internal/w32`, `pkg/combridge`, `pkg/doublecall`, `pkg/edge`, `webviewloader`

## Applied Patches

1. `../patches/wails-v3.1.0.patch`: normalized module-relative copy of the base lifecycle reclamation patch (explicit COM `Close()` and `Release()` calls, `MenuBarTheme.Destroy()`, mutex-protected `SetBackgroundColour` brush cache, non-fatal window/WebView2 creation errors, and binding/event cancellation cleanup on `markAsDestroyed()`).
2. `../patches/wails-v3.1.0-integration.patch`:
   - Updates `setupChromiumConfigError` comments to reflect non-fatal initial and recovery error handling.
   - Consolidates window binding and event canceller teardown into one idempotent `(*WebviewWindow).releaseWindowResources()` helper shared by `markAsDestroyed()` and `destroy()`.
   - Dispatches the 3-second `visibilityTimeout` fallback onto the GUI thread with a generation guard and window/controller lifetime checks (`cancelVisibilityTimeout()` / `handleVisibilityTimeout()`).
   - Detaches or replaces native menu background brushes before calling `(*w32.MenuBarTheme).Destroy()` in `updateTheme()` and `destroy()`.
   - Emits `events.Common.WindowRuntimeReady` in `wails:runtime:ready` only after setting `runtimeLoaded = true` and draining `pendingJS`.

## Formatting Normalization

After applying both patches, `gofmt -w third_party/wails-v3` normalizes upstream formatting so repository-wide `gofmt -l` checks pass cleanly. Formatting normalization is kept separate from the behavioral patches above.

## Verification Procedure

From the `app/` directory:

```powershell
go list -m -json github.com/wailsapp/wails/v3
go list -deps ./cmd/icontext-server ./cmd/icontext-client
gofmt -l cmd internal scripts web third_party
go vet ./...
go test -count=1 ./...
```

On Windows, run an isolated native smoke check with a dedicated test identity and data directory confirming minimized startup spawns zero WebView2 processes, repeated open/close/reclaim cycles reclaim WebView2 cleanly and keep bindings working, hidden probe reclamation succeeds, and invalid browser paths fail non-fatally.
