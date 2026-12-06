# Packaging and Release Specification

## Purpose

定义本地热重载、纯 Go 三平台交叉编译、Windows WiX MSI 安装包、打包缓存与仓库卫生。所有发布步骤必须在本机完成，不依赖 GitHub Actions。

## Requirements

### Requirement: 本地热重载

系统 SHALL 通过 `go tool mygo dev` 监听源码并重建原生窗口，不需要 web dev server。

#### Scenario: 修改 Go 源码
- **GIVEN** mygo dev 正在运行
- **WHEN** 保存 main.go
- **THEN** 控制台报告重建
- **AND** 窗口加载新构建

### Requirement: 无 GitHub Actions 的纯 Go 交叉编译

系统 SHALL 在 `CGO_ENABLED=0` 下由本机产出 windows/amd64、darwin/universal 和 linux/amd64。

#### Scenario: 三平台打包
- **GIVEN** 一台装有 Go 1.27+ 的开发机
- **WHEN** 运行 scripts/build-all.ps1
- **THEN** 三个平台产物写入 build/
- **AND** 仓库不包含 .github/workflows

### Requirement: Windows 只用 WiX MSI

系统 SHALL 为 Windows 产出 WiX MSI，并跳过 NSIS 安装包。

#### Scenario: Windows 发布
- **GIVEN** Windows exe 已构建
- **WHEN** 运行 scripts/build-wix.ps1
- **THEN** 生成 testmaster-studio-<version>-amd64.msi
- **AND** 删除任何 *-setup-*.exe
- **AND** MSI 只包含发布 exe
- **AND** 双击 MSI 显示基础安装向导，而不是 msiexec 帮助

### Requirement: 打包速度与体积

系统 SHALL 缓存 WiX 工具链到用户目录，使用 `-skip-installer` 跳过 NSIS，使用高压缩 CAB，并用 `-max-size 20` 作为可执行文件的体积预算。

#### Scenario: 重复打包
- **GIVEN** WiX 已缓存
- **WHEN** 再次构建 MSI
- **THEN** 不重复下载 WiX
- **AND** 不执行 NSIS 构建

#### Scenario: 体积回归
- **GIVEN** 可执行文件超过 20 MB
- **WHEN** 运行 scripts/check.ps1 或 scripts/build-all.ps1
- **THEN** mygo build 失败并阻止发布

### Requirement: 仓库卫生

系统 SHALL 忽略 build、缓存、MSI、安装包、截图、报告和临时 WiX 对象，不把本机工具链或测试垃圾提交到仓库。

#### Scenario: 提交前检查
- **GIVEN** 刚完成一次本地打包
- **WHEN** 运行 git status
- **THEN** build/、*.msi、*.wixobj 和 .tools/ 不出现
