# AGENTS.md — TestMaster Studio

Native MyGo UI app. The interface is Go code drawn by the GPU via `github.com/egoist/mygo/ui`. No HTML, JavaScript, webview, Bun or TypeScript.

## Commands

```powershell
go tool mygo dev                 # hot reload
go test ./...                    # headless view + engine + CLI + API tests
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build               # build/<os>-<arch>/
$env:TESTMASTER_SHOT='1'; go test -run TestScreenshot ./...   # screenshots into build/
$env:TESTMASTER_SHOT='1'; go test -run TestADBScreenshot ./... # live-screen screenshots
go run . --devices               # adb device list
go run . run --flow flows/x.yaml --app com.example --out artifacts
go run . --install-adb           # download platform-tools into the user cache
go run . --serve 127.0.0.1:8765  # headless local control API
```

A task is done only when `go test ./...`, `go tool mygo vet` and `go tool mygo build` succeed.

## Rules

1. Only Go. Do not add React/Vue/Vite/npm or HTML entry points.
2. `ui.Element` lives for one build frame. Never store it in `app`, package variables, long-lived closures or goroutines. Store plain data and `ui.Handle` instead.
3. Every list item and stateful control gets a stable key: `ui.Row(c.Key(id))`, `ui.TextInput(c.Key(id), ...)`.
4. Mutating a collection while building it goes through `OnClick` / `OnChange`; do not use inline `Clicked()` for that.
5. Device state is mutated only on the UI thread. The flow worker uses `Window.Update` and a channel to wait for each step.
6. Flow/recording state belongs to `app`; the mock hierarchy is rebuilt from `mockDevice` every frame.
7. Use `c.Theme()` tokens for colors and spacing. The phone bezel is simulated hardware and stays constant.
8. Keep `.agents/skills/mygo-maintenance/` and follow it when changing UI code.
9. Do not change `mygo.json`'s `identifier` (`com.neko233.testmaster`) without being asked.
10. ADB commands run off the UI thread. Never block the view with `exec` or `uiautomator dump`.
11. Never commit `platform-tools`, screenshots, `artifacts/` or downloaded binaries; `.gitignore` owns them.

## Layout

- `main.go` — app struct, view composition, recorder, mock runner, ADB run worker, live vision surface.
- `model.go` — steps, flow YAML emitter, mock device, element tree.
- `adb.go` — adb discovery/install, devices, screenshot, uiautomator XML, input, selector logic.
- `adb_runner.go` — real-device execution, JSON/JUnit reports.
- `flow_yaml.go` — Maestro-style YAML importer.
- `cli.go` — headless runner, `--devices`, `--install-adb`, `--serve`.
- `api.go` — localhost control API for external computer-use/vision agents.
- `*_test.go` — view, engine, YAML, ADB XML, CLI end-to-end and API tests.

Conventional Commits: `feat:`, `fix:`, `refactor:`, `chore:`.
