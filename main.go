package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yin-hen/clash-speedtest-desktop/gist"
	"github.com/yin-hen/clash-speedtest-desktop/ip"
	"github.com/yin-hen/clash-speedtest-desktop/output"
	"github.com/yin-hen/clash-speedtest-desktop/server"
	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
	"github.com/yin-hen/clash-speedtest-desktop/tui"
	mihomolog "github.com/metacubex/mihomo/log"
	"gopkg.in/yaml.v2"
)

// Version information injected via ldflags during build
var (
	version = "dev"
	commit  = "unknown"
)

var (
	configPathsConfig = flag.String("c", "", "config file path, also support http(s) url")
	filterRegexConfig = flag.String("f", ".+", "filter proxies by name, use regexp")
	blockKeywords     = flag.String("b", "", "block proxies by keywords, use | to separate multiple keywords (example: -b 'rate|x1|1x')")
	serverURL         = flag.String("server-url", "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg", "server url or direct download url")
	speedMode         = flag.String("speed-mode", "download", "speed test mode: fast, download, full")
	downloadSize      = flag.Int("download-size", 50*1024*1024, "download size for testing proxies")
	uploadSize        = flag.Int("upload-size", 20*1024*1024, "upload size for testing proxies (full mode only)")
	timeout           = flag.Duration("timeout", time.Second*5, "timeout for testing proxies")
	uploadTimeout     = flag.Duration("upload-timeout", time.Second*15, "timeout for upload speed test (full mode only)")
	concurrent        = flag.Int("concurrent", 4, "download concurrent size")
	outputPath        = flag.String("output", "", "output config file path")
	gistToken         = flag.String("gist-token", "", "github gist token for updating output")
	gistAddress       = flag.String("gist-address", "", "github gist address or id for updating output (filename uses output basename)")
	repoToken         = flag.String("repo-token", "", "github token for updating repository file")
	repoAddress       = flag.String("repo-address", "", "github repository address or owner/repo for updating output")
	repoFilePath      = flag.String("repo-file-path", "", "repository file path for uploading output (default: output basename)")
	repoBranch        = flag.String("repo-branch", "", "repository branch for uploading output (default: repository default branch)")
	maxLatency        = flag.Duration("max-latency", time.Second, "filter latency greater than this value")
	maxPacketLoss     = flag.Float64("max-packet-loss", 100, "filter packet loss greater than this value(unit: %)")
	minDownloadSpeed  = flag.Float64("min-download-speed", 5, "filter download speed less than this value(unit: MB/s)")
	minUploadSpeed    = flag.Float64("min-upload-speed", 2, "filter upload speed less than this value(unit: MB/s, full mode only)")
	earlyStop         = flag.Int("early-stop", 0, "stop testing after this many results pass filters (0 disables)")
	renameNodes       = flag.Bool("rename", true, "rename nodes with IP location and speed")
	renameTemplate    = flag.String("rename-template", "", "name template for renaming (Go text/template). Placeholders: {{.Flag}}, {{.CountryCode}}, {{.Index}}, {{.Direction}}, {{.Speed}}, {{.SpeedUnit}}, {{.LatencyMs}}, {{.DownloadSpeedMBps}}, {{.UploadSpeedMBps}}. Empty = default format")
	fastMode          = flag.Bool("fast", false, "fast mode (alias for --speed-mode fast)")
	versionFlag       = flag.Bool("v", false, "show version information")
	userAgent         = flag.String("ua", "", "User-Agent for fetching config from http(s) URL (default: mihomo kernel UA, e.g. mihomo/1.10.0)")
	serveMode         = flag.Bool("serve", false, "run local HTTP/SSE API server for desktop GUI")
	listenAddr        = flag.String("listen", "127.0.0.1:0", "listen address for HTTP/SSE API server")
	watchStdin        = flag.Bool("watch-stdin", false, "exit server when stdin closes (used by desktop parent process)")
)

func main() {
	flag.Parse()
	mihomolog.SetLevel(mihomolog.SILENT)

	// Handle version flag
	if *versionFlag {
		fmt.Printf("clash-speedtest version %s (commit %s)\n", version, commit)
		os.Exit(0)
	}

	if *serveMode {
		sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx, cancel := context.WithCancel(sigCtx)
		defer cancel()

		if *watchStdin {
			go func() {
				_, _ = io.Copy(io.Discard, os.Stdin)
				cancel()
			}()
		}

		err := server.ListenAndServe(ctx, *listenAddr, version, func(addr string) {
			fmt.Printf("READY http://%s\n", addr)
			_ = os.Stdout.Sync()
		})
		if err != nil {
			log.Fatalf("server failed: %s", err)
		}
		return
	}

	if *configPathsConfig == "" {
		fmt.Fprintln(os.Stderr, "请通过 -c 参数指定本地配置文件或订阅链接（示例: clash-speedtest -c config.yaml），查看帮助请加 -h。")
		fmt.Fprintln(os.Stderr, "如需带图形界面的桌面端，请下载 Clash-Speedtest-Desktop-win-x64-portable.zip 并双击 Clash-Speedtest-Desktop.exe。")
		log.Fatalln("please specify the configuration file")
	}

	var err error
	requestedMode := speedtester.SpeedModeFast
	if !*fastMode {
		requestedMode, err = speedtester.ParseSpeedMode(*speedMode)
		if err != nil {
			log.Fatalf("parse speed mode failed: %s", err)
		}
	}

	speedTester, err := speedtester.New(&speedtester.Config{
		ConfigPaths:      *configPathsConfig,
		FilterRegex:      *filterRegexConfig,
		BlockRegex:       *blockKeywords,
		ServerURL:        *serverURL,
		DownloadSize:     *downloadSize,
		UploadSize:       *uploadSize,
		Timeout:          *timeout,
		UploadTimeout:    *uploadTimeout,
		Concurrent:       *concurrent,
		MaxPacketLoss:    *maxPacketLoss,
		MaxLatency:       *maxLatency,
		MinDownloadSpeed: *minDownloadSpeed * 1024 * 1024,
		MinUploadSpeed:   *minUploadSpeed * 1024 * 1024,
		Mode:             requestedMode,
		OutputPath:       *outputPath,
		UserAgent:        *userAgent,
	})
	if err != nil {
		log.Fatalf("create speed tester failed: %s", err)
	}
	effectiveMode := speedTester.Mode()
	resultFilter := newResultFilter(effectiveMode)
	stopper, err := newEarlyStopper(*earlyStop, resultFilter)
	if err != nil {
		log.Fatalf("create early stopper failed: %s", err)
	}

	allProxies, err := speedTester.LoadProxies()
	if err != nil {
		log.Fatalf("load proxies failed: %s", err)
	}

	outputMode := output.DetermineOutputMode(output.IsTerminalFile)

	var tsvWriter *output.TSVWriter
	if outputMode == output.OutputModeTSV {
		var err error
		tsvWriter, err = output.NewTSVWriter(os.Stdout, effectiveMode)
		if err != nil {
			log.Fatalf("create TSV writer failed: %s", err)
		}
	}

	results := make([]*speedtester.Result, 0, len(allProxies))

	if outputMode == output.OutputModeInteractive {
		collectResults := *outputPath != ""
		// Run TUI for Interactive mode
		resultChannel := make(chan *speedtester.Result, len(allProxies))
		resultsDone := make(chan struct{})
		saveResult := make(chan error, 1)
		tuiCtx, tuiCancel := context.WithCancel(context.Background())
		defer tuiCancel()

		// Start testing in goroutine to send results to channel
		go func() {
			speedTester.TestProxiesWithContext(tuiCtx, allProxies, func(result *speedtester.Result) bool {
				if tuiCtx.Err() != nil {
					return false
				}
				if collectResults {
					results = append(results, result)
				}
				resultChannel <- result
				return stopper.ShouldContinue(result)
			})
			close(resultChannel)
			close(resultsDone)
		}()

		if collectResults {
			// Save results once tests finish or are cancelled on TUI exit.
			go func() {
				<-resultsDone
				results = output.SortResults(results, effectiveMode)
				saveResult <- saveConfig(results, resultFilter)
			}()
		}

		// Create and run TUI
		p := tea.NewProgram(
			tui.NewTUIModel(effectiveMode, len(allProxies), resultChannel),
			tea.WithAltScreen(),
			tea.WithMouseAllMotion(),
		)
		if _, err := p.Run(); err != nil {
			tuiCancel()
			<-resultsDone
			log.Fatalf("TUI failed: %s", err)
		}
		tuiCancel()
		<-resultsDone

		if !collectResults {
			return
		}

		fmt.Println("正在解析归属地并保存配置...")
		err = <-saveResult
		if err != nil {
			log.Fatalf("save config file failed: %s", err)
		}
		fmt.Printf("\nsave config file to: %s\n", *outputPath)
		return
	}

	// TSV mode: collect results synchronously
	speedTester.TestProxiesUntil(allProxies, func(result *speedtester.Result) bool {
		results = append(results, result)

		if tsvWriter != nil {
			if err := tsvWriter.WriteRow(result, len(results)-1); err != nil {
				log.Printf("write TSV row failed: %s", err)
			}
		}
		return stopper.ShouldContinue(result)
	})

	results = output.SortResults(results, effectiveMode)

	if *outputPath != "" {
		err = saveConfig(results, resultFilter)
		if err != nil {
			log.Fatalf("save config file failed: %s", err)
		}
		fmt.Printf("\nsave config file to: %s\n", *outputPath)
	}
}

func saveConfig(results []*speedtester.Result, filter resultFilter) error {
	filtered := make([]*speedtester.Result, 0, len(results))
	servers := make([]string, 0, len(results))
	for _, result := range results {
		if !filter.Match(result) {
			continue
		}
		if result.ProxyConfig["name"] == nil || result.ProxyConfig["server"] == nil {
			continue
		}
		filtered = append(filtered, result)
		if *renameNodes {
			if s := extractServerString(result.ProxyConfig["server"]); s != "" {
				servers = append(servers, s)
			}
		}
	}

	if *renameNodes && len(servers) > 0 {
		_ = ip.PrefetchIPLocations(servers)
	}

	proxies := make([]map[string]any, 0, len(filtered))
	nameCount := make(map[string]int) // Track per-country counter
	usedNames := make(map[string]int) // Guarantee unique exported node names
	renameFailures := 0

	for _, result := range filtered {
		proxyConfig := make(map[string]any, len(result.ProxyConfig))
		for k, v := range result.ProxyConfig {
			proxyConfig[k] = v
		}
		finalName := fmt.Sprint(proxyConfig["name"])
		if *renameNodes {
			serverStr := extractServerString(proxyConfig["server"])
			location, err := ip.GetIPLocation(serverStr)
			if err != nil || location.CountryCode == "" {
				renameFailures++
			} else {
				name, err := ip.GenerateNodeNameFromTemplate(*renameTemplate, location.CountryCode, result.Latency, result.DownloadSpeed, result.UploadSpeed, nameCount)
				if err != nil {
					log.Printf("rename template parse error: %s, use default name", err)
					name = ip.GenerateNodeName(location.CountryCode, result.Latency, result.DownloadSpeed, result.UploadSpeed, nameCount)
				}
				finalName = name
			}
		}
		proxyConfig["name"] = ip.UniqueNodeName(finalName, usedNames)
		proxies = append(proxies, proxyConfig)
	}
	if renameFailures > 0 {
		log.Printf("warning: %d node(s) kept original name due to geolocation lookup failure", renameFailures)
	}

	config := &speedtester.RawConfig{
		Proxies: proxies,
	}
	yamlData, err := yaml.Marshal(config)
	if err != nil {
		return err
	}

	if err := os.WriteFile(*outputPath, yamlData, 0o644); err != nil {
		return err
	}
	outputFilename := filepath.Base(filepath.Clean(*outputPath))

	if *gistToken != "" && *gistAddress != "" {
		uploader := gist.NewUploader(nil)
		if err := uploader.UpdateFile(*gistToken, *gistAddress, outputFilename, yamlData); err != nil {
			log.Printf("update gist failed: %s", err)
		}
	}

	if *repoToken != "" && *repoAddress != "" {
		uploader := gist.NewUploader(nil)
		repositoryFilePath := strings.TrimSpace(*repoFilePath)
		if repositoryFilePath == "" {
			repositoryFilePath = outputFilename
		}
		if err := uploader.UpdateRepoFile(*repoToken, *repoAddress, repositoryFilePath, *repoBranch, yamlData); err != nil {
			log.Printf("update repo file failed: %s", err)
		}
	}

	return nil
}

func extractServerString(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
