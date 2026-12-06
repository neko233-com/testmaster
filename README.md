# TestMaster Studio

A Maestro Studio-class mobile UI test studio, written in Go and drawn with [MyGo](https://github.com/egoist/mygo) native UI. The whole interface is GPU-drawn: no webview, no Bun, no TypeScript.

[![CI](https://github.com/neko233-com/testmaster/actions/workflows/ci.yml/badge.svg)](https://github.com/neko233-com/testmaster/actions/workflows/ci.yml)

![TestMaster Studio](docs/preview.png)

## What it does

- **Real Android devices over ADB** — discover phones, mirror `screencap` PNGs into the handset frame, dump `uiautomator` hierarchies, tap by node or coordinate, type, swipe, scroll, press keys and launch apps.
- **Vision control** — the live screenshot is the control surface. Uiautomator bounds are drawn over it; a click snaps to the smallest node under the cursor and records a stable `text` / `id` selector, or a `point` selector when the UI has no semantics.
- **Recorder** — taps, field input, assertions and visual point taps become Maestro-style steps in the active flow.
- **Inspector** — real node tree with class, text, content-desc, resource id and bounds; tap a node or turn it into an `assertVisible` step.
- **Flow workbench** — edit names, delete steps, import/save YAML, copy YAML, replay with per-step console output and a PASS/FAIL result.
- **Two runtimes** — the built-in Aurora Notes mock for offline demos, and the ADB runtime for real phones.
- **Reports** — every real-device run writes `report.json`, JUnit `report.xml`, per-step screenshots and a failure screenshot.
- **Headless CI runner** — one executable runs a flow, prints results and exits non-zero on failure.
- **Local control API** — a localhost HTTP bridge for external computer-use / vision agents: screenshot, hierarchy, tap, swipe, input and flow execution.
- **ADB bootstrap** — installs Google's platform-tools into the user cache if `adb` is missing; no binary is committed.

The mock runtime stays useful without a phone. The ADB runtime is the production path.

## Quick start

Requirements: Windows 10/11, Go 1.27+, an Android phone with USB debugging.

```powershell
go tool mygo dev                 # hot reload
go test ./...                    # headless view + engine + CLI + API tests
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build               # build/<os>-<arch>/
```

Install ADB without opening the app:

```powershell
go run . --install-adb
```

Connect a phone, authorize the RSA prompt, then:

```powershell
go run . --devices
```

In the app: sidebar → **ADB** → tap the phone → set the app id → **Launch** or **Run flow**.

## Headless flows

```powershell
TestMaster Studio.exe run `
  --flow flows/login.yaml `
  --device R58M12345 `
  --app com.example.notes `
  --out artifacts
```

- `--flow` Maestro-style YAML; `--device` optional when one phone is attached.
- `--app` overrides the flow `appId` for `launchApp`.
- `--out` receives `report.json`, JUnit `report.xml` and screenshots.
- Exit code is `0` for PASS, `1` for a failed step or missing device.
- `--shots=false` skips screenshots.

List devices and serve the API without the UI:

```powershell
TestMaster Studio.exe --devices
TestMaster Studio.exe --serve 127.0.0.1:8765
```

## Flow format

A flow is a header document plus a steps document:

```yaml
# Login smoke
appId: com.example.notes
---
- launchApp
- tapOn: "Email"
- inputText: "qa@testmaster.dev"
- tapOn:
    id: "com.example.notes:id/password"
- inputText: "mygo-rocks"
- tapOn: "Sign in"
- assertVisible: "Inbox"
```

Selectors fall back from unique text → unique content-desc → resource id → visual point:

```yaml
- tapOn:
    point: "50.0%,72.5%"
```

Supported commands: `launchApp`, `tapOn`, `inputText`, `eraseText`, `assertVisible`, `assertNotVisible`, `swipe`, `scroll`, `back`, `pressKey`, `waitForAnimationToEnd`, `takeScreenshot`. The YAML importer accepts scalar or mapping forms for selectors.

## Vision control

![Live device with node overlay](docs/preview-adb.png)

1. Select an ADB device. The app captures a screenshot and a `uiautomator` hierarchy.
2. **Live** refreshes the screen; **Vision** toggles node boxes.
3. Click anywhere on the phone. If a node is under the cursor, TestMaster taps its center and records its best selector; otherwise it taps the exact pixel and records `point`.
4. The **Elements** tab shows the hierarchy; **Tap element** and **Assert visible** record the same way.
5. **Refresh** re-captures both signals; a failed capture keeps the last good frame and shows the error.

This is the practical loop for apps with custom drawing, games or WebView content where resource ids are missing: the screenshot is the ground truth, the hierarchy is an optional accelerator.

![Element inspector on a real device](docs/preview-adb-elements.png)

## Local control API

The desktop app exposes `http://127.0.0.1:8765` (it tries 8765–8769). The CLI can run it headless with `--serve`. Bind is localhost only. Set `TESTMASTER_API_TOKEN` to require `Authorization: Bearer <token>`.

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
| POST | `/v1/launch` | `{serial,appId}` |
| POST | `/v1/stop` | `{serial,appId}` |
| POST | `/v1/flow?serial=&appId=` | YAML body; runs and returns the JSON report |

Example: an external vision agent grabs `/v1/screenshot`, decides a coordinate, then posts `/v1/tap` with `point`.

## Reports

`report.json`:

```json
{
  "flow": "Login smoke",
  "appId": "com.example.notes",
  "device": "R58M12345",
  "status": "PASS",
  "passed": 7,
  "failed": 0,
  "durationMs": 8421,
  "steps": [
    {"index": 1, "kind": "launchApp", "ok": true, "message": "launchApp · com.example.notes", "durationMs": 1204}
  ]
}
```

JUnit XML is written next to it for CI test reporters. Screenshots are `step-*.png`; a failed step also writes `failure-NN.png`.

## Code map

| File | Purpose |
|---|---|
| `main.go` | App state, native UI, recorder, mock/ADB run workers, live screen |
| `model.go` | Step/flow model, YAML emitter, mock device and element tree |
| `adb.go` | ADB discovery/install, devices, screenshot, XML hierarchy, input, selectors |
| `adb_runner.go` | Real-device step execution, JSON/JUnit reports, swipe vectors |
| `flow_yaml.go` | Maestro-style YAML importer |
| `cli.go` | Headless runner, `--devices`, `--install-adb`, `--serve` |
| `api.go` | Local HTTP control API |
| `*_test.go` | View, engine, YAML, ADB XML, CLI end-to-end and API tests |

## Design constraints

- `ui.Element` is build-frame scoped; only plain data and stable handles live in `app`.
- Device state is mutated on the UI thread. ADB work runs off-thread and reports through `Window.Update`.
- Mock state belongs to `app`; the mock hierarchy is rebuilt every frame.
- Colors come from `c.Theme()`; the handset bezel is simulated hardware and stays constant.
- `go test ./...`, `go tool mygo vet` and `go tool mygo build` must pass before a release.

## Limits

- **Android only for real devices.** iOS is the mock iPhone chrome; a real iOS driver needs macOS/Xcode and is not shipped.
- **No OCR or ML vision.** “Vision” means screenshot + uiautomator bounds + point selectors. Canvas/WebView nodes without semantics use coordinates.
- **No cloud device farm.** Connect local USB devices or an already-running emulator.
- **Maestro subset.** Subflows, tags, `runFlow`, `repeat` and JavaScript conditions are not implemented yet.

## Roadmap

- iOS simulator driver on macOS.
- OCR fallback for canvas/WebView labels.
- Flow tags, subflows and parallel device runs.
- Recorded video and trace viewer.
