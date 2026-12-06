# AGENTS.md — TestMaster Studio

Native MyGo UI app. The interface is Go code drawn by the GPU via `github.com/egoist/mygo/ui`. No HTML, JavaScript, webview, Bun or TypeScript.

## Commands

```powershell
go tool mygo dev                 # hot reload
go test ./...                    # headless view + engine tests
go tool mygo vet                 # go vet + native UI lifetime checks
go tool mygo build               # build/<os>-<arch>/
$env:TESTMASTER_SHOT='1'; go test -run TestScreenshot ./...   # screenshots into build/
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

## Layout

- `main.go` — app struct, view composition, recorder, runner, console.
- `model.go` — steps, YAML, mock device, element tree.
- `main_test.go` / `model_test.go` — verification.

Conventional Commits: `feat:`, `fix:`, `refactor:`, `chore:`.
