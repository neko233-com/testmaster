# Device Drivers Specification

## Purpose

定义四类执行目标的能力边界、截图与 OCR 回退路径以及失败语义。驱动只依赖平台协议，不依赖被测应用的引擎或构建工具链。

## Requirements

### Requirement: 引擎无关的 Android 验证

系统 SHALL 通过 ADB 与 uiautomator 验证任意 Android APK，不要求应用由 Unity、Cocos、Godot、Flutter、React Native 或原生代码构建。

#### Scenario: 无节点树的游戏画面
- **GIVEN** 一个 Unity/Cocos/Godot 游戏只有单一 SurfaceView
- **WHEN** 流程执行 tapOn point 或 assertVisible 文本
- **THEN** 点击按坐标发送
- **AND** 断言失败时回退到截图 OCR

#### Scenario: 游戏冷启动
- **GIVEN** Godot/Unity 游戏需要数十秒才绘制菜单
- **WHEN** assertVisible 带有 timeout（毫秒）
- **THEN** 驱动在超时前持续重试节点树与 OCR
- **AND** 菜单出现后步骤通过而不是立即失败

#### Scenario: 生命周期命令
- **GIVEN** 已连接设备
- **WHEN** 流程包含 launchApp、stopApp、clearState、back、pressKey 或 openLink
- **THEN** 驱动通过 ADB 执行对应动作
- **AND** 失败步骤被记录而不是静默跳过

### Requirement: Appium iOS 路径

系统 SHALL 通过 Appium 2 / W3C WebDriver 连接 iOS 或 Android 会话，并使用页面源、截图、点击、输入和 back。

#### Scenario: Appium 会话启动
- **GIVEN** 可访问的 Appium 2 服务与有效 capabilities
- **WHEN** 使用 --driver appium 启动流程
- **THEN** 系统创建 W3C 会话
- **AND** 流程结束后删除会话

### Requirement: Windows 桌面验证

系统 SHALL 通过 UIAutomation、窗口截图和 SendInput/剪贴板验证任意可见 Windows 窗口，包括 Win32、WinUI、Electron、Unity、Cocos 和 Godot 播放器。

#### Scenario: Unicode 输入
- **GIVEN** 目标窗口在前台且可聚焦
- **WHEN** 流程执行 inputText 中文
- **THEN** 文本通过剪贴板粘贴进入目标控件
- **AND** 断言截图包含该文本

### Requirement: Web 与 WebGL 验证

系统 SHALL 通过 Chrome DevTools Protocol 验证 DOM 页面和 canvas/WebGL 游戏，支持导航、鼠标、滚轮、键盘、截图和 OCR。

#### Scenario: canvas 文本断言
- **GIVEN** 页面 canvas 已绘制文本
- **WHEN** DOM 中不存在该文本且 assertVisible 执行
- **THEN** 系统对截图执行 OCR
- **AND** OCR 压缩空白后匹配成功

### Requirement: 截图 OCR 回退

系统 SHALL 在 Android 与 Web 的文本断言失败时，对最新 PNG 执行 OCR，并使用去除空白、忽略大小写的文本匹配。

#### Scenario: 节点缺失但像素存在
- **GIVEN** uiautomator 层级没有目标文本
- **WHEN** 截图中存在该文本
- **THEN** 断言通过
- **AND** 控制台说明使用了 OCR 回退
