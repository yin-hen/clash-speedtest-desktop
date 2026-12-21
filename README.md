# Clash Speedtest Desktop v1 与命令行工具

[返回 MihomoLens 首页](https://github.com/yin-hen/MihomoLens/tree/main) · [迁移到 v2](https://github.com/yin-hen/MihomoLens/blob/main/docs/MihomoLens.md#从-v1-迁移) · [历史发行包](https://github.com/yin-hen/MihomoLens/releases)

本分支 `legacy/v1` 保留 Electron 桌面端、配套的 HTTP/SSE 服务和独立命令行工具，包含导出历史记录到 MihomoLens 的功能。新版桌面端请使用 `main`。项目早期基于 [faceair/clash-speedtest](https://github.com/faceair/clash-speedtest) 开发，沿用 [GPL-3.0](LICENSE) 许可证。

## Electron 桌面端

![Clash Speedtest Desktop v1 的测速界面](docs/preview.png)

v1 使用 Electron 界面和本地 Go 测速服务。它可以读取本机配置、订阅和 YAML 文件，检测站点、识别出口地区、测量上下行速度，并将筛选结果导出为 Clash 配置或 CSV。

- **Windows 便携版**。解压 `Clash-Speedtest-Desktop-win-x64-portable-<版本号>.zip`，运行 `Clash-Speedtest-Desktop.exe`。保留根目录的 `PORTABLE` 文件，设置和缓存会写入同目录的 `data\`。
- **选择节点**。拖入 YAML 或在配置框选择本机与最近配置。可以先用「快速」模式，再勾选部分节点切换到「完整」复测。右键菜单、行内按钮和节点详情都支持单节点复测。
- **查看结果**。搜索节点名、协议、国家或出口 IP，通过「基准可达」「AI 全解锁」「多国分流」筛选节点。切换「完整」「延迟」「国家」可调整站点列的显示内容。
- **导出与备份**。支持节点列表、含策略组与规则的完整 Clash 配置及 CSV 报告。按 IP 归属地重命名需要访问外部服务。YAML 含连接凭据，请妥善保管。
- **迁移到 v2**。已发布的 v1.1.1 没有迁移按钮。请从当前仓库启动 Electron 兼容版，再选「更多 → 历史记录 → 导出到 MihomoLens」。请使用原来的 Windows 账户，并先备份便携版数据。

### 从源码运行

准备 Go 1.24 或更高版本和 Node.js 20 或更高版本。在仓库根目录安装依赖。

```sh
npm --prefix electron ci
```

Windows 上运行 `start-desktop.bat`。macOS 或 Linux 上执行以下命令。

```sh
chmod +x start-desktop.sh
./start-desktop.sh
```

在 Windows 上运行 `npm --prefix electron run pack:portable` 可在 `dist/` 下生成 v1 便携包。

## 命令行工具

Windows 便携包中的 `resources\clash-speedtest.exe` 可单独运行。也可以在仓库根目录用 Go 编译，使用 `-c` 指定本地配置或订阅地址。

```powershell
# Windows
go build -tags=with_gvisor -o clash-speedtest.exe .
.\clash-speedtest.exe -c .\config.yaml -fast
```

```sh
# macOS / Linux
go build -tags=with_gvisor -o clash-speedtest .
./clash-speedtest -c ./config.yaml -fast
```

### 常用示例

以下示例使用 macOS / Linux 命令格式。在 PowerShell 中请将 `./clash-speedtest` 换成 `.\clash-speedtest.exe`。含 `&` 的订阅地址请用双引号包裹。

```sh
# 只测试名称包含 HK 或「港」的节点
./clash-speedtest -c ./config.yaml -f "HK|港" -fast

# 混合本地配置与订阅
./clash-speedtest -c "https://example.com/sub?flag=meta,./config.yaml"

# 筛选延迟和下载速度达标的节点，找到 20 个后停止
./clash-speedtest -c ./config.yaml -output filtered.yaml -max-latency 800ms -min-download-speed 5 -early-stop 20

# 运行包含上传的完整测试
./clash-speedtest -c ./config.yaml -speed-mode full
```

CLI 支持 `-rename-template` 自定义重命名模板，也支持向 GitHub Gist 或仓库写入输出文件。配置中可能含有连接凭据，请核对目标的访问权限，避免将真实订阅、密钥和导出的节点文件提交到公开仓库。

<details>
<summary>查看完整参数列表（clash-speedtest -h）</summary>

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

</details>

## 测速环境与自建服务

如果系统代理、路由器代理或 TUN 再次转发测速流量，结果可能受到影响。可以在代理配置中让测速进程直连。

```yaml
rules:
  - PROCESS-NAME,clash-speedtest,DIRECT
```

默认延迟探测使用 `https://www.gstatic.com/generate_204`。自建服务提供 `/__down` 与 `/__up`，可在仓库根目录构建后进行本机验证。

```sh
go build -o speedtest-server ./download-server
./speedtest-server -addr 127.0.0.1:8080
```

要通过远端节点测速，请先将服务部署到节点可访问的地址。将下面的示例域名替换为该服务的实际地址，保留域名后的路径为空。

```sh
./clash-speedtest -c ./config.yaml -server-url "https://speed.example.com" -speed-mode full
```

## 本地验证

```sh
go vet ./...
go test -count=1 ./...
npm --prefix electron test
```
