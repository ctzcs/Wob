import type { Protocol } from "../mygo";

export interface ProtocolMeta {
  value: Protocol;
  label: string;
  shortLabel: string;
  hint: string;
}

export const PROTOCOLS: ProtocolMeta[] = [
  {
    value: "openai_chat",
    label: "OpenAI Chat Completions (/v1/chat/completions)",
    shortLabel: "OpenAI Chat",
    hint: "兼容 DeepSeek、OpenAI、OpenRouter、硅基流动、通义千问、Kimi、OneAPI / NewAPI 等绝大多数中转与模型",
  },
  {
    value: "openai_responses",
    label: "OpenAI Responses (/v1/responses)",
    shortLabel: "Responses",
    hint: "OpenAI 新一代 Responses 流式协议",
  },
  {
    value: "anthropic",
    label: "Anthropic Messages (/v1/messages)",
    shortLabel: "Anthropic",
    hint: "Claude 官方及兼容代理，支持 Extended Thinking 思考过程",
  },
  {
    value: "gemini",
    label: "Google Gemini (:streamGenerateContent)",
    shortLabel: "Gemini",
    hint: "Google Gemini 原生 REST SSE 流式协议，支持思考模型",
  },
  {
    value: "ollama",
    label: "Ollama Native (/api/chat)",
    shortLabel: "Ollama",
    hint: "本地 Ollama 原生 NDJSON 流式协议，无需 API Key",
  },
  {
    value: "opencode_go",
    label: "OpenCode Go / Zen 智能路由 (自动适配多协议)",
    shortLabel: "OpenCode Go",
    hint: "自动读取 /models 元数据并按模型路由 OpenAI Chat / Responses / Anthropic / Gemini 协议，自动处理不支持 temperature 的模型",
  },
  {
    value: "opencode",
    label: "OpenCode Server (/session & /event)",
    shortLabel: "OpenCode",
    hint: "对接本地或远程 opencode serve（默认 http://127.0.0.1:4096），直接复用 OpenCode 中已配置的所有提供商与模型",
  },
  {
    value: "custom_http",
    label: "自定义 HTTP (JSON / SSE 模板)",
    shortLabel: "Custom HTTP",
    hint: "自定义请求体模板与 JSON 响应路径，兼容任意私有/非标准接口",
  },
];

export function protocolShortLabel(proto: Protocol): string {
  return PROTOCOLS.find((p) => p.value === proto)?.shortLabel ?? proto;
}
