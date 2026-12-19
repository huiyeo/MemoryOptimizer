# 待开发事项（Backlog）

本清单记录本阶段（A 度量闭环 → C 精准清理 → B 智能触发）明确延后的 D（体验）与 E（工程与分发）方向事项。

## D 体验增强

### D1 全局快捷键触发手动优化
- **做什么**：支持通过系统全局快捷键（`RegisterHotKey`）随时触发均衡档或强力档手动优化，快捷键组合可配置。
- **为什么**：全屏或键盘流场景下无需切回托盘右键菜单即可一键回收内存。
- **涉及模块**：`tray_windows.go`、`config.go`、`memopt_windows.go`。

### D2 动态托盘图标
- **做什么**：在系统托盘图标上动态绘制实时内存占用百分比数字，或按当前内存压力等级切换配色。
- **为什么**：不用悬停托盘图标即可一眼感知当前内存压力与守护状态。
- **涉及模块**：`icon_windows.go`、`tray_windows.go`、`view.go`。

### D3 设置界面替代手改 JSON
- **做什么**：提供原生轻量设置窗口，可视化编辑 `config.json` 中的阈值、保护名单与开关项，保存时复用现有原子写入与归一化逻辑。
- **为什么**：降低普通用户调整阈值的门槛，避免手写 JSON 语法错误。
- **涉及模块**：新增 `settings_windows.go`、`ui_windows.go`、`tray_windows.go`、`config.go`。

## E 工程与分发

### E1 发布产物代码签名与包管理器分发
- **做什么**：为 Release 构建的 `MemoryOptimizer.exe` 添加代码签名，并提交至 `winget` / `scoop` 清单。
- **为什么**：工具调用 `NtSetSystemInformation` 并跨进程打开句柄，未签名二进制容易触发 Defender / SmartScreen 误报；包管理器可简化安装与升级。
- **涉及模块**：`.github/workflows/release.yml`、外部签名证书与包管理器清单仓库。

### E2 CI 增加 Windows 冒烟测试
- **做什么**：在 `.github/workflows/ci.yml` 的 `windows-latest` 任务中追加一步实际运行 `MemoryOptimizer.exe --once --no-elevate`，断言进程能够正常退出且无崩溃。
- **为什么**：现有 CI 仅执行构建与单测，缺少真实 Windows GUI 子系统启动与退出的端到端冒烟验证。
- **涉及模块**：`.github/workflows/ci.yml`。
