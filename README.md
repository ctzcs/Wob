# Wob — Windows AI 多协议划词翻译 (MyGo)

基于 [MyGo](https://github.com/egoist/mygo)（纯 Go、零 cgo、Windows WebView2）构建的 Windows 划词翻译工具，支持聚合多种 AI 协议并提供多模型并行流式对比与故障自动降级。

## 核心特性

- **多协议 AI 聚合引擎**
  - **OpenAI Chat Completions** (`/v1/chat/completions`)：兼容 DeepSeek（含 `deepseek-reasoner` 思考过程折叠展示）、OpenAI、OpenRouter、硅基流动、通义千问、Kimi、OneAPI / NewAPI 等中转站
  - **OpenAI Responses** (`/v1/responses`)
  - **Anthropic Messages** (`/v1/messages`)：支持 Claude 官方与兼容代理、Extended Thinking 思考过程
  - **Google Gemini** (`:streamGenerateContent?alt=sse`)：支持原生流式与思考模型
  - **Ollama Native** (`/api/chat`)：本地模型 NDJSON 流式输出，无需 API Key
  - **OpenCode Go / Zen 智能路由协议**（`https://opencode.ai/inference/go/v1`、`https://opencode.ai/zen/v1`）：原生支持 OpenCode Go 月度订阅套餐与 Zen 网关，自动读取 `/models` 路由每个模型对应的真实协议（Chat Completions / Responses / Anthropic Messages / Gemini）与专属端点，并自动适配 `capabilities.temperature: false` 模型
  - **OpenCode Server 原生协议**（`/session`、`/event` SSE、`/config/providers`）：直接连接本地/远程 `opencode serve`（默认 `http://127.0.0.1:4096`），复用 OpenCode 中已配置的所有提供商与模型，支持自动拉取模型与临时会话自动清理
  - **自定义 HTTP 协议**：可配置请求方法、路径、请求头、JSON Body 模板与响应 JSON 路径（支持普通 JSON 与 SSE 流式）
- **聚合策略**
  - **多模型并行对比**：一次划词同时并发请求多个已启用模型，按卡片流式展示与耗时统计
  - **故障自动降级**：按优先级顺序调用，失败自动切换至备用提供商
- **Windows 划词体验**
  - **鼠标侧键直接呼出翻译**（默认启用 `鼠标侧键 1 / XButton1`，支持一键按下自动识别 `XButton1` / `XButton2` / `Middle`）：选中文字后按鼠标侧键立即弹出翻译窗，默认拦截侧键原功能防止浏览器误触发“后退/前进”，黑名单进程（如游戏）自动放行
  - **全局快捷键划词**（默认 `Alt+T`）：自动释放残留修饰键并模拟 `Ctrl+C`、轮询剪贴板序列号读取选区，支持自动恢复原剪贴板
  - **独立输入翻译快捷键**（默认 `Alt+Shift+T`）
  - **可选鼠标划词悬浮小图标**：纯 Go Win32 低级鼠标钩子（`WH_MOUSE_LL`），不抢占目标窗口焦点（`DisableFocus` + `ShowInactive`），支持进程黑名单与托盘一键开关
  - **智能中英互译 + 单词词典模式**：自动识别语言并在源/目标语言相同时自动反转；单词自动输出音标、词性与例句
  - **系统托盘常驻、单实例保护、开机自启、本地翻译历史**
  - **版本管理与应用内自动更新**：支持 MyGo 原生签名增量更新，也支持直接配置 GitHub 仓库通过 Releases 检查、带进度下载并自动替换/启动安装程序更新

## 发布新版本 (GitHub Actions)

推送 `v*` 标签（如 `git tag v0.2.0 && git push origin v0.2.0`）会自动触发 `.github/workflows/release.yml` 构建 Windows 独立版 `Wob.exe` 与安装程序并发布到 GitHub Releases。

## 开发与构建

环境要求：Go 1.27.3+、Node.js 22+（Windows 10/11 内置 WebView2 Runtime）。

```powershell
# 安装前端依赖
npm install

# 生成 Go -> TypeScript RPC 绑定 (src/mygo.ts)
npm run generate

# 开发模式（Vite 热更新 + MyGo 窗口）
npm run dev

# 运行全部单元测试
go test -v ./...

# 打包 Windows 独立可执行文件与安装程序 (build/windows-amd64/)
npm run build
```

## 配置文件位置

配置与历史记录保存在 `%AppData%\Wob\`（`config.json` 与 `history.json`）。
