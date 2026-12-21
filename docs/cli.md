# MihomoLens 命令行工具

[返回项目首页](../README.md) · [桌面版使用指南](MihomoLens.md)

命令行工具保留 `clash-speedtest` 这个可执行文件名，适合在终端和自动化脚本中使用。Windows、macOS 和 Linux 均可运行。CLI 和桌面版的默认模式、传输大小各自独立，以下参数以 CLI 的 `-h` 输出为准。

## 构建和运行

准备 Go 1.24 或更高版本。在仓库根目录编译，用 `-c` 指定本地配置或订阅地址。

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

## 常用示例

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

[开发与测试命令](v2-development.md#本地验证)涵盖根目录 Go 模块与新版桌面端。
