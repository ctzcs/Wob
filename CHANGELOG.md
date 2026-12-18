# Changelog

All notable changes to **Wob** will be documented in this file.

## 0.1.3

- Fixed `GitHub API 返回 HTTP 403` rate-limit errors during in-app update checks on shared proxy/VPN IPs
- Added zero-rate-limit update discovery: reads `latest.json` from `github.com/.../releases/latest/download/latest.json` first, falls back to `releases/latest` 302 redirect + `HEAD` asset probe, and only falls back to `api.github.com` as a last resort
- Updated GitHub Actions release workflow to automatically generate and attach `latest.json` with release notes and asset metadata

## 0.1.2

- Added native **OpenCode Go** plan preset (`https://opencode.ai/inference/go/v1`) and smart multi-protocol `opencode_go` adapter (also powering **OpenCode Zen**)
- Automatically resolves each model's wire protocol (`chat-completions`, `responses`, `messages`, `generate-content`) and exact per-protocol `base_url` from `/models`
- Automatically omits `temperature` for models declaring `capabilities.temperature: false` (e.g. `claude-haiku-5-5`, `kimi-k3.1-pro`, `minimax-m4`, `gemini-4-argon`), strips accidental `opencode-go/` prefixes, filters non-chat models out of model discovery, and attaches `x-opencode-session`

## 0.1.1

- Added native **OpenCode Server** protocol (`opencode`) connecting to local or remote `opencode serve` (`/session`, `/event` SSE streaming, `/config/providers` model discovery, Basic Auth, automatic ephemeral session cleanup, and synchronous fallback)
- Added **OpenCode Zen** preset (`https://opencode.ai/zen/v1`) for OpenCode's hosted gateway
- Set default GitHub update repository to `ctzcs/Wob`

## 0.1.0

- Initial Windows release built with MyGo + React + TypeScript (pure Go, zero cgo)
- Multi-protocol AI aggregation engine: OpenAI Chat Completions (DeepSeek / OpenRouter / SiliconFlow / Qwen / Kimi), OpenAI Responses, Anthropic Messages, Google Gemini, Ollama Native, and Custom HTTP JSON/SSE
- Parallel multi-model streaming comparison and priority-ordered automatic fallback
- Windows global hotkey selection capture, optional mouse hover trigger icon, and Logitech MX Master compatible mouse side-button trigger (`XButton1` / `XButton2` / `Middle` / `VK_BROWSER_BACK` / `VK_BROWSER_FORWARD`)
- In-app version display and auto-update (supports both MyGo signed delta updates and GitHub Releases self-update)
