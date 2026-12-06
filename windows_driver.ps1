param(
  [Parameter(Mandatory = $true)][ValidateSet('tree', 'shot', 'click', 'drag', 'type', 'key', 'launch', 'stop', 'focus')]
  [string]$Mode,
  [string]$Process = '',
  [string]$Title = '',
  [string]$Path = '',
  [string]$Arguments = '',
  [string]$TextB64 = '',
  [string]$Keys = '',
  [int]$X = 0,
  [int]$Y = 0,
  [int]$X2 = 0,
  [int]$Y2 = 0,
  [int]$DurationMs = 350,
  [string]$Out = ''
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes

Add-Type @"
using System;
using System.Runtime.InteropServices;
public class TestMasterWin32 {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr hWnd, IntPtr after, int x, int y, int cx, int cy, uint flags);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint pid);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint flags, int dx, int dy, uint data, UIntPtr extra);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(POINT p);
  [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
}
"@

[void][TestMasterWin32]::SetProcessDPIAware()

function Get-TargetWindow {
  $hwnd = [IntPtr]::Zero
  if ($Process -ne '') {
    $name = [System.IO.Path]::GetFileNameWithoutExtension($Process)
    $procs = @(Get-Process -Name $name -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 })
    if ($procs.Count -gt 0) {
      if ($Title -ne '') {
        $matched = $procs | Where-Object { $_.MainWindowTitle -like "*$Title*" } | Select-Object -First 1
        if ($matched) { $hwnd = $matched.MainWindowHandle }
      }
      if ($hwnd -eq [IntPtr]::Zero) { $hwnd = $procs[0].MainWindowHandle }
    }
  }
  if ($hwnd -eq [IntPtr]::Zero -and $Title -ne '') {
    $procs = @(Get-Process | Where-Object { $_.MainWindowHandle -ne 0 -and $_.MainWindowTitle -like "*$Title*" } | Select-Object -First 1)
    if ($procs.Count -gt 0) { $hwnd = $procs[0].MainWindowHandle }
  }
  if ($hwnd -eq [IntPtr]::Zero) { $hwnd = [TestMasterWin32]::GetForegroundWindow() }
  if ($hwnd -eq [IntPtr]::Zero) { throw 'no foreground window' }
  return $hwnd
}

function Get-WindowRect($hwnd) {
  $r = New-Object TestMasterWin32+RECT
  if (-not [TestMasterWin32]::GetWindowRect($hwnd, [ref]$r)) { throw 'GetWindowRect failed' }
  return $r
}

function Focus-Window($hwnd) {
  [void][TestMasterWin32]::ShowWindow($hwnd, 9)
  [void][TestMasterWin32]::BringWindowToTop($hwnd)
  [void][TestMasterWin32]::SetWindowPos($hwnd, [IntPtr](-1), 0, 0, 0, 0, 0x0003)
  [void][TestMasterWin32]::SetWindowPos($hwnd, [IntPtr](-2), 0, 0, 0, 0, 0x0003)
  [void][TestMasterWin32]::SetForegroundWindow($hwnd)
  $winPid = [uint32]0
  [void][TestMasterWin32]::GetWindowThreadProcessId($hwnd, [ref]$winPid)
  try {
    $shell = New-Object -ComObject WScript.Shell
    [void]$shell.AppActivate([int]$winPid)
  } catch {}
  Start-Sleep -Milliseconds 180
}

function Get-ElementValue($el) {
  try {
    $pattern = $null
    if ($el.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$pattern)) {
      return [string]$pattern.Current.Value
    }
  } catch {}
  return ''
}

function Walk-Element($el, $depth, [System.Collections.ArrayList]$list) {
  if ($list.Count -ge 2500 -or $el -eq $null) { return }
  try { $current = $el.Current } catch { return }
  $name = [string]$current.Name
  $value = Get-ElementValue $el
  $id = [string]$current.AutomationId
  $type = [string]$current.ControlType.ProgrammaticName
  if ($type -like 'ControlType.*') { $type = $type.Substring(12) }
  $r = $current.BoundingRectangle
  $enabled = [bool]$current.IsEnabled
  $offscreen = [bool]$current.IsOffscreen
  $focusable = [bool]$current.IsKeyboardFocusable
  $hasText = $name -ne '' -or $value -ne '' -or ($id -ne '' -and $type -notin @('Pane', 'Group', 'Custom'))
  if ($hasText -and -not $offscreen -and $r.Width -gt 0 -and $r.Height -gt 0) {
    [void]$list.Add([pscustomobject]@{
      name = $name
      value = $value
      id = $id
      type = $type
      x = [int][Math]::Floor($r.X)
      y = [int][Math]::Floor($r.Y)
      w = [int][Math]::Ceiling($r.Width)
      h = [int][Math]::Ceiling($r.Height)
      enabled = $enabled
      focusable = $focusable
      depth = $depth
    })
  }
  if ($depth -ge 24) { return }
  try {
    $child = [System.Windows.Automation.TreeWalker]::RawViewWalker.GetFirstChild($el)
    while ($child -ne $null) {
      Walk-Element $child ($depth + 1) $list
      if ($list.Count -ge 2500) { break }
      $child = [System.Windows.Automation.TreeWalker]::RawViewWalker.GetNextSibling($child)
    }
  } catch {}
}

function Send-Text([string]$text) {
  Set-Clipboard -Value $text
  Start-Sleep -Milliseconds 120
  [System.Windows.Forms.SendKeys]::SendWait('^v')
  Start-Sleep -Milliseconds 160
}

switch ($Mode) {
  'launch' {
    if ($Path -eq '') { throw 'launch needs -Path' }
    $psi = @{ FilePath = $Path }
    if ($Arguments -ne '') { $psi.ArgumentList = $Arguments }
    $p = Start-Process @psi -PassThru
    Start-Sleep -Milliseconds 1800
    $hwnd = [IntPtr]::Zero
    $name = [System.IO.Path]::GetFileNameWithoutExtension($Path)
    for ($i = 0; $i -lt 20 -and $hwnd -eq [IntPtr]::Zero; $i++) {
      $win = @(Get-Process -Name $name -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1)
      if ($win.Count -gt 0) { $hwnd = [IntPtr]$win[0].MainWindowHandle; break }
      Start-Sleep -Milliseconds 250
    }
    if ($hwnd -ne [IntPtr]::Zero) { Focus-Window $hwnd }
    [pscustomobject]@{ pid = $p.Id; hwnd = [int64]$hwnd } | ConvertTo-Json -Compress
  }
  'focus' {
    $hwnd = Get-TargetWindow
    Focus-Window $hwnd
    [pscustomobject]@{ ok = $true; hwnd = [int64]$hwnd } | ConvertTo-Json -Compress
  }
  'tree' {
    $hwnd = Get-TargetWindow
    $r = Get-WindowRect $hwnd
    $root = [System.Windows.Automation.AutomationElement]::FromHandle($hwnd)
    $list = New-Object System.Collections.ArrayList
    Walk-Element $root 0 $list
    $procName = ''
    try { $procName = (Get-Process -Id $root.Current.ProcessId).ProcessName } catch {}
    [pscustomobject]@{
      title = [string]$root.Current.Name
      process = $procName
      pid = [int]$root.Current.ProcessId
      hwnd = [int64]$hwnd
      x = $r.Left
      y = $r.Top
      width = $r.Right - $r.Left
      height = $r.Bottom - $r.Top
      elements = @($list)
    } | ConvertTo-Json -Depth 5 -Compress
  }
  'shot' {
    if ($Out -eq '') { throw 'shot needs -Out' }
    $hwnd = Get-TargetWindow
    Focus-Window $hwnd
    $r = Get-WindowRect $hwnd
    $w = $r.Right - $r.Left
    $h = $r.Bottom - $r.Top
    if ($w -le 0 -or $h -le 0) { throw 'window has no visible area' }
    $bmp = New-Object System.Drawing.Bitmap $w, $h
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($r.Left, $r.Top, 0, 0, $bmp.Size)
    $g.Dispose()
    $bmp.Save($Out, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    [pscustomobject]@{ path = $Out; width = $w; height = $h; x = $r.Left; y = $r.Top } | ConvertTo-Json -Compress
  }
  'click' {
    $hwnd = Get-TargetWindow
    Focus-Window $hwnd
    [void][TestMasterWin32]::SetCursorPos($X, $Y)
    Start-Sleep -Milliseconds 60
    [TestMasterWin32]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 50
    [TestMasterWin32]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
    [pscustomobject]@{ ok = $true; x = $X; y = $Y } | ConvertTo-Json -Compress
  }
  'drag' {
    $hwnd = Get-TargetWindow
    Focus-Window $hwnd
    $steps = [Math]::Max(8, [int]($DurationMs / 25))
    [void][TestMasterWin32]::SetCursorPos($X, $Y)
    [TestMasterWin32]::mouse_event(0x0002, 0, 0, 0, [UIntPtr]::Zero)
    for ($i = 1; $i -le $steps; $i++) {
      $nx = [int]($X + ($X2 - $X) * $i / $steps)
      $ny = [int]($Y + ($Y2 - $Y) * $i / $steps)
      [void][TestMasterWin32]::SetCursorPos($nx, $ny)
      Start-Sleep -Milliseconds ([Math]::Max(1, [int]($DurationMs / $steps)))
    }
    [TestMasterWin32]::mouse_event(0x0004, 0, 0, 0, [UIntPtr]::Zero)
    [pscustomobject]@{ ok = $true } | ConvertTo-Json -Compress
  }
  'type' {
    $hwnd = Get-TargetWindow
    $text = [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($TextB64))
    Set-Clipboard -Value $text
    Start-Sleep -Milliseconds 120
    Focus-Window $hwnd
    [System.Windows.Forms.SendKeys]::SendWait('^v')
    Start-Sleep -Milliseconds 160
    [pscustomobject]@{ ok = $true; length = $text.Length } | ConvertTo-Json -Compress
  }
  'key' {
    $hwnd = Get-TargetWindow
    Focus-Window $hwnd
    [System.Windows.Forms.SendKeys]::SendWait($Keys)
    [pscustomobject]@{ ok = $true; keys = $Keys } | ConvertTo-Json -Compress
  }
  'stop' {
    if ($Process -ne '') {
      $name = [System.IO.Path]::GetFileNameWithoutExtension($Process)
      Get-Process -Name $name -ErrorAction SilentlyContinue | Stop-Process -Force
    } else {
      $hwnd = Get-TargetWindow
      $pid2 = [int]([System.Windows.Automation.AutomationElement]::FromHandle($hwnd).Current.ProcessId)
      Stop-Process -Id $pid2 -Force -ErrorAction SilentlyContinue
    }
    [pscustomobject]@{ ok = $true } | ConvertTo-Json -Compress
  }
}
