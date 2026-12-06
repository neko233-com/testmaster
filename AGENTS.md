# AGENTS.md — TestMaster Studio

Native MyGo UI app. The interface is Go code drawn by the GPU via `github.com/egoist/mygo/ui`. No HTML, JavaScript, webview, Bun or TypeScript.

## Commands

```powershell
go tool mygo dev                 # hot reload
go test ./...                    # headless view + engine + drivers + CLI + API
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build               # build/<os>-<arch>/
powershell -File scripts\check.ps1      # gofmt + test + vet + build (release gate)
powershell -File scripts\build-all.ps1  # CGO_ENABLED=0: windows/amd64 + darwin/universal + linux/amd64
powershell -File scripts\screenshots.ps1 # regenerate docs/preview*.png

go run . run --driver adb --flow flows\android-settings-smoke.yaml --out artifacts
go run . run --driver windows --flow flows\windows-notepad-smoke.yaml --win-process notepad.exe --out artifacts
go run . run --driver web --flow flows\web-smoke.yaml --web-url http://127.0.0.1:8899/web-smoke.html --out artifacts
go run . run --driver appium --appium http://127.0.0.1:4723 --platform ios --app com.example.app --flow flows\login.yaml
go run . --serve 127.0.0.1:8765  # headless local control API
```

A task is done only when `go test ./...`, `go tool mygo vet` and `go tool mygo build` succeed. Never add GitHub Actions; releases are cross-built locally with `CGO_ENABLED=0`.

## Rules

1. Only Go. Do not add React/Vue/Vite/npm, HTML entry points, or a webview.
2. `ui.Element` lives for one build frame. Never store it in `app`, package variables, long-lived closures or goroutines. Store plain data and `ui.Handle` instead.
3. Every list item and stateful control gets a stable key: `ui.Row(c.Key(id))`, `ui.TextInput(c.Key(id), ...)`.
4. Mutating a collection while building it goes through `OnClick` / `OnChange`; do not use inline `Clicked()` for that.
5. Device/target state is mutated only on the UI thread. Runners use `Window.Update` and a channel to wait for each step.
6. Flow/recording state belongs to `app`; the mock hierarchy is rebuilt from `mockDevice` every frame.
7. Use `c.Theme()` tokens for colors and spacing. The phone bezel is simulated hardware and stays constant.
8. Keep `.agents/skills/mygo-maintenance/` and follow it when changing UI code.
9. Do not change `mygo.json`'s `identifier` (`com.neko233.testmaster`) without being asked.
10. ADB, UIAutomation, CDP and Appium work runs off the UI thread. Never block the view with `exec`, `uiautomator dump` or a network call.
11. Never commit `platform-tools`, screenshots, `artifacts/`, `build/` or downloaded binaries; `.gitignore` owns them.

## i18n

- Source catalog: `locales/zh-Hans.json` (Chinese is the default and the verification language).
- English catalog: `locales/en.json`.
- After editing catalogs run `go tool mygo generate`; typed accessors are `locales/*.go`.
- UI text goes through `locales.X()`; do not hardcode new English labels in `main.go`.
- Tests assert Chinese labels. English is catalog-complete but not the acceptance gate.

## Layout

- `main.go` — app struct, view composition, recorder, mock/ADB run workers, live vision surface.
- `model.go` — steps, flow YAML emitter, mock device, element tree.
- `flow_yaml.go` — Maestro-style YAML importer, tags/runFlow/repeat.
- `adb.go` — adb discovery/install, devices, screenshot, uiautomator XML, input, selector logic.
- `adb_runner.go` — Android execution, OCR fallback, JSON/JUnit reports.
- `appium.go`, `appium_runner.go` — Appium 2 W3C client and iOS/Android runner.
- `windows.go`, `windows_runner.go`, `windows_driver.ps1` — UIAutomation + capture + Unicode input + runner.
- `web.go`, `web_runner.go` — Chrome DevTools Protocol client and runner.
- `ocr*.go`, `ocr_windows.ps1` — Windows OCR bridge and screenshot fallback.
- `cli.go` — headless multi-driver runner, `--devices`, `--install-adb`, `--serve`.
- `api.go` — localhost control API for external computer-use/vision agents.
- `locales/` — Chinese source catalog, English catalog, generated accessors.
- `flows/` — runnable Android, Windows and Web smoke flows.

Conventional Commits: `feat:`, `fix:`, `refactor:`, `chore:`.
