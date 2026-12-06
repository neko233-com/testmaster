# Flow Engine Specification

## Purpose

定义 Maestro 风格 YAML 的解析、选择器、组合语义和运行报告，使同一份流程可跨驱动执行。

## Requirements

### Requirement: 文档头与步骤体

系统 SHALL 接受 `---` 分隔的文档头与步骤列表，并从文档头读取 appId 与 tags。

#### Scenario: 标准登录流程
- **GIVEN** 文档头包含 appId 和 tags
- **WHEN** 导入 YAML
- **THEN** appId 和 tags 写入流程
- **AND** 每个步骤按出现顺序进入流程

### Requirement: 选择器回退

系统 SHALL 按唯一 text、content-desc、resource id、point 的顺序解析 tapOn 与 assertVisible 的选择器。

#### Scenario: 文本不唯一
- **GIVEN** 多个节点共享同一 text
- **WHEN** 执行 tapOn text
- **THEN** 系统继续尝试 content-desc 或 resource id
- **AND** 全部失败时报告歧义/未找到

### Requirement: Maestro 组合语义

系统 SHALL 支持 tags 过滤、runFlow 文件/内联子流程和 repeat 循环，并对子流程递归设置上限。

#### Scenario: 重复子流程
- **GIVEN** 流程包含 repeat 与 runFlow
- **WHEN** 执行该流程
- **THEN** 子流程按次数展开
- **AND** 循环次数不超过 1000
- **AND** 检测到文件循环时终止并报错

### Requirement: 断言等待

系统 SHALL 接受 `assertVisible` 与 `assertNotVisible` 的 `timeout`（毫秒），并在超时前重试节点树或 OCR。

#### Scenario: 慢启动游戏
- **GIVEN** 游戏冷启动需要 20–40 秒才出现菜单
- **WHEN** `assertVisible` 带 `timeout: 45000`
- **THEN** 四个驱动的断言都按截止时间轮询
- **AND** 菜单出现后通过，而不是第一步就失败

### Requirement: 跨驱动执行

系统 SHALL 让 adb、appium、windows、web 四个驱动执行相同的 Step 模型和 YAML。

#### Scenario: 同一流程切换驱动
- **GIVEN** 流程只使用通用命令
- **WHEN** 分别以 windows 和 web 运行
- **THEN** 步骤顺序与报告结构一致
- **AND** 仅驱动实现细节不同

### Requirement: 报告与退出码

系统 SHALL 为每次运行写出 report.json、JUnit report.xml、步骤截图和失败截图，并在任一步失败时返回非零退出码。

#### Scenario: 失败步骤
- **GIVEN** 流程第 3 步断言失败
- **WHEN** CLI 运行结束
- **THEN** report.json 标记 FAIL
- **AND** 写出 failure-03.png
- **AND** 进程退出码为 1
