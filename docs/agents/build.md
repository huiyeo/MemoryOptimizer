# 本地构建与检查

`go` 不在 PATH 中。工具链在 `D:\DEVtools\go-toolchain\go\bin\go.exe`（go1.27.1 windows/amd64）。在每条命令前把该目录加入 PATH：

```powershell
$env:Path = "D:\DEVtools\go-toolchain\go\bin;$env:Path"
```

Go 的默认构建缓存（`%LOCALAPPDATA%\go-build`）在沙箱里不可写，每个新的 shell 进程都会失败并报 `Access is denied`。把两个缓存变量指向仓库内已创建好的 `.cache/go-build` 与 `.cache/gotmp`；目录不存在时 Go 不会自行创建，会报 `creating work dir`：

```powershell
New-Item -ItemType Directory -Force .cache\go-build, .cache\gotmp | Out-Null
$env:GOCACHE = "$PWD\.cache\go-build"
$env:GOTMPDIR = "$PWD\.cache\gotmp"
```

完整的检查流程：

```powershell
$env:Path = "D:\DEVtools\go-toolchain\go\bin;$env:Path"
New-Item -ItemType Directory -Force .cache\go-build, .cache\gotmp | Out-Null
$env:GOCACHE = "$PWD\.cache\go-build"
$env:GOTMPDIR = "$PWD\.cache\gotmp"
gofmt -l .
go vet ./...
go test ./...
go build -ldflags "-H=windowsgui" -o "$env:GOTMPDIR\MemoryOptimizer.exe" .
```

默认使用 `-ldflags "-H=windowsgui"` 编译为 GUI 子系统，确保双击、托盘驻留、开机自启与 UAC 提权全程绝不弹出控制台窗口。`go build ./...` 不带 `-o` 会在仓库根目录留下可执行文件，用 `-o` 指向 `.cache/`。

可用命令行参数（纯 GUI 子系统，全程不创建或附着控制台窗口）：

- `--once`：单次执行优化 → 弹右下角浮窗 → 退出，不驻留托盘
- `--tier=light|balanced|aggressive`：指定单次执行档位（默认 `balanced`）
- `--no-elevate`：跳过自动 UAC 提权

```powershell
.\.cache\gotmp\MemoryOptimizer.exe --once --tier=aggressive
```

在 WSL / Linux 开发环境下（已安装 Go 1.27+）可执行纯 Go 竞态测试与 Windows 交叉检查：

```bash
go test -v -race ./...
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o .cache/gotmp/MemoryOptimizer.exe .
```

如需在 WSL2 下通过 Windows 互操作实测 `*_windows_test.go`（含真实 Win32 API 探测），先编译测试二进制并切换至 `/mnt/c` 再执行，避免 Windows 进程以 UNC 路径（`\\wsl.localhost\...`）作为当前目录引发警告或卡顿：

```bash
GOOS=windows GOARCH=amd64 go test -c -o .cache/gotmp/memopt_test.exe .
(cd /mnt/c && "$OLDPWD/.cache/gotmp/memopt_test.exe" -test.v)
rm -f .cache/gotmp/memopt_test.exe
```

CI（`.github/workflows/ci.yml`）在 `windows-latest` 上执行同一组检查，本地通过的改动在 CI 上会再次验证。

## 推送

GitHub 的凭据助手是 `!gh auth git-credential`。这个 `!` 前缀由 Git 通过 `sh.exe` 执行，因此这个 shell 进程需要能创建管道：在 `danger-full-access` 策略下推送正常（凭据助手需要的 `gh` 在 PATH 上）；在 `workspace-write` 策略下 `sh.exe` 会以 `couldn't create signal pipe, Win32 error 5` 失败，改用一次性的 Authorization 头：

```powershell
$b64 = [Convert]::ToBase64String([Text.Encoding]::ASCII.GetBytes("x-access-token:$(gh auth token)"))
git -c "credential.https://github.com.helper=" -c "http.extraHeader=Authorization: Basic $b64" push origin main
```

推送报 `schannel: AcquireCredentialsHandle failed` 时确认全局 `http.sslbackend=openssl` 仍在。
