<h1 align="center">
  <img src="desktop/assets/mihomolens.svg" width="60" height="60" alt=""><br>
  MihomoLens
</h1>

<p align="center"><strong>在一张表里比较 Clash / Mihomo 节点的延迟、站点可用性和上下行速度。</strong></p>
<p align="center">
  Windows x64 · v2.0.0 · <a href="docs/MihomoLens.md">使用指南</a> · <a href="docs/v2-development.md">构建与开发</a> · <a href="LICENSE">GPL-3.0</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/mihomolens-preview-dark.png">
  <img src="docs/mihomolens-preview.png" alt="MihomoLens v2 主界面，用 17 个模拟节点对比 7 个站点的可用性、地区和延迟">
</picture>

*图中使用虚构节点和模拟数据，仅演示界面与操作。实际结果取决于线路、目标站点和测试时间。*

MihomoLens 在 [faceair/clash-speedtest](https://github.com/faceair/clash-speedtest) 的基础上开发，借鉴了原项目直接读取配置、通过内置 Mihomo 核心测试节点的思路。无需另行启动 Clash 或切换系统代理。v2 重构了桌面界面和测速流程，可以先找出能访问目标站点的节点，再单独比较它们的速度。

## 第一次测速

1. **选择配置。** 在顶栏选择本机配置、拖入 YAML 文件，或粘贴订阅链接。想只测几个节点，可以点「预览」勾选后直接测速。
2. **选择站点。** 点击「站点」勾选常用服务。默认启用 Google、ChatGPT、Gemini、Claude、GitHub、Netflix 和 YouTube，还可以添加自定义检测网址。
3. **先用「快速」模式。** 点击「开始测速」，表格会逐步显示延迟、地区和各站点的结果。底栏显示进度、耗时和平均延迟，完成后可点击推荐节点查看详情。
4. **筛选后复测。** 在「全部站点」里选择「Gemini 可用」，勾选感兴趣的节点，切换到「下载」或「完整」，然后点「复测」。这样只对选中的节点进行大流量测试。

| 模式 | 检测内容 | 默认每个节点的传输测试量 |
| --- | --- | --- |
| 快速 | 基准延迟、丢包、抖动、出口和站点可用性 | 仅发送探测请求 |
| 下载 | 快速模式的全部内容，加下载速度 | 下载 20 MB |
| 完整 | 下载模式的全部内容，加上传速度 | 下载 20 MB，上传 10 MB |

下载和上传会消耗实际流量。可以在「设置」里调整测试大小、并发、超时和测速地址。

## 怎么读这张表

**先看目标站点。** 点击「Gemini」列，节点会按 **✓ 可用 → × 受限 → ! 失败 → — 未测** 分组。第一次点击时组内延迟从低到高，再点一次只反转组内顺序，可用节点始终排在前面。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/mihomolens-gemini-dark.png">
  <img src="docs/mihomolens-gemini.png" alt="模拟结果按 Gemini 排序。可用的 JP 815 ms 排在受限的 CN 612 ms 前面，随后是检测失败和未测的节点">
</picture>

上图中，「日本 · 东京 01」的 Gemini 结果是 **✓ JP 815 ms**。「新加坡 · 线路 01」虽然只用了 **612 ms** 就收到响应，但结果是 **× CN**，所以排在可用组之后。站点返回得快，仍有可能返回地区限制页面。

**再看各站点识别的地区。** 同一个「日本 · 东京 01」节点，Gemini 识别为 `JP`，Netflix 识别为 `SG`，所以「识别地区」显示 `JP/SG`。节点名称由配置提供，具体服务的检测结果要看对应的站点列。示例中的地区和状态仅用于说明读表方法。

| 想做什么 | 在界面上怎么操作 |
| --- | --- |
| 同时找出几个 AI 服务都可用的节点 | 点「AI 全解锁」。只统计已启用的 ChatGPT、Gemini 和 Claude，且至少要启用一个。 |
| 找出不同站点识别为不同地区的节点 | 点「多国分流」，再切换到「仅地区」横向比较。 |
| 查找某条线路或排查失败原因 | 按 `Ctrl+F` 搜索名称、协议、IP 或地区。点节点名查看出口 IP、抖动、丢包率和各站点的响应详情。 |
| 复测或导出一部分结果 | 先筛选，再勾选节点。没有勾选时，操作范围是当前列表中所有已完成的节点。 |
| 保存配置或查看以往结果 | 当前结果可导出 Clash 节点列表、完整 YAML 配置或 CSV 报告。「历史记录」最多保留 50 条，历史快照只支持导出 CSV。 |

站点检测反映当次请求收到的响应，具体账号能否使用某项功能还取决于服务方。**导出的 YAML 含节点连接凭据，请勿公开分享。**

## 获取与运行

Windows 桌面版适用于 Intel 和 AMD 的 x64 处理器，需要 Microsoft Edge WebView2 Runtime。

可在 [Releases](https://github.com/yin-hen/MihomoLens/releases) 查看已发布的文件。Windows 桌面包以 `-windows-x64.zip` 结尾，例如 `MihomoLens-2.0.0-windows-x64.zip`。完整解压后，双击 `MihomoLens.exe` 启动。

要从 `main` 分支构建桌面版，请准备 PowerShell 7、Go 1.26+ 和 Node.js 24。

```powershell
git clone https://github.com/yin-hen/MihomoLens.git
cd MihomoLens
./scripts/build-mihomolens.ps1
```

构建产物在 `dist/`。v2 采用 Go、Mihomo、Wails、Svelte 5 和 TypeScript。详见[使用指南](docs/MihomoLens.md)和[开发与验证](docs/v2-development.md)。

在终端或自动化脚本中测速，可以单独构建 [clash-speedtest 命令行工具](docs/cli.md)。CLI 与桌面端共用测速核心，支持 Windows、macOS 和 Linux。

## 鸣谢

特别感谢 **[faceair](https://github.com/faceair)** 开源 **[clash-speedtest](https://github.com/faceair/clash-speedtest)**。原项目将订阅解析、节点连接和测速整合在一个工具中，为 MihomoLens 的测速核心和后续桌面端开发打下了基础。

感谢 [MetaCubeX/mihomo](https://github.com/MetaCubeX/mihomo) 提供代理协议支持，感谢 [Wails](https://github.com/wailsapp/wails) 和 [Svelte](https://github.com/sveltejs/svelte) 为新版桌面界面提供支持。

## 旧版 Clash Speedtest Desktop

`main` 只提供 MihomoLens v2 桌面端。旧版 Electron 源码、启动脚本和历史导出工具已归档到 [`legacy/v1` 分支](https://github.com/yin-hen/MihomoLens/tree/legacy/v1)。需要带回旧版记录时，请参阅[迁移步骤](docs/MihomoLens.md#从-v1-迁移)。
