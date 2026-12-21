# MihomoLens v2 开发与验证

[返回项目首页](../README.md) · [使用指南](MihomoLens.md)

## 构建

桌面版面向 Windows x64，使用 PowerShell 7、Go 1.26 或更高版本、Node.js 24、npm、WebView2。仓库根目录的 Go 模块仍使用 Go 1.24 声明，独立的 `desktop/go.mod` 通过本地替换引入根模块。两者均提交依赖校验文件。桌面构建使用 Go 直接嵌入 Vite 产物，无需全局 Wails CLI。

在仓库根目录运行以下命令。脚本会安装前端依赖，运行类型检查和单元测试，再将前端资源嵌入桌面程序。

```powershell
./scripts/build-mihomolens.ps1
```

脚本从 `frontend/package.json` 读取版本号，在 `dist/` 下生成 `MihomoLens-<版本号>-windows-x64/` 目录和同名 ZIP 包，不会自动发布。以 2.0.0 为例，压缩包名为 `MihomoLens-2.0.0-windows-x64.zip`。

包名沿用 Windows 的 `x64` 写法。Go 编译目标仍为 `GOARCH=amd64`，两者都指 x86-64 架构。

已安装相同依赖时可传 `-SkipInstall`。只修改 Go 且确认 `frontend/dist` 为最新产物时可传 `-SkipFrontendBuild`。更改前端后需要重新构建桌面程序。直接打开 Vite 页面没有原生桥接，完整体验请使用编译后的 EXE。

### Windows 图标

打包脚本运行 `go -C desktop run ./cmd/appicon`，从 `desktop/assets/mihomolens.ico` 生成本地资源文件 `desktop/icon_windows_amd64.syso`。Go 在编译时将图标嵌入 EXE。标题栏和窗口类共用一组 16 至 256 像素的图标，无需在程序旁分发 ICO 文件。

更新图标时，先修改 `desktop/assets/mihomolens.svg`，再运行 `node frontend/scripts/build-icon.mjs`，将生成的 ICO 和 SVG 一同提交。该命令使用前端依赖中的 Playwright 和本机 Chrome，可用环境变量 `BROWSER_CHANNEL=msedge` 切换到 Edge。

## 结构

- `speedtester` 继续负责 Mihomo 适配、配置加载、延迟、站点和传输测试。`RunPipeline` 仅用于新桌面端，四个独立工作队列由同一上下文取消。首个成功探测结果是临时值，完整统计仍沿用已有的采样逻辑。
- `internal/app` 封装参数校验、请求及结果结构、订阅摘要、会话和导出。任务开始时只加载一次订阅，发送稳定的节点清单。后续每 40 ms 或累积 128 条变更发送一批，任务返回值提供完成结果以供核对。节点以本次解析后的唯一名称标识。跨订阅禁止合并复测结果。
- 根目录的 `main.go` 和 `tui` 提供[命令行工具](cli.md)。`download-server` 是可选的自建测速服务，用于上下行传输测试。
- `desktop` 持有 Wails 绑定、文件对话框、更新检查、Windows DPAPI 与 SQLite。原始代理配置留在 Go 侧供当前会话导出。自定义站点、偏好、历史与最近配置均作为加密记录存储。
- `frontend/src` 包含桌面桥接类型、工作区状态、增量统计、虚拟表格、弹窗、CSV 和旧版导入。运行中每行只更新受影响的数据。复测锁定当前可见顺序，取消后未完成的复测行恢复旧值。

## 本地验证

先完成一次前端构建，然后执行以下命令。浏览器测试使用本机 Chrome 和临时上下文，可设置 `BROWSER_CHANNEL=msedge`。原生测试使用隔离的 WebView2 目录和本机测试地址，不依赖真实订阅。

```powershell
go vet ./...
go test -count=1 ./...
go build -tags=with_gvisor -o clash-speedtest.exe .
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend run test:ui
node frontend/tests/benchmark.mjs
go -C desktop vet -tags 'desktop,production' ./...
go -C desktop test -tags 'desktop,production' -count=1 -timeout 45s ./...
```

浏览器测试覆盖 1,000 行、5 个站点的合成结果，包含搜索、跳至末行、选中复测、键盘焦点、暗色窄窗口、取消与历史恢复。另以 55 个节点、7 个站点验证 1305 × 803 窗口能完整显示至少 17 行，并检查工具栏宽度、三种主题对应的标题栏调用、站点可用性分组、双向排序和三种显示模式。测试页独立于安装包。统计基准用同一组数据校验全量重算和增量更新的结果，并比较两者的累计耗时，无法代表整个应用的等待时间。实际发布前还需要对真实网络、各协议、下载与上传带宽争用、长时间占用、冷启动、真实滚动帧率以及 WebView2 总内存单独评估。

## 旧版与迁移

`main` 中的桌面端通过 Wails 直接调用 Go。Electron 版及其配套 HTTP/SSE 接口（`-serve`、`-listen`、`-watch-stdin`）保留在 [`legacy/v1`](https://github.com/yin-hen/MihomoLens/tree/legacy/v1)。新版仍能[导入 v1 的历史与偏好](MihomoLens.md#从-v1-迁移)。

如果本地已有 `legacy/v1` 分支，可以在仓库根目录执行以下命令，在相邻目录打开旧版源码，保留当前工作区。

```powershell
git worktree add ../MihomoLens-v1 legacy/v1
```
