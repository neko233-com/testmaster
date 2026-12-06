# TestMaster Studio UI Specification

## Purpose

定义 TestMaster Studio 原生桌面的结构、交互和状态边界，确保三栏工作流在不依赖 webview 的前提下可用。

## Requirements

### Requirement: 原生三栏工作室

系统 SHALL 使用 MyGo 原生 GPU UI 渲染三栏工作室：左侧设备与流程，中间目标画面，右侧流程/YAML/元素，底部控制台。

#### Scenario: 启动即进入工作室
- **GIVEN** 用户启动 TestMaster Studio
- **WHEN** 主窗口完成首帧
- **THEN** 三栏、设备栏、流程列表和控制台同时可见
- **AND** 不加载 HTML、JavaScript 或 webview

### Requirement: 模拟设备与真机共存

系统 SHALL 在未连接真机时提供可操作的模拟设备，并在连接 ADB 设备后允许切换到真机画面。

#### Scenario: 无设备时仍可演示
- **GIVEN** 没有任何已授权 Android 设备
- **WHEN** 用户选择 Pixel 8 模拟设备
- **THEN** 画面、元素树、录制和流程回放仍可工作

#### Scenario: 真机替换模拟画面
- **GIVEN** 至少一台已授权 ADB 设备
- **WHEN** 用户选择该设备并点击刷新
- **THEN** 中间画面显示设备截图
- **AND** 元素页显示 uiautomator 层级

### Requirement: 录制与视觉点选

系统 SHALL 允许用户通过点击实时画面或元素节点追加 Maestro 步骤，并在录制开关开启时保持该行为。

#### Scenario: 点击节点记录选择器
- **GIVEN** 真机画面和元素树已加载
- **WHEN** 用户点击某个有文本或 resource-id 的节点
- **THEN** 流程追加一个使用稳定选择器的 tapOn 步骤
- **AND** 控制台打印该步骤

#### Scenario: 空白区域记录坐标
- **GIVEN** 点击位置没有可识别节点
- **WHEN** 用户点击该像素
- **THEN** 流程追加 point 选择器的 tapOn 步骤

### Requirement: 流程工作台

系统 SHALL 提供流程列表、步骤编辑、YAML 导入/保存/复制和逐步骤回放，并在回放时显示 PASS/FAIL 与控制台输出。

#### Scenario: 回放后保留报告
- **GIVEN** 一个包含至少一个步骤的流程
- **WHEN** 用户点击运行流程
- **THEN** 每个步骤按顺序执行
- **AND** 控制台显示结果与耗时
- **AND** 真机运行写出 report.json、JUnit XML 和步骤截图

### Requirement: 语言切换

系统 SHALL 在顶栏提供中英文切换，并立即重绘全部已接入 catalog 的界面文案。

#### Scenario: 从中文切到英文
- **GIVEN** 当前界面为中文
- **WHEN** 用户点击语言按钮
- **THEN** 顶栏、侧栏、标签页、控制台和 Toast 切换为英文
- **AND** 再次点击恢复中文
