# MihomoLens · v2 开发分支

**Windows x64 预览版**　[使用和迁移指南](docs/MihomoLens.md) · [开发与验证](docs/v2-development.md)

本分支以 Go 与 Mihomo 为测速核心，使用 Wails、Svelte 5 和 TypeScript 构建桌面端。首次延迟、站点检测和传输结果分阶段显示。旧版命令行与 Electron 桌面入口仍可独立构建。

![MihomoLens 预览版显示 1000 个模拟节点的测速结果](docs/mihomolens-preview.png)

## Clash Speedtest Desktop（v1 兼容版）


基于 [faceair/clash-speedtest](https://github.com/faceair/clash-speedtest) 增强开发的 **Clash / Mihomo 桌面测速台与命令行工具**。内置 Mihomo 核心直接通过各个节点建立连接，**无需开启系统代理或 TUN 模式**，支持基准延迟、多目标站点 / AI 解锁检测、下载与上传测速、局部复测以及 Clash 配置导出。

![Clash Speedtest Desktop 界面预览](docs/preview.png)

## 核心特性

### 1. 桌面测速台（Electron GUI）
- **免代理直连多路测速**：通过本地环回 HTTP/SSE 引擎调度 Mihomo 核心，不修改系统代理或路由表，支持按 1–24 并发测试代理节点。
- **AI / 流媒体解锁与多国分流识别**：
  - 内置 **Google、ChatGPT、Gemini、Claude、GitHub** 以及 **Netflix、YouTube、Disney+、TikTok、Prime Video**（收纳于「流媒体」下拉选单）连通与地区风控检测，并支持自定义 `GET`/`HEAD` 检测站点；**基准测速地址状态与各站点实测结果独立判定**，不会因测速下载源 `403` 或超时误判站点不可用。
  - 自动探测节点真实出口 IP 与各平台识别国家，自动标出**多国分流**节点（如 `JP/SG 分流`），并支持一键在浏览器打开 `ipfinal` 查看出口 IP 详情。
  - Gemini 网页版检测以 HTTP 状态、官方地区不可用跳转/文案及黑名单兜底为主（已移除失效的 `45631641` 旧特征判断）；黑名单对齐 Gemini 网页版与 Google Antigravity 官方支持范围（`CN/RU/BY/KP/IR/SY/CU`），不再误判 `HK` / `MO` 等受支持地区。
  - 默认基准延迟探测改用轻量的 `https://www.gstatic.com/generate_204`（下载测速继续使用 Google Chrome dmg），默认基准延迟超时放宽至 `4s`；基准失败时站点超时仍至少保留 `3s`，减少偶发冷握手导致整行超时的误判。
- **三种测速模式 & 渐进式局部复测**：
  - 顶部三段快捷切换：`快速 (fast)`、`下载 (download)`、`完整 (full)`（上传默认使用 `https://speed.cloudflare.com/__up`，支持自建测速服务与独立 `upload-timeout`）。
  - 支持先用 `fast` 粗筛后勾选优质节点切到 `full` 复测，或直接通过节点悬停按钮 / 右键菜单 / 详情页进行**单节点复测**（自动保留已有高阶传输指标并标注测量时间；复测期间**保持当前排序不跳行**，目标节点原地显示「复测中...」状态）。
- **订阅解析与便捷管理**：
  - 支持 Clash YAML、`proxy-providers`（完整兼容 `filter`、`exclude-filter`、`override.proxy-name` 等覆盖字段）、Base64 / 单行 V2Ray / VLESS / VMess / SS / Trojan / Hysteria2 订阅，以及含英文逗号的本地文件名。
  - 组合式配置输入框自动展示本机 Clash Verge / Clash 友好配置名，内嵌 `▾` 选单快速切换本机与最近配置，支持拖拽 YAML 与随时取消加载。
- **高效交互与桌面体验**：
  - **表格与视觉**：顶栏精简合并低频操作至 `更多 ▾` 下拉菜单（聚合更新/参数修改指示点），配置行按「配置源 / 文件 / UA」与「测速模式」左右分段并收紧输入框宽度；测速中保持完成顺序防跳行并展示「测试中 / 排队中」节点，渲染采用事件委托与行签名增量复用；横向冻结节点名列，支持 `完整 / 延迟 / 国家` 单元格显示切换与基准延迟三档快慢色阶；支持搜索防抖、Shift 连选、右键快捷菜单、悬停快捷复制/复测、顶部配置区一键折叠与窄窗口适配。
  - **通知、更新与主题**：测速中同步窗口标题进度，测完自动弹出推荐节点条与系统桌面通知；内置「关于」弹窗（含软件信息、GitHub 快捷入口与可开关的启动自动静默更新检测），检测到新版本后自动弹出独立提醒弹窗，支持**前往更新**、**关闭**或**跳过此版本**；基于 CSS `light-dark()` 统一浅色 / 深色 / 跟随系统主题变量，支持弹窗焦点管理、菜单方向键导航、`aria-sort`、`prefers-reduced-motion` 与独立状态播报；支持 `Ctrl+Enter`（测速）、`Ctrl+F`（搜索）、`Ctrl+A`（全选）、`R`（复测）、`Esc`（关闭浮层）快捷键。
- **灵活筛选与安全导出**：
  - 支持按节点名 / 协议 / 国家 / 出口 IP 搜索，以及「全部 / 基准可达 / AI 全解锁 / 多国分流」带计数芯片与站点、国家下拉筛选（支持点击表头按国家排序与一键清除筛选）。
  - 支持导出 **仅代理列表（`proxies`）** 或 **完整 Clash 配置（`full_profile`，含 `7890` 端口、策略组与分流规则）**、按 IP 归属地智能重命名（含本地并发 DNS 预解析与 `ip-api` 限流退避）、仅导出可达节点，以及包含出口 IP、识别国家、多国分流与分站点国家列的防公式注入 **CSV 报告**。
- **隐私与数据安全**：
  - 渲染进程启用 `sandbox: true` 与 `contextIsolation: true`，后端仅绑定 `127.0.0.1` 随机端口并校验随机 Bearer Token。
  - 订阅链接与最近配置经 Electron `safeStorage`（系统 DPAPI / Keychain）加密保存；本地历史记录剥离节点密码与密钥字段，并支持单条删除或清空。

### 2. 命令行与自动化（CLI）
- **多平台单文件执行**：无额外 Clash/Mihomo 外部进程依赖；Windows 便携包内自带 `resources\clash-speedtest.exe`，Windows / macOS / Linux 均可直接通过 `go install` 或源码自行编译单文件可执行程序。
- **灵活筛选与提前结束**：支持正则匹配（`-f`）、关键词屏蔽（`-b`），以及达到指定达标节点数后自动停止测试（`-early-stop`）。
- **智能重命名与模板**：支持按 IP 归属地与测速结果自动重命名节点，并可通过 `-rename-template` 自定义 Go 模板输出格式。
- **结果导出与 CI 上传**：支持按延迟、丢包率与上下行速率过滤后输出 Clash YAML，或自动推送结果至 GitHub Gist / GitHub 仓库文件。

---

## 快速开始

### 方式 A：直接下载可执行版本（推荐普通用户）
1. **桌面免安装便携版（Windows x64，带图形界面）**：从 Releases 下载 **`Clash-Speedtest-Desktop-win-x64-portable-<版本号>.zip`**（例如 `Clash-Speedtest-Desktop-win-x64-portable-1.1.1.zip`，约 `128 MB`）并解压到任意文件夹，双击 **`Clash-Speedtest-Desktop.exe`** 即可运行（无需安装 Go 或 Node.js）。
2. **数据便携隔离**：便携版包含根目录 `PORTABLE` 标记文件，所有设置与加密缓存均保存在同目录 `data\` 下，删除目录即可彻底卸载。
3. **纯命令行版（CLI，无图形界面）**：便携包内自带 `resources\clash-speedtest.exe`；macOS / Linux 或仅需 CLI 的用户，请参照下文「命令行（CLI）用法」通过 `go install` 或源码自行编译。**命令行版需在终端通过 `-c` 传入配置运行，直接双击会因未指定配置文件而立即退出。**

### 方式 B：从源码运行桌面端（Windows / macOS / Linux）

前置环境：**Go 1.24+** 与 **Node.js 20+**。

1. 安装 Electron 运行时依赖：
   ```bash
   cd electron
   npm install
   cd ..
   ```
2. 启动桌面测速台：
   - **Windows**：双击或执行 `start-desktop.bat`（每次启动前会自动增量编译 `clash-speedtest.exe`）。
   - **macOS / Linux**：
     ```bash
     chmod +x start-desktop.sh
     ./start-desktop.sh
     ```
3. 自行构建 Windows 免安装便携包（输出至 `dist/`）：
   ```powershell
   npm --prefix electron run pack:portable
   # 或直接运行：powershell -ExecutionPolicy Bypass -File .\scripts\build-portable-win.ps1
   ```

---

## 注意事项（Prerequisites）

### 路由器 / 旁路由 / TUN 环境
在 OpenWRT 或全局 TUN 代理环境下运行本工具时，建议临时关闭代理或为本程序配置 `DIRECT` 规则，避免二次转发影响真实带宽和延迟测速：
```yaml
rules:
  - PROCESS-NAME,clash-speedtest,DIRECT
```

### Windows CMD / PowerShell 参数引号
如果订阅 URL 含有 `&` 字符，在 Windows CMD / PowerShell 中请使用双引号包裹：
```bash
clash-speedtest -c "https://domain.com/api/v1/client/subscribe?token=secret&flag=meta"
```

---

## 命令行（CLI）用法

### 编译或安装二进制
```bash
# 直接通过 Go 安装 CLI
go install github.com/yin-hen/clash-speedtest-desktop@latest

# 或从本地源码构建
go build -tags=with_gvisor -o clash-speedtest .
# Windows:
go build -tags=with_gvisor -o clash-speedtest.exe .
```

### 参数说明（`clash-speedtest -h`）
```text
Usage of clash-speedtest:
  -b string
        block proxies by keywords, use | to separate multiple keywords (example: -b 'rate|x1|1x')
  -c string
        config file path, also support http(s) url
  -concurrent int
        download concurrent size (default 4)
  -download-size int
        download size for testing proxies (default 52428800)
  -early-stop int
        stop testing after this many results pass filters (0 disables)
  -f string
        filter proxies by name, use regexp (default ".+")
  -fast
        fast mode (alias for --speed-mode fast)
  -gist-address string
        github gist address or id for updating output (filename uses output basename)
  -gist-token string
        github gist token for updating output
  -listen string
        listen address for HTTP/SSE API server (default "127.0.0.1:0")
  -max-latency duration
        filter latency greater than this value (default 1s)
  -max-packet-loss float
        filter packet loss greater than this value(unit: %) (default 100)
  -min-download-speed float
        filter download speed less than this value(unit: MB/s) (default 5)
  -min-upload-speed float
        filter upload speed less than this value(unit: MB/s, full mode only) (default 2)
  -output string
        output config file path
  -rename
        rename nodes with IP location and speed (default true)
  -rename-template string
        name template for renaming (Go text/template). Placeholders: {{.Flag}}, {{.CountryCode}}, {{.Index}}, {{.Direction}}, {{.Speed}}, {{.SpeedUnit}}, {{.LatencyMs}}, {{.DownloadSpeedMBps}}, {{.UploadSpeedMBps}}. Empty = default format
  -repo-address string
        github repository address or owner/repo for updating output
  -repo-branch string
        repository branch for uploading output (default: repository default branch)
  -repo-file-path string
        repository file path for uploading output (default: output basename)
  -repo-token string
        github token for updating repository file
  -serve
        run local HTTP/SSE API server for desktop GUI
  -server-url string
        server url or direct download url (default "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg")
  -speed-mode string
        speed test mode: fast, download, full (default "download")
  -timeout duration
        timeout for testing proxies (default 5s)
  -ua string
        User-Agent for fetching config from http(s) URL (default: mihomo kernel UA, e.g. mihomo/1.10.0)
  -upload-size int
        upload size for testing proxies (full mode only) (default 20971520)
  -upload-timeout duration
        timeout for upload speed test (full mode only) (default 15s)
  -v    show version information
  -watch-stdin
        exit server when stdin closes (used by desktop parent process)
```

### 常用示例
```bash
# 1. 使用 HTTP 订阅链接测试（Mihomo 兼容节点建议带 flag=meta）
clash-speedtest -c "https://domain.com/api/v1/client/subscribe?token=secret&flag=meta"

# 2. 正则筛选香港节点并在本地文件中测速
clash-speedtest -c ~/.config/clash/config.yaml -f "HK|港"

# 3. 混合多个本地/远程配置源
clash-speedtest -c "https://domain.com/sub?flag=meta,/home/.config/clash/config.yaml"

# 4. 筛选低延迟高带宽节点并导出 YAML（满足 20 个后提前停止）
clash-speedtest -c "https://domain.com/sub?flag=meta" -output filtered.yaml -max-latency 800ms -min-download-speed 5 -early-stop 20

# 5. 快速延迟检测模式
clash-speedtest -c ~/.config/clash/config.yaml -f "HK" -fast

# 6. 上传结果到 GitHub Gist 或仓库
clash-speedtest -c config.yaml -output result.yaml -gist-token "ghp_xxx" -gist-address "https://gist.github.com/user/abc123"
clash-speedtest -c config.yaml -output result.yaml -repo-token "ghp_xxx" -repo-address "user/repo" -repo-file-path "configs/result.yaml"
```

---

## 自建测速服务端 & 测速原理

默认延迟探测使用 `https://www.gstatic.com/generate_204`，下载测速使用 `https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg`（因 `speed.cloudflare.com` 对部分代理 IP 容易返回 `403`）。当 `--server-url` 不带路径时（如自建 `download-server`），程序会自动使用 `/__down` 与 `/__up` 完成延迟与双向测速：

```bash
go build -o download-server ./download-server
./download-server

# 客户端测速
clash-speedtest --server-url "http://your-server-ip:8080" --speed-mode full
```

> 安全建议：切勿把订阅链接、Gist/Repo PAT 等凭据提交至公共 Git 仓库；桌面端历史与配置导出请妥善保管本地文件。

---

## 开发测试

```bash
# Go 静态检查与全量单元测试
go vet ./...
go test -count=1 ./...

# Electron 前端状态、防抖与无障碍辅助单元测试
npm --prefix electron test
```

## 开源协议与致谢

- 原项目：[faceair/clash-speedtest](https://github.com/faceair/clash-speedtest)
- 核心代理协议实现：[MetaCubeX/mihomo](https://github.com/MetaCubeX/mihomo)
- 许可证：[GPL-3.0](LICENSE)
