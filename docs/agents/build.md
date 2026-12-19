# 本地构建与检查

统一门禁脚本为 `./scripts/check.sh`（Linux 与 WSL 通用）；GitHub Actions 的 `linux-race` 与 `check` 两个 Job 会再次验证并实测全部 Windows API 用例。

## 首次启用本地 Git 钩子

```bash
git config core.hooksPath .githooks
```

`.githooks/pre-commit` 在提交含 `.go` 文件时自动执行 `gofmt`、`//nolint` 拦截、`go vet ./...` 与 `go test ./...`。

## 分支 1：Linux / 容器（无 `/mnt/c`）

```bash
./scripts/check.sh
```

`memopt_windows_test.go` 中的真实 Win32 用例在此环境仅完成交叉编译（`go test -c`），需通过 GitHub Actions `windows-latest` CI 实机验证。

## 分支 2：WSL2（存在 `/mnt/c`）

先运行 `./scripts/check.sh`。如需在本机实测 `*_windows_test.go`，先交叉编译测试二进制并切换至 `/mnt/c` 再执行，避免 Windows 进程以 UNC 路径作为当前目录引发警告或卡顿：

```bash
GOOS=windows GOARCH=amd64 go test -c -o .cache/gotmp/memopt_test.exe .
(cd /mnt/c && "$OLDPWD/.cache/gotmp/memopt_test.exe" -test.v)
rm -f .cache/gotmp/memopt_test.exe
```

## 分支 3：Windows 原生沙箱

`go` 不在 PATH 中，工具链位于 `D:\DEVtools\go-toolchain\go\bin\go.exe`（go1.27.1 windows/amd64）。默认构建缓存（`%LOCALAPPDATA%\go-build`）在沙箱内不可写，须指向仓库内的 `.cache/go-build` 与 `.cache/gotmp`：

```powershell
$env:Path = "D:\DEVtools\go-toolchain\go\bin;$env:Path"
New-Item -ItemType Directory -Force .cache\go-build, .cache\gotmp | Out-Null
$env:GOCACHE = "$PWD\.cache\go-build"
$env:GOTMPDIR = "$PWD\.cache\gotmp"
$unformatted = gofmt -l .; if ($unformatted) { Write-Error "gofmt required: $unformatted"; exit 1 }
go vet ./...
go test -v -count=1 ./...
go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$env:GOTMPDIR\MemoryOptimizer.exe" .
```

默认使用 `-ldflags "-H=windowsgui"` 编译为 GUI 子系统，确保双击、托盘驻留、开机自启与 UAC 提权全程不弹出控制台窗口。

可用命令行参数（纯 GUI 子系统，全程不创建或附着控制台窗口）：

- `--once`：单次执行优化 → 弹右下角浮窗 → 退出，不驻留托盘
- `--tier=light|balanced|aggressive`：指定单次执行档位（默认 `balanced`）
- `--no-elevate`：跳过自动 UAC 提权

## 沙箱与推送边界

- **受限沙箱**：`.git` 为只读，且可能隐藏宿主机 `~/.config/gh`。沙箱内 `gh` 报未登录不代表宿主机未登录；涉及 Git 写操作或 `gh` 远端查询须在非沙箱权限下执行。
- **Windows 沙箱推送**：凭据助手 `!gh auth git-credential` 在 `workspace-write` 策略下会因 `sh.exe` 无法创建管道报错（Win32 error 5），改用一次性 Authorization 头：

```powershell
$b64 = [Convert]::ToBase64String([Text.Encoding]::ASCII.GetBytes("x-access-token:$(gh auth token)"))
git -c "credential.https://github.com.helper=" -c "http.extraHeader=Authorization: Basic $b64" push origin main
```

若报 `schannel: AcquireCredentialsHandle failed`，确认全局 `http.sslbackend=openssl` 仍在。
