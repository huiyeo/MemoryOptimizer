# MemoryOptimizer

轻量级 Windows 内存优化工具，使用纯 Go 编写且无任何第三方依赖，直接调用 Windows 原生 API 完成工作集裁剪与内核内存清理，支持系统托盘驻留、智能守护（SmartGuard）与右下角原生浮窗提示。

## 核心特性

- **纯原生零依赖**：基于 Go 1.27 标准库直接调用 `kernel32`、`psapi`、`advapi32`、`ntdll`、`user32`、`shell32` 等系统 DLL，单文件即可运行。
- **纯 GUI 无黑框体验**：默认以 `windowsgui` 子系统编译，无论是双击启动、托盘驻留、开机自启还是 UAC 提权重启，全程不弹出控制台窗口。
- **双维度清理架构**：将**清理档位**（轻度 / 均衡 / 强力）与**权限模式**（标准模式 / 深度模式）解耦，未提权时可正常运行并在需要时优雅降级。
- **智能守护（SmartGuard）**：后台按内存压力与可用物理内存自动分级触发静默清理，不打扰正常使用。
- **防抖动抑制（ThrashingGuard）**：通过冷却期、低收益指数退避以及全屏/演示状态检测，避免在内存刚需或游戏/演示场景下反复空转。
- **进程保护名单（ProcessGuardList）**：内置不可覆盖的 Windows 核心系统进程保护与当前进程保护，支持用户自定义白名单；自动优化时还会保护当前前台窗口所属进程。
- **分级开机自启**：在已提权状态下注册高权限计划任务（`MemoryOptimizerAutoStart`），实现开机静默进入深度模式；未提权时则写入当前用户 `Run` 注册表项。

---

## 清理档位与深度模式

### 权限维度：标准模式 vs 深度模式

- **标准模式**（未提权）：通过并发工作集裁剪（`EmptyWorkingSet`）释放用户态进程的非必要常驻内存。
- **深度模式**（已提权且至少成功执行一步内核清理）：在工作集裁剪之外，进一步申请所需特权（`SeDebugPrivilege`、`SeProfileSingleProcessPrivilege`，均衡/强力档额外申请 `SeIncreaseQuotaPrivilege`），并通过 `NtSetSystemInformation` 清理系统级缓存与内存列表。

> 首次启动默认会尝试自动申请 UAC 提权以开启**深度模式**；若用户取消 UAC 授权，程序不会退出，而是自动降级为**标准模式**运行。

### 力度维度：三档清理策略

| 清理档位 | 标识 (`--tier`) | 适用场景 | 核心行为 |
| --- | --- | --- | --- |
| **轻度档** | `light` | 轻度内存压力、全屏高负载兜底 | 深度模式下先合并物理内存页，再受保护工作集裁剪并清理低优先级备用列表（零刷盘） |
| **均衡档** | `balanced` | 日常手动优化与中高压力自动优化（默认） | 先合并物理内存页并执行受保护工作集裁剪；刷新系统文件缓存、注册表缓存与低优先级备用列表；**手动触发**且系统盘余量充足时额外刷新修改页列表，**后台自动触发跳过刷脏页** |
| **强力档** | `aggressive` | 重度物理内存压力或手动强力释放 | 先合并物理内存页，**手动触发且已提权**时使用内核级全局工作集清空，清理全部备用列表；第一轮后按内核残余 Modified/Standby 页量**条件化执行第二轮收敛**，刷脏页受系统盘余量保护 |

---

## 使用方式

### 1. 系统托盘模式（默认）

直接运行 `MemoryOptimizer.exe` 即进入系统托盘模式，右下角托盘图标会实时显示内存占用情况：

- **右键菜单**：提供**立即优化（均衡档）**、**强力优化**、**智能自动优化**开关、**开机自动启动**开关、**以管理员权限重启（开启深度模式）**（仅未提权时显示）、**打开配置目录**及**退出**。
- **单实例保护**：若托盘实例已在运行，再次直接启动会立即唤醒现有实例执行一次优化，不会重复弹出 UAC 或启动多份进程。

### 2. 命令行参数

所有参数均在 GUI 子系统下静默处理，不创建控制台窗口：

| 参数 | 说明 |
| --- | --- |
| `--once` | 单次执行优化并弹出右下角结果浮窗，随后自动退出，不驻留托盘 |
| `--tier=light\|balanced\|aggressive` | 指定清理档位（支持 `--tier <value>` 写法），默认为 `balanced` |
| `--no-elevate` | 跳过启动时的自动 UAC 提权 |
| `--replace` | 替换等待中的单实例互斥锁（常用于提权重启或配置替换流程） |

示例：以强力档执行一次优化并退出（跳过自动提权）：

```powershell
.\MemoryOptimizer.exe --once --tier=aggressive --no-elevate
```

---

## 配置说明

配置文件位于：`%APPDATA%\MemoryOptimizer\config.json`（可通过托盘菜单中的 **打开配置目录** 快速定位）。首次运行若文件不存在将自动使用内置默认配置，不合法的字段会自动归一化为安全默认值。

默认配置示例：

```json
{
  "smart_enabled": true,
  "sample_interval_sec": 5,
  "idle_sample_interval_sec": 30,
  "sustain_samples": 3,
  "trend_window_samples": 10,
  "trend_horizon_sec": 15,
  "threshold_mode": "auto",
  "light_load_pct": 75,
  "light_max_avail_mb": 4096,
  "balanced_load_pct": 85,
  "balanced_max_avail_mb": 2048,
  "balanced_floor_avail_mb": 1536,
  "aggressive_load_pct": 92,
  "aggressive_max_avail_mb": 1024,
  "commit_warn_pct": 82,
  "commit_critical_pct": 90,
  "commit_alert_cooldown_sec": 1800,
  "leak_watch_enabled": true,
  "leak_sample_interval_sec": 60,
  "leak_window_min": 30,
  "leak_min_growth_mb": 1024,
  "leak_min_private_mb": 512,
  "leak_alert_cooldown_sec": 3600,
  "min_disk_free_mb": 2048,
  "min_disk_free_pct": 5,
  "cooldown_sec": 300,
  "aggressive_cooldown_sec": 600,
  "max_backoff_sec": 1800,
  "low_yield_min_freed_mb": 128,
  "low_yield_min_drop_pct": 2,
  "reset_load_pct": 70,
  "rebound_window_sec": 60,
  "rebound_pct": 80,
  "harmful_refault_pct": 50,
  "history_max_entries": 2000,
  "idle_trim_min_sec": 600,
  "min_working_set_mb": 16,
  "trim_workers": 8,
  "respect_fullscreen": true,
  "respect_battery": true,
  "protected_processes": []
}
```

### 关键配置项说明

- **SmartGuard 触发阈值**：在快档 `sample_interval_sec`（默认 5 秒）与慢档 `idle_sample_interval_sec`（默认 30 秒）间`自适应采样`，并监听系统低内存事件唤醒；`threshold_mode` 默认为 `auto`，将下列以 16 GB 为基准的 MB 阈值按 `sqrt(内存总量 / 16 GiB)` 缩放（倍率限制 `0.5`–`2.5`，设为 `fixed` 可固定使用原始 MB 值），配合 `trend_window_samples`（默认 10）与 `trend_horizon_sec`（默认 15 秒）做`趋势预测`，需连续 `sustain_samples`（默认 3 次）满足物理内存压力条件才触发：
  - 轻度档：占用率 $\ge 75\%$ 且可用内存 $< 4096\text{ MB}$
  - 均衡档：占用率 $\ge 85\%$ 且可用内存 $< 2048\text{ MB}$，或可用内存低于兜底线 $1536\text{ MB}$
  - 强力档：占用率 $\ge 92\%$ 且可用内存 $< 1024\text{ MB}$
- **提交压力告警与泄漏观察**：提交内存占比持续达到 `commit_warn_pct`（默认 82%）或 `commit_critical_pct`（默认 90%）时不再触发清理档位，而是弹出托盘气泡并列出私有提交量最高的 3 个进程（旧键 `commit_balanced_pct` / `commit_aggressive_pct` 会自动迁移）。`LeakWatch`（`leak_watch_enabled`）每 `leak_sample_interval_sec`（默认 60 秒）监测 `leak_window_min`（默认 30 分钟）内持续单调增长的非核心进程，疑似泄漏时弹出气泡告警。
- **磁盘保护（`min_disk_free_mb` / `min_disk_free_pct`）**：执行 `FlushModifiedList` 前检查系统盘剩余空间，低于 `2048 MB` 或 `5%` 时自动跳过刷脏页，避免 SSD 写满时加剧写放大或卡顿；两项均设为 `0` 可关闭保护。
- **ThrashingGuard 防抖动**：常规冷却 `cooldown_sec`（300 秒），强力档冷却 `aggressive_cooldown_sec`（600 秒）；若连续出现低收益（释放不足 `low_yield_min_freed_mb`，默认 128 MB，且占用降幅不足 `low_yield_min_drop_pct`），冷却时间将指数退避至最高 `max_backoff_sec`（1800 秒），直到物理内存占用回落到 `reset_load_pct`（70%）以下。
- **效果评估与优化历史**：托盘模式下每次优化完成后等待 `rebound_window_sec`（默认 60 秒）复测，根据回弹率（`rebound_pct`，默认 80%）与额外硬缺页读回量（`harmful_refault_pct`，默认 50%；需同时伴随 `≥ 15%` 回弹才判定为有害，避免并发读盘误判）给出有效 / 回弹 / 有害结论并回馈退避与自动档位上限；历史记录保存在配置目录旁的 `history.jsonl`（上限 `history_max_entries`，默认 2000），托盘右键菜单顶部展示当日汇总。
- **全屏与电源避让 (`respect_fullscreen` / `respect_battery`)**：开启时，结合 `SHQueryUserNotificationState` 与无边框全屏窗口检测，在全屏游戏、播放器或演示状态下抑制常规自动优化，仅当达到强力档紧急阈值时降级为轻度档执行；用电池时冷却时间翻倍且采样保持慢档，省电模式下与全屏避让一致。
- **进程保护与裁剪参数**：`min_working_set_mb` 跳过工作集小于 16 MB 的小进程；`idle_trim_min_sec`（默认 600 秒，`0` 关闭）让后台自动优化仅裁剪足够闲置的进程；`trim_workers` 控制并发裁剪协程数；可在 `protected_processes` 中追加需要保护的进程名（如 `["obs64.exe", "javaw.exe"]`）。

---

## 构建与测试

### 环境要求

- Go 1.27+
- 目标运行环境：Windows（`windows/amd64`）

### Windows 本地构建与检查

```powershell
gofmt -l .
go vet ./...
go test ./...
go build -trimpath -ldflags "-s -w -H=windowsgui" -o MemoryOptimizer.exe .
```

### Linux / WSL 交叉编译与测试

运行统一门禁脚本（含 `gofmt`、`//nolint` 拦截、`go vet`、`-race` 单测与 Windows 交叉 `vet` / `test -c` / `build`）：

```bash
./scripts/check.sh
```

---

## 项目结构

```text
.
├── main_windows.go        # 入口、单实例互斥、提权重启与模式分发
├── cli.go                 # 命令行参数解析
├── config.go              # JSON 配置加载、归一化与原子写入
├── cleanup.go             # 清理档位、内核清理步骤编排与结果模型
├── memopt_windows.go      # Windows 内存快照、特权申请与并发工作集裁剪
├── policy.go              # 进程保护名单与并发裁剪调度
├── smart.go               # SmartGuard 阈值缩放、趋势预测、提交告警与电源感知
├── effect.go              # 延迟效果评估（回弹率与额外硬缺页读回判定）
├── history.go             # 滚动 JSONL 优化历史与按日统计汇总
├── procinfo.go            # SystemProcessInformation 缓冲区解析
├── activity.go            # 前台活跃度追踪（闲置优先裁剪判定）
├── leakwatch.go           # 非核心进程私有内存增长趋势与泄漏观察
├── queue.go               # 优化请求串行排队与去重
├── tray_windows.go        # 系统托盘图标、气泡告警、前台钩子与后台调度循环
├── ui_windows.go          # 原生右下角结果浮窗（Toast UI）
├── view.go                # 界面展示文案、气泡与结果摘要格式化
├── autostart_windows.go   # 计划任务 / 注册表开机自启管理
├── autostart_xml.go       # 计划任务 XML 模板生成
├── icon_windows.go        # 嵌入托盘图标资源解析与加载
├── scripts/
│   ├── check.sh           # 本地与 CI 共用的统一门禁脚本
│   ├── smoke.ps1          # Windows --once 端到端冒烟验证脚本
│   └── test-windows-wsl.sh # WSL2 本机互操作实测 Windows 用例脚本
├── .githooks/
│   └── pre-commit         # 提交前快速格式、禁令与测试钩子
├── GLOSSARY.md            # 领域术语表
└── docs/
    ├── adr/               # 架构决策记录（ADR）
    ├── agents/            # 构建、Issue 跟踪与领域文档指南
    ├── backlog.md         # 延后的待开发事项（D / E 方向）
    └── coding-standards.md # Review 阶段判断规则
```
