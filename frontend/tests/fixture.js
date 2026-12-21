const comparison = location.search === '?layout'
const sites = [
  'Google',
  'ChatGPT',
  'Gemini',
  'Claude',
  'GitHub',
  ...(comparison ? ['Netflix', 'YouTube'] : []),
].map((name) => ({
  id: name.toLowerCase(),
  name,
  enabled: true,
  builtin: true,
  url: 'https://example.com',
}))
let handle,
  stop = false,
  saved
const nodes = Array.from({ length: comparison ? 55 : 1000 }, (_, i) => {
  const region = ['JP Tokyo', 'SG Singapore', 'US Seattle', 'HK Hong Kong'][i % 4]
  return {
    name: region + ' ' + String(i + 1).padStart(4, '0'),
    type: ['Vless', 'Trojan', 'Shadowsocks'][i % 3],
    server: 'example.com',
    port: '443',
  }
})
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
window.runtime = {
  EventsOn: (key, cb) => {
    handle = cb
    return () => {}
  },
  OnFileDrop() {},
  OnFileDropOff() {},
  WindowSetLightTheme() {
    window.captionTheme = 'light'
  },
  WindowSetDarkTheme() {
    window.captionTheme = 'dark'
  },
  WindowSetSystemDefaultTheme() {
    window.captionTheme = 'auto'
  },
}
window.go = {
  main: {
    Desktop: {
      Defaults: async () => sites,
      Preferences: async () =>
        JSON.stringify({ configInput: 'demo.yaml', autoCheck: false, collapsed: comparison }),
      Profiles: async () => [
        {
          Name: comparison
            ? 'Clash Verge Rev · 示例订阅'
            : 'Clash Verge Rev · 示例订阅 · ' + '长配置名称'.repeat(8),
          Path: 'demo.yaml',
        },
      ],
      SavePreferences: async () => {},
      Inspect: async () => nodes,
      Run: async (ID, req, retest) => {
        const Nodes = req.targetNames ? nodes.filter((r) => req.targetNames.includes(r.name)) : nodes
        stop = false
        handle({ ID, Nodes })
        const Results = []
        await pause(retest ? 450 : 480)
        for (let i = 0; i < Nodes.length && !stop; i += 25) {
          const batch = Nodes.slice(i, i + 25).map((n, j) => {
            const idx = i + j
            const latencyMs = retest ? 34 : 86 + ((idx * 19) % 320)
            const region = n.name.slice(0, 2),
              multiRegion = idx % 6 === 3
            return {
              proxyName: n.name,
              proxyType: n.type,
              server: n.server,
              port: n.port,
              exitIp: '192.0.2.1',
              latencyMs,
              packetLoss: 0,
              jitterMs: 3,
              multiRegion,
              siteRegions: multiRegion ? [region, 'JP'] : [region],
              downloadSpeed: 0,
              uploadSpeed: 0,
              siteResults: sites.flatMap((s, k) => {
                if (comparison && idx === 24 && s.id === 'gemini') return []
                const error =
                  comparison &&
                  ((idx === 20 && s.id === 'gemini') ||
                    (idx === 4 && s.id === 'github') ||
                    (idx === 10 && s.id === 'netflix'))
                return [
                  {
                    ...s,
                    status: error ? 'error' : idx % 5 === 2 && s.id === 'gemini' ? 'blocked' : 'available',
                    region: error ? '' : multiRegion && k === 1 ? 'JP' : region,
                    latency_ms: error ? 0 : latencyMs + k * 13,
                    status_code: error ? 0 : 200,
                    detail: '模拟结果',
                  },
                ]
              }),
            }
          })
          Results.push(...batch)
          handle({ ID, Updates: batch.map((Node) => ({ Stage: 'done', Node })) })
          await pause(18)
        }
        return { Cancelled: stop, Results }
      },
      Stop: async () => {
        stop = true
      },
      Remember: async (r) => {
        saved = r
      },
      ListHistory: async () => (saved ? [{ ...saved, Count: saved.Results.length }] : []),
      Recall: async () => saved,
      Forget: async () => {
        saved = null
      },
    },
  },
}
