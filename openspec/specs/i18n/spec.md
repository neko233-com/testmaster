# i18n Specification

## Purpose

定义原生双语目录的源语言、键完整性、默认语言、运行时切换方式和验收边界。中文是唯一 UI 验收语言，英文保持 catalog 完整。

## Requirements

### Requirement: 中文源目录

系统 SHALL 以 `locales/zh-Hans.json` 作为源 catalog，并通过 `go tool mygo generate` 生成类型化访问器。

#### Scenario: 修改中文文案
- **GIVEN** 开发者修改 zh-Hans.json 的某个键
- **WHEN** 运行 go tool mygo generate
- **THEN** `locales/catalog_gen.go` 更新
- **AND** 界面读取新文案

### Requirement: 英文目录完整

系统 SHALL 提供 `locales/en.json`，其键集合与中文源保持一致。

#### Scenario: 键缺失
- **GIVEN** 中文新增一个键
- **WHEN** 英文目录没有该键
- **THEN** 双语测试失败
- **AND** 发布门禁阻止提交

### Requirement: 默认中文与运行时切换

系统 SHALL 默认显示中文，并允许顶栏按钮在中文与英文之间切换。

#### Scenario: 首次启动
- **GIVEN** 没有保存的语言偏好
- **WHEN** 应用启动
- **THEN** 界面文案为中文
- **AND** 语言按钮显示 EN

### Requirement: 只验收中文

测试 SHALL 只断言中文界面文案；英文仅要求 catalog 键完整，不作为 UI 验收条件。

#### Scenario: UI 测试
- **GIVEN** 运行 go test ./...
- **WHEN** 视图测试检查标签与控制台
- **THEN** 断言中文字符串
- **AND** 不依赖英文渲染
