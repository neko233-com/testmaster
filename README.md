# TestMaster Studio

A Maestro Studio-style mobile UI test studio, built with Go and [MyGo](https://github.com/egoist/mygo) native UI. The interface is GPU-drawn: no webview, no Bun, no TypeScript.

![TestMaster Studio](docs/preview.png)

## What it does

- **Mock device** — a simulated Pixel 8 / iPhone 15 running a small "Aurora Notes" app.
- **Record** — click any element in the live phone preview; TestMaster appends `tapOn`, `inputText` and assertion steps.
- **Inspector** — hierarchical element tree with ids, types and text; select an element to tap it or assert it is visible.
- **Flow editor** — edit the flow name, delete steps, add `launchApp`, clear the flow.
- **YAML export** — Maestro-compatible YAML, copied to the clipboard in one click.
- **Replay** — runs the flow in-memory, streaming step results and a PASS/FAIL summary to the console.
- **Device chrome** — Pixel punch-hole and iPhone Dynamic Island, light/dark theme aware.

The ADB bridge is stubbed in the sidebar (`adb not detected`); the mock runtime is the shipped driver.

## Quick start

```powershell
go tool mygo dev        # hot reload
go test ./...           # headless view + engine tests
go tool mygo vet        # go vet + native UI lifetime checks
go tool mygo build      # build/<os>-<arch>/
```

Generate the screenshots used above:

```powershell
$env:TESTMASTER_SHOT='1'; go test -run TestScreenshot ./...
```

## Flow format

```yaml
# Login smoke
appId: com.neko233.auroranotes
---
- launchApp
- tapOn: "Email"
- inputText: "qa@testmaster.dev"
- tapOn: "Password"
- inputText: "mygo-rocks"
- tapOn: "Sign in"
- assertVisible: "Inbox"
```

Selectors fall back to element ids when text is not unique:

```yaml
- tapOn:
    id: "signin"
```

## Code map

| File | Purpose |
|---|---|
| `main.go` | App state, native UI layout, recorder, flow runner |
| `model.go` | Flow/step model, YAML emitter, mock device and element tree |
| `main_test.go` | `ui.NewTester` view tests and screenshot generation |
| `model_test.go` | Flow execution, selector and YAML tests |

## Design constraints

- `ui.Element` is build-frame scoped; only plain data lives in `app`.
- All device mutations from the run worker go through `Window.Update`.
- Colors come from the theme tokens; only the simulated handset bezel is a constant.
- `go test ./...` and `go tool mygo vet` must pass before a build.

## Roadmap

- Real Android driver over ADB (`uiautomator dump`, `input tap`, `screencap`).
- Subflows, tags, CI runner.
- Flow import from YAML.
