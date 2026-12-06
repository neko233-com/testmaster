# TestMaster Studio

A Maestro Studio-class UI test studio in pure Go, drawn on the GPU with [MyGo](https://github.com/egoist/mygo) native UI. One studio and one CLI drive Android, iOS, Windows and Web targets — no webview, no Bun, no TypeScript, no cgo.

![TestMaster Studio](docs/preview.png)

## Why

Maestro Studio is great for mobile flows, but it stops at mobile. TestMaster aims to replace it for the whole test matrix:

- Android APKs from **any engine** — Unity, Cocos, Godot, Flutter, React Native, native. The driver talks ADB and `uiautomator`; it does not care how the app was built.
- Windows desktop apps — Win32, WinUI, Electron, Unity/Cocos/Godot players. UIAutomation for structure, GDI screen capture for pixels.
- Web games and WebGL builds — Chrome DevTools Protocol for DOM and real mouse/keyboard input, screenshot + OCR for canvas-only surfaces.
- iOS — Appium 2 / W3C WebDriver path.

If a target exposes no accessibility tree, the screenshot becomes the source of truth: OCR and point selectors keep the flow running.

## Supported drivers

| Driver | Target | Signals | Input |
|---|---|---|---|
| `adb` | Android phone/emulator, any APK | `uiautomator` XML + `screencap` PNG + Windows OCR fallback | tap, swipe, text, keys, launch/stop/clear |
| `appium` | iOS (and Android via UiAutomator2) | Appium page source + screenshots | W3C actions, text, back, launch/clear |
| `windows` | Any Windows app with a window | UIAutomation tree + window capture + OCR | click, drag, Unicode text, keys, launch/stop/focus |
| `web` | Chrome/Edge page, WebGL/canvas games | DOM + CDP screenshot + OCR | mouse, wheel, keyboard, navigation, launch/stop |

All drivers run the same Maestro-style YAML through the same runner, report format and CLI.

## Quick start

Requirements: Go 1.27+, Windows 10/11 for the Windows driver, Android SDK platform-tools for Android, and optionally the OpenSpec CLI 2.x for spec validation.

```powershell
go tool mygo dev                 # native hot reload while editing Go source
go test ./...                    # headless view, engine, YAML, drivers, CLI, API
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build -skip-installer # build/windows-amd64/ (WiX MSI built separately)
```

`go tool mygo dev` watches the project and rebuilds the native window on save. There is no separate web dev server and no browser shell.

### Install on Windows

Download `testmaster-studio-<version>-amd64.msi` from [Releases](https://github.com/neko233-com/testmaster/releases), double-click it, and follow the WiX wizard. It installs per-user under `%LOCALAPPDATA%\TestMaster Studio`; no admin rights are needed. The MSI is not code-signed yet, so Windows SmartScreen may ask for confirmation.

### Local cross-compilation (no GitHub Actions)

The repository intentionally has **no GitHub Actions**. MyGo is pure Go, so the release matrix is built on the developer machine with `CGO_ENABLED=0`:

```powershell
powershell -File scripts\build-all.ps1
# equivalent:
$env:CGO_ENABLED = '0'
go tool mygo build -skip-installer -platform windows/amd64,darwin/universal,linux/amd64
powershell -File scripts\build-wix.ps1
```

Outputs:

- `build/windows-amd64/TestMaster Studio.exe` + `testmaster-studio-<version>-amd64.msi` (WiX)
- `build/darwin-universal/TestMaster Studio.app` (DMG needs macOS)
- `build/linux-amd64/testmaster-studio` + `.deb` / `.rpm` / `.tar.gz`

Windows ships **only the WiX MSI**. NSIS is skipped on purpose (`-skip-installer`): it saves the NSIS download/build step, keeps the package to the release exe only, and avoids a second installer format. The MSI is per-user (`InstallScope=perUser`), installs under `%LOCALAPPDATA%\TestMaster Studio`, needs no elevation, and contains exactly one file plus the Start-menu shortcut. WiX is cached under `%LOCALAPPDATA%\TestMaster\wix314`, never in the repo. `scripts/check.ps1` is the local gate: gofmt, `go test`, `mygo vet`, native build with a 20 MB size budget. `Taskfile.yml` only orchestrates.

## Headless flows

Android:

```powershell
go run . run --driver adb --flow flows\android-settings-smoke.yaml `
  --device emulator-5554 --app com.android.settings --out artifacts

# engine-agnostic game APK: OCR + point only
go run . run --driver adb --flow flows\android-game-smoke.yaml `
  --device emulator-5554 --app com.egothystical.cornucobia --out artifacts
```

Windows:

```powershell
go run . run --driver windows --flow flows\windows-notepad-smoke.yaml `
  --win-process notepad.exe --out artifacts

# launch a specific executable
go run . run --driver windows --flow flows\my-app.yaml `
  --win-process MyApp.exe --win-path "C:\Apps\MyApp.exe" --out artifacts
```

Web:

```powershell
go run . run --driver web --flow flows\web-smoke.yaml `
  --web-url http://127.0.0.1:8899/web-smoke.html --out artifacts

# attach to an already-running debug Chrome
go run . run --driver web --flow flows\web-smoke.yaml `
  --web-url https://example.com/game --web-debug http://127.0.0.1:9222
```

iOS via Appium:

```powershell
go run . run --driver appium --appium http://127.0.0.1:4723 `
  --platform ios --app com.example.app --flow flows\login.yaml --out artifacts
```

Useful flags: `--device`, `--app`, `--adb`, `--shots=false`, `--include-tags`, `--exclude-tags`, `--chrome`, `--web-headless`, `--appium-caps`.

Every run writes `report.json`, JUnit `report.xml`, per-step screenshots and a failure screenshot; exit code `0` is PASS, `1` is a failed step or missing target.

## Flow format

A flow is a Maestro header plus a steps document:

```yaml
appId: com.example.notes
tags: [smoke, login]
---
- launchApp
- tapOn: "Email"
- inputText: "qa@testmaster.dev"
- tapOn:
    id: "com.example.notes:id/password"
- inputText: "mygo-rocks"
- tapOn: "Sign in"
- assertVisible: "Inbox"
- takeScreenshot: inbox
```

Supported commands: `launchApp`, `stopApp`, `clearState`, `tapOn`, `inputText`, `eraseText`, `assertVisible`, `assertNotVisible`, `swipe`, `scroll`, `scrollUntilVisible`, `back`, `pressKey`, `hideKeyboard`, `openLink`, `waitForAnimationToEnd`, `takeScreenshot`.

Maestro orchestration is supported in the importer: `tags`, `runFlow` (file or inline, with loop detection) and `repeat` (capped at 1000). Selectors resolve text → content-desc → resource id → point:

```yaml
- tapOn:
    point: "50.0%,72.5%"
```

## Vision + OCR

![Live device with node overlay](docs/preview-adb.png)

1. Select a device. TestMaster captures a screenshot and a hierarchy.
2. **Live / 实时** refreshes the screen; **Vision / 视觉** toggles node boxes.
3. Click anywhere on the phone. A node under the cursor wins and records its best selector; empty pixels record a point.
4. **Elements / 元素** lists the tree; **Tap element / 点击元素** and **Assert visible / 断言可见** record steps.
5. If `tapOn` or `assertVisible` misses in the node tree, the runner retries against OCR text on the screenshot. This is the path for Unity/Cocos/Godot surfaces, canvas, WebGL and WebView content with no semantics.

![Element inspector on a real device](docs/preview-adb-elements.png)

OCR uses the built-in Windows OCR engine (`Windows.Media.Ocr`) through PowerShell; no model download, no extra binary. Android OCR runs on the PC against the PNG, so the phone needs nothing.

### Real game APK proof

`flows/android-game-smoke.yaml` runs against [Cornucobia](https://github.com/etherealxx/cornucobia), a small open-source Godot 4 game. The APK exposes no useful resource ids and draws the whole menu into one surface; the flow only uses OCR and points:

```yaml
appId: com.egothystical.cornucobia
---
- launchApp
- assertVisible: { text: "Credits", timeout: 45000 }
- takeScreenshot: game-menu
- tapOn: { point: "46.3%,49.3%" }
- assertNotVisible: { text: "Credits", timeout: 15000 }
- takeScreenshot: game-play
```

Local result: **9/9 PASS**, 38.5 s, Android 15 emulator. The same flow structure works for Unity, Cocos, Godot or any APK that renders pixels; TestMaster never asks which engine built it.

![Game menu found by OCR](docs/game-menu.png)

![Gameplay after a point tap](docs/game-play.png)

## i18n

The UI is natively bilingual with MyGo catalogs:

- `locales/zh-Hans.json` is the source catalog; Chinese is the default and the verification language.
- `locales/en.json` is the English catalog.
- `go tool mygo generate` produces typed accessors in `locales/catalog_gen.go`.
- The top bar language button switches at runtime; the choice persists through MyGo's locale store.

`locales/catalog_test.go` pins Chinese strings; UI tests assert Chinese labels. English is kept catalog-complete but is not part of the acceptance gate.

## OpenSpec

Behavior is specified before it changes. `openspec/specs/` holds the current contract for `studio-ui`, `device-drivers`, `flow-engine`, `i18n` and `packaging`; new work starts as a change under `openspec/changes/`.

```powershell
openspec list                 # active changes
openspec validate --all       # changes + baseline specs
```

Artifacts are written in Chinese; OpenSpec headings and SHALL/MUST stay in English. The same contract is in `AGENTS.md`, including the 20+ subagent fan-out rule: capability-based slices, explicit file allowlists, no two writers on one file, reviewers read-only, verifiers run the acceptance command, and only the MainAgent integrates, commits and publishes.

## Local control API

The desktop app serves `http://127.0.0.1:8765` (tries 8765–8769). `--serve 127.0.0.1:8765` runs it headless. It binds localhost only; set `TESTMASTER_API_TOKEN` to require `Authorization: Bearer <token>`.

| Method | Path | Purpose |
|---|---|---|
| GET | `/v1/health` | adb path, devices, degraded status |
| GET | `/v1/devices` | device list |
| GET | `/v1/screenshot?serial=` | raw PNG screenshot |
| GET | `/v1/hierarchy?serial=` | JSON nodes with bounds |
| POST | `/v1/tap` | `{serial,x,y}` or `{serial,point:"50%,50%"}` |
| POST | `/v1/swipe` | `{serial,x1,y1,x2,y2,durationMs}` |
| POST | `/v1/input` | `{serial,text}` |
| POST | `/v1/key` | `{serial,key:"BACK"}` |
| POST | `/v1/ocr` | `{pngBase64}` or `{path}`; returns OCR lines |
| POST | `/v1/launch` | `{serial,appId}` |
| POST | `/v1/stop` | `{serial,appId}` |
| POST | `/v1/flow?serial=&appId=` | YAML body; runs and returns the JSON report |

This is the bridge for an external computer-use or vision agent: grab `/v1/screenshot`, decide a point, post `/v1/tap`.

## Code map

| File | Purpose |
|---|---|
| `main.go` | App state, native UI, recorder, mock/ADB run workers, live screen |
| `model.go` | Step/flow model, YAML emitter, mock device and element tree |
| `flow_yaml.go` | Maestro-style YAML importer, tags/runFlow/repeat |
| `adb.go` | ADB discovery/install, devices, screenshot, XML hierarchy, input |
| `adb_runner.go` | Android step execution, OCR fallback, JSON/JUnit reports |
| `appium.go`, `appium_runner.go` | Appium 2 W3C client and iOS/Android runner |
| `windows.go`, `windows_runner.go`, `windows_driver.ps1` | UIAutomation + capture + Unicode input + runner |
| `web.go`, `web_runner.go` | Chrome DevTools Protocol client and runner |
| `ocr*.go`, `ocr_windows.ps1` | Windows OCR engine bridge and fallback |
| `cli.go` | Headless multi-driver runner, `--devices`, `--install-adb`, `--serve` |
| `api.go` | Local HTTP control API |
| `locales/` | Chinese source catalog, English catalog, generated accessors |
| `flows/` | Runnable smoke flows for Android, a real Godot game, Windows and Web |
| `openspec/` | Baseline specs and active change artifacts |
| `packaging/wix/` | WiX MSI definition |
| `scripts/` | Local check, CGO_ENABLED=0 cross-build, WiX MSI, screenshots |

## Design constraints

- `ui.Element` is build-frame scoped; only plain data and stable handles live in `app`.
- Device/target state is mutated on the UI thread. Driver work runs off-thread and reports through `Window.Update`.
- Colors come from `c.Theme()`; the handset bezel is simulated hardware.
- Every list item and stateful control has a stable key.
- Release gate is local: `scripts/check.ps1` (gofmt + test + vet + build). No GitHub Actions.

## Known limits

- **iOS needs Appium + macOS/Xcode.** The repo ships the client and fake-server tests; it cannot start an iOS simulator on Windows.
- **Windows UIA needs a visible foreground window.** The driver raises the target before capture and input; minimized or secure desktop windows cannot be tested.
- **Windows `clearState` is stop + relaunch**, not a data wipe — generic Win32 has no sandbox to clear.
- **Web `assertVisible` on canvas relies on OCR.** Invisible DOM text is still matched through the DOM; pure WebGL pixels need OCR or point assertions.
- **Appium point assertions** are not implemented; use element selectors.
- **DMG creation needs macOS.** The `.app` bundle is cross-built locally; the disk image is skipped off macOS.
- **No cloud device farm.** Connect local USB devices, emulators, apps and browsers.

## Verified locally

| Target | Flow | Result |
|---|---|---|
| Android 15 emulator | `flows/android-settings-smoke.yaml` | 7/7 PASS |
| Android 15 emulator + Godot game APK | `flows/android-game-smoke.yaml` | 9/9 PASS, 38.5 s |
| Windows Notepad | `flows/windows-notepad-smoke.yaml` | 5/5 PASS |
| Web DOM + canvas | `flows/web-smoke.yaml` | 9/9 PASS |

Screenshots and reports live under `artifacts/` (git-ignored).
