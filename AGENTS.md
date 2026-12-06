# AGENTS.md — TestMaster Studio

Native MyGo UI app. The interface is Go code drawn by the GPU via `github.com/egoist/mygo/ui`. No HTML, JavaScript, webview, Bun or TypeScript.

## Commands

```powershell
go tool mygo dev                 # hot reload
go test ./...                    # headless view + engine + drivers + CLI + API
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build -skip-installer -max-size 20 # build/<os>-<arch>/ (no NSIS)
powershell -File scripts\check.ps1      # gofmt + test + vet + build (release gate)
powershell -File scripts\build-all.ps1  # CGO_ENABLED=0 cross-build + WiX MSI
powershell -File scripts\build-wix.ps1  # Windows WiX MSI only
powershell -File scripts\screenshots.ps1 # regenerate docs/preview*.png

openspec list                    # active changes
openspec validate --specs        # baseline spec check
openspec validate --all          # changes + specs

go run . run --driver adb --flow flows\android-settings-smoke.yaml --out artifacts
go run . run --driver adb --flow flows\android-game-smoke.yaml --device emulator-5554 --app com.egothystical.cornucobia --out artifacts
go run . run --driver windows --flow flows\windows-notepad-smoke.yaml --win-process notepad.exe --out artifacts
go run . run --driver web --flow flows\web-smoke.yaml --web-url http://127.0.0.1:8899/web-smoke.html --out artifacts
go run . run --driver appium --appium http://127.0.0.1:4723 --platform ios --app com.example.app --flow flows\login.yaml
go run . --serve 127.0.0.1:8765  # headless local control API
```

A task is done only when `go test ./...`, `go tool mygo vet` and `go tool mygo build -skip-installer -max-size 20` succeed. Never add GitHub Actions; releases are cross-built locally with `CGO_ENABLED=0`.

## OpenSpec

`openspec/` is the source of truth. `openspec/specs/` describes current behavior; `openspec/changes/<id>/` holds proposal, delta specs, design and tasks.

- New behavior starts as an OpenSpec change. Use `/openspec-propose` or write `openspec/changes/<id>/{proposal,design,tasks}.md` + `specs/<capability>/spec.md`.
- Artifacts are zh-CN; keep structural headings and SHALL/MUST in English.
- Implement tasks, tick checkboxes, run `openspec validate --all`, then archive with `/openspec-archive-change` or `openspec archive`.
- Baseline capabilities: `studio-ui`, `device-drivers`, `flow-engine`, `i18n`, `packaging`.
- Do not silently change behavior without updating the matching spec.

## Parallel development: 20+ subagents

Non-trivial work fans out to **20+ subagents by default**; the goal is speed without write conflicts.

- Split by capability and file allowlist, not by vague topic. Each subagent gets one `openspec/changes/<id>` (or one baseline spec), the exact files it may touch, and one acceptance command.
- Use 4–6 reviewer agents and 4–6 verifier agents in addition to implementation agents. Reviewers are read-only; verifiers run commands or inspect artifacts.
- No two writers touch the same file. The MainAgent/Organizer owns integration, conflict resolution, commits and pushes.
- Serial only for a one-file hotfix, an ordered migration, or work blocked on the single emulator/device.
- A subagent returns: diff summary, commands run, evidence paths, open risks. No agent pushes or publishes.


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
- `flows/` — runnable Android, real Godot game, Windows and Web smoke flows.
- `openspec/` — baseline specs and active change artifacts.
- `packaging/wix/TestMaster.wxs` — WiX MSI definition; build with `scripts/build-wix.ps1`.
- `scripts/` — local check, cross-build, WiX, screenshots.

Conventional Commits: `feat:`, `fix:`, `refactor:`, `chore:`.
