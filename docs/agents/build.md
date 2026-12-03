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
go build -o "$env:GOTMPDIR\MemoryOptimizer.exe" .
```

`go build ./...` 不带 `-o` 会在仓库根目录留下可执行文件，用 `-o` 指向 `.cache/`。

`--cli` 模式可以在不开窗口的情况下看一次完整优化结果：

```powershell
.\.cache\gotmp\MemoryOptimizer.exe --cli --no-elevate
```

该模式会真的清理当前机器的内核内存与进程工作集。需要确认实际失败原因时用 `--cli`（不加 `--no-elevate`，会重新提权）。

CI（`.github/workflows/ci.yml`）在 `windows-latest` 上执行同一组检查，本地通过的改动在 CI 上会再次验证。

## 推送

GitHub 的凭据助手是 `/D/DEVtools/GitHubCLI/gh.exe auth git-credential`，以可执行文件路径形式配置，不经过 shell。若推送报 `schannel` 或 `could not read Username`，先确认全局 `http.sslbackend=openssl` 与上述 helper 仍在。
