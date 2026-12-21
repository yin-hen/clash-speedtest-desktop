# MihomoLens v2 开发与验证

## 构建

桌面预览版面向 Windows x64，使用 PowerShell 7、Go 1.26 或更高版本、Node.js 24、npm、WebView2。仓库根目录的 Go 模块仍使用 Go 1.24 声明，独立的 `desktop/go.mod` 通过本地替换引入根模块。两者均提交依赖校验文件。桌面构建使用 Go 直接嵌入 Vite 产物，无需全局 Wails CLI。

在仓库根目录运行以下命令。输出在 `dist`，不会执行发布操作。

```powershell
./scripts/build-mihomolens.ps1
```

已安装相同依赖时可传 `-SkipInstall`。只修改 Go 且确认 `frontend/dist` 为最新产物时可传 `-SkipFrontendBuild`。更改前端后需要重新构建桌面程序。直接打开 Vite 页面没有原生桥接，完整体验请使用编译后的 EXE。

### Windows 图标

打包脚本运行 `go -C desktop run ./cmd/appicon`，从 `desktop/assets/mihomolens.ico` 生成本地资源文件 `desktop/icon_windows_amd64.syso`。Go 在编译时将图标嵌入 EXE。标题栏和窗口类共用一组 16 至 256 像素的图标，无需在程序旁分发 ICO 文件。

更新图标时，先修改 `desktop/assets/mihomolens.svg`，再运行 `node frontend/scripts/build-icon.mjs`，将生成的 ICO 和 SVG 一同提交。该命令使用前端依赖中的 Playwright 和本机 Chrome，可用环境变量 `BROWSER_CHANNEL=msedge` 切换到 Edge。

## 结构

- `speedtester` 继续负责 Mihomo 适配、配置加载、延迟、站点和传输测试。`RunPipeline` 仅用于新桌面端，四个独立工作队列由同一上下文取消。首个成功探测结果是临时值，完整统计仍沿用已有的采样逻辑。
- `internal/app` 封装参数校验、请求及结果结构、订阅摘要、会话和导出。任务开始时只加载一次订阅，发送稳定的节点清单。后续每 40 ms 或累积 128 条变更发送一批，任务返回值提供完成结果以供核对。节点以本次解析后的唯一名称标识。跨订阅禁止合并复测结果。
- `server` 保留 v1 HTTP/SSE 接口和原有测试。创建任务的响应新增可选的 `proxies` 清单。Electron 兼容端不再单独请求预览接口。
- `desktop` 持有 Wails 绑定、文件对话框、更新检查、Windows DPAPI 与 SQLite。原始代理配置留在 Go 侧供当前会话导出。自定义站点、偏好、历史与最近配置均作为加密记录存储。
- `frontend/src` 包含桌面桥接类型、工作区状态、增量统计、虚拟表格、弹窗、CSV 和旧版导入。运行中每行只更新受影响的数据。复测锁定当前可见顺序，取消后未完成的复测行恢复旧值。

## 本地验证

先完成一次前端构建，然后执行以下命令。浏览器测试使用本机 Chrome 和临时上下文，可设置 `BROWSER_CHANNEL=msedge`。原生测试使用隔离的 WebView2 目录和本机测试地址，不依赖真实订阅。

```powershell
go vet ./...
go test -count=1 ./...
npm --prefix electron test
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend run test:ui
node frontend/tests/benchmark.mjs
go -C desktop vet -tags 'desktop,production' ./...
go -C desktop test -tags 'desktop,production' -count=1 -timeout 45s ./...
```

浏览器测试覆盖 1,000 行、5 个站点的合成结果，包含搜索、跳至末行、选中复测、键盘焦点、暗色窄窗口、取消与历史恢复。另以 55 个节点、7 个站点验证 1305 × 803 窗口能完整显示至少 17 行，并检查工具栏宽度、三种主题对应的标题栏调用、站点可用性分组、双向排序和三种显示模式。测试页独立于安装包。统计基准仅比较新旧汇总函数的累计 CPU 工作时间，无法代表整个应用的等待时间。实际发布前还需要对真实网络、各协议、下载与上传带宽争用、长时间占用、冷启动、真实滚动帧率以及 WebView2 总内存单独评估。

## v1 兼容

原始的 Go 入口、Electron 项目和打包脚本仍在。已发布的 v1.1.1 不会自动获得迁移按钮。需要迁移的用户可以从本分支重新构建旧版并在原 Windows 用户下运行，旧版界面中选择「更多 → 历史记录 → 导出到 MihomoLens」。迁移范围见 [使用说明](MihomoLens.md)。
