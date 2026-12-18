import { useMemo, useState } from "react";
import { CheckCircle2, Eye, EyeOff, Loader2, Plus, RefreshCw, Trash2, X, XCircle } from "lucide-react";
import {
  Settings,
  type CustomHTTPConfig,
  type Protocol,
  type Provider,
  type ProviderPreset,
  type TestResult,
} from "../mygo";
import { PROTOCOLS } from "../lib/protocols";

interface ProviderEditorModalProps {
  initial?: Provider | null;
  presets: ProviderPreset[];
  onClose: () => void;
  onSave: (provider: Provider) => void;
}

const DEFAULT_CUSTOM_HTTP: CustomHTTPConfig = {
  method: "POST",
  path: "",
  bodyTemplate:
    '{"model":{{json_model}},"messages":[{"role":"system","content":{{json_system}}},{"role":"user","content":{{json_prompt}}}]}',
  responsePath: "choices.0.message.content",
  stream: false,
  streamDeltaPath: "choices.0.delta.content",
};

function makeNewProvider(preset?: ProviderPreset): Provider {
  const id = `prov-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
  if (!preset) {
    return {
      id,
      name: "DeepSeek",
      preset: "deepseek",
      protocol: "openai_chat",
      enabled: true,
      baseUrl: "https://api.deepseek.com",
      apiKey: "",
      model: "deepseek-chat",
      temperature: 0.2,
      timeoutSec: 45,
    };
  }
  return {
    id,
    name: preset.name,
    preset: preset.key,
    protocol: preset.protocol,
    enabled: true,
    baseUrl: preset.baseUrl,
    apiKey: "",
    model: preset.defaultModel,
    temperature: 0.2,
    timeoutSec: 45,
    customHttp: preset.protocol === "custom_http" ? { ...DEFAULT_CUSTOM_HTTP } : undefined,
  };
}

export function ProviderEditorModal({
  initial,
  presets,
  onClose,
  onSave,
}: ProviderEditorModalProps) {
  const isEditing = Boolean(initial);
  const [form, setForm] = useState<Provider>(() =>
    initial
      ? {
          ...initial,
          customHeaders: initial.customHeaders ? { ...initial.customHeaders } : undefined,
          customHttp: initial.customHttp ? { ...initial.customHttp } : undefined,
        }
      : makeNewProvider(presets[0]),
  );

  const [showKey, setShowKey] = useState(false);
  const [headers, setHeaders] = useState<Array<{ key: string; value: string }>>(() =>
    Object.entries(initial?.customHeaders ?? {}).map(([key, value]) => ({ key, value })),
  );
  const [fetchedModels, setFetchedModels] = useState<string[]>([]);
  const [fetchingModels, setFetchingModels] = useState(false);
  const [fetchErr, setFetchErr] = useState("");
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<TestResult | null>(null);

  const activePreset = useMemo(
    () => presets.find((p) => p.key === form.preset),
    [presets, form.preset],
  );
  const protocolMeta = useMemo(
    () => PROTOCOLS.find((p) => p.value === form.protocol),
    [form.protocol],
  );

  const applyPreset = (preset: ProviderPreset) => {
    setForm((prev) => ({
      ...prev,
      name: isEditing ? prev.name : preset.name,
      preset: preset.key,
      protocol: preset.protocol,
      baseUrl: preset.baseUrl,
      model: preset.defaultModel,
      customHttp:
        preset.protocol === "custom_http"
          ? prev.customHttp ?? { ...DEFAULT_CUSTOM_HTTP }
          : prev.customHttp,
    }));
    setFetchedModels([]);
    setFetchErr("");
    setTestResult(null);
  };

  const buildPayload = (): Provider => {
    const cleanHeaders: Record<string, string> = {};
    for (const row of headers) {
      const k = row.key.trim();
      if (k) cleanHeaders[k] = row.value;
    }
    return {
      ...form,
      name: form.name.trim() || form.model || "未命名提供商",
      baseUrl: form.baseUrl.trim(),
      apiKey: form.apiKey.trim(),
      model: form.model.trim(),
      customHeaders: Object.keys(cleanHeaders).length > 0 ? cleanHeaders : undefined,
      customHttp:
        form.protocol === "custom_http"
          ? form.customHttp ?? { ...DEFAULT_CUSTOM_HTTP }
          : undefined,
    };
  };

  const handleFetchModels = async () => {
    setFetchingModels(true);
    setFetchErr("");
    try {
      const list = await Settings.fetchModels(buildPayload());
      setFetchedModels(list);
      if (list.length > 0 && !form.model) {
        setForm((prev) => ({ ...prev, model: list[0] }));
      }
    } catch (err) {
      setFetchErr(err instanceof Error ? err.message : String(err));
    } finally {
      setFetchingModels(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await Settings.testProvider(buildPayload());
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        latencyMs: 0,
        error: err instanceof Error ? err.message : String(err),
      });
    } finally {
      setTesting(false);
    }
  };

  const suggestedModels = fetchedModels.length > 0 ? fetchedModels : activePreset?.suggestedModels ?? [];

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <strong style={{ fontSize: 15 }}>
            {isEditing ? `编辑 AI 提供商：${initial?.name}` : "添加 AI 提供商"}
          </strong>
          <button className="btn-icon" onClick={onClose}>
            <X size={16} />
          </button>
        </div>

        <div className="modal-body">
          {!isEditing && presets.length > 0 && (
            <div className="form-field">
              <span className="form-label">快速选择预设模板</span>
              <div className="preset-grid">
                {presets.map((p) => (
                  <button
                    key={p.key}
                    type="button"
                    className={`preset-chip ${form.preset === p.key ? "selected" : ""}`}
                    onClick={() => applyPreset(p)}
                  >
                    <div style={{ fontWeight: 600, fontSize: 12.5 }}>{p.name}</div>
                    <div
                      style={{
                        fontSize: 11,
                        color: "var(--text-muted)",
                        marginTop: 2,
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                      }}
                    >
                      {p.defaultModel}
                    </div>
                  </button>
                ))}
              </div>
              {activePreset && <span className="form-hint">{activePreset.description}</span>}
            </div>
          )}

          <div className="form-grid">
            <div className="form-field">
              <label className="form-label">显示名称</label>
              <input
                className="input"
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                placeholder="例如：DeepSeek / 硅基流动 / Claude"
              />
            </div>

            <div className="form-field">
              <label className="form-label">兼容协议</label>
              <select
                className="select"
                value={form.protocol}
                onChange={(e) => {
                  const protocol = e.target.value as Protocol;
                  setForm((prev) => ({
                    ...prev,
                    protocol,
                    customHttp:
                      protocol === "custom_http"
                        ? prev.customHttp ?? { ...DEFAULT_CUSTOM_HTTP }
                        : prev.customHttp,
                  }));
                }}
              >
                {PROTOCOLS.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
              {protocolMeta && <span className="form-hint">{protocolMeta.hint}</span>}
            </div>

            <div className="form-field full">
              <label className="form-label">Base URL / API 地址</label>
              <input
                className="input"
                value={form.baseUrl}
                onChange={(e) => setForm({ ...form, baseUrl: e.target.value })}
                placeholder="https://api.deepseek.com"
              />
              <span className="form-hint">
                OpenAI 协议可填写根地址（自动补全 /v1/chat/completions）或完整端点地址。
              </span>
            </div>

            <div className="form-field full">
              <label className="form-label">
                {form.protocol === "opencode" ? "Server 密码 (OPENCODE_SERVER_PASSWORD，可选)" : "API Key"}
              </label>
              <div style={{ display: "flex", gap: 6 }}>
                <input
                  className="input"
                  type={showKey ? "text" : "password"}
                  value={form.apiKey}
                  onChange={(e) => setForm({ ...form, apiKey: e.target.value })}
                  placeholder={
                    form.protocol === "ollama"
                      ? "本地 Ollama 可留空"
                      : form.protocol === "opencode"
                        ? "未设置 OPENCODE_SERVER_PASSWORD 时留空（或填 username:password）"
                        : "sk-..."
                  }
                />
                <button
                  type="button"
                  className="btn"
                  onClick={() => setShowKey((v) => !v)}
                  title={showKey ? "隐藏" : "显示"}
                >
                  {showKey ? <EyeOff size={14} /> : <Eye size={14} />}
                </button>
              </div>
            </div>

            <div className="form-field full">
              <label className="form-label">模型名称 (Model)</label>
              <div style={{ display: "flex", gap: 6 }}>
                <input
                  className="input"
                  value={form.model}
                  onChange={(e) => setForm({ ...form, model: e.target.value })}
                  placeholder={
                    form.protocol === "opencode"
                      ? "providerID/modelID（例如 opencode-go/deepseek-v4.1-flash，留空使用 OpenCode 默认模型）"
                      : form.protocol === "opencode_go"
                        ? "例如 deepseek-v4.1-flash / claude-haiku-5-5 / gpt-5.6-luna（点右侧拉取全部套餐模型）"
                        : "deepseek-chat / claude-sonnet-4-20250514 / gemini-2.5-flash"
                  }
                />
                {form.protocol !== "custom_http" && (
                  <button
                    type="button"
                    className="btn"
                    onClick={handleFetchModels}
                    disabled={fetchingModels}
                  >
                    {fetchingModels ? <Loader2 size={14} className="spin" /> : <RefreshCw size={14} />}
                    拉取模型
                  </button>
                )}
              </div>
              {fetchErr && <span className="form-hint" style={{ color: "var(--danger)" }}>{fetchErr}</span>}
              {suggestedModels.length > 0 && (
                <div style={{ display: "flex", flexWrap: "wrap", gap: 5, marginTop: 4 }}>
                  {suggestedModels.slice(0, 12).map((m) => (
                    <button
                      key={m}
                      type="button"
                      className={`pill ${form.model === m ? "pill-accent" : ""}`}
                      style={{ border: "none", cursor: "pointer" }}
                      onClick={() => setForm({ ...form, model: m })}
                    >
                      {m}
                    </button>
                  ))}
                </div>
              )}
            </div>

            <div className="form-field">
              <label className="form-label">Temperature ({form.temperature.toFixed(2)})</label>
              <input
                type="range"
                min={0}
                max={1.5}
                step={0.05}
                value={form.temperature}
                onChange={(e) => setForm({ ...form, temperature: parseFloat(e.target.value) })}
              />
              <span className="form-hint">翻译建议 0.1 - 0.3，准确且稳定</span>
            </div>

            <div className="form-field">
              <label className="form-label">超时时间 (秒)</label>
              <input
                className="input"
                type="number"
                min={5}
                max={300}
                value={form.timeoutSec}
                onChange={(e) =>
                  setForm({ ...form, timeoutSec: Math.max(5, parseInt(e.target.value || "45", 10)) })
                }
              />
            </div>
          </div>

          {form.protocol === "custom_http" && (
            <div className="card" style={{ padding: 12, background: "var(--bg)" }}>
              <div className="form-label" style={{ marginBottom: 8 }}>
                自定义 HTTP 协议配置
              </div>
              <div className="form-grid">
                <div className="form-field">
                  <label className="form-label">HTTP Method</label>
                  <select
                    className="select"
                    value={form.customHttp?.method ?? "POST"}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        customHttp: { ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP), method: e.target.value },
                      })
                    }
                  >
                    <option value="POST">POST</option>
                    <option value="GET">GET</option>
                    <option value="PUT">PUT</option>
                  </select>
                </div>
                <div className="form-field">
                  <label className="form-label">附加路径 (可选)</label>
                  <input
                    className="input"
                    value={form.customHttp?.path ?? ""}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        customHttp: { ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP), path: e.target.value },
                      })
                    }
                    placeholder="/v1/translate"
                  />
                </div>
                <div className="form-field full">
                  <label className="form-label">JSON 请求体模板</label>
                  <textarea
                    className="textarea"
                    style={{ fontFamily: "Consolas, monospace", fontSize: 12 }}
                    value={form.customHttp?.bodyTemplate ?? DEFAULT_CUSTOM_HTTP.bodyTemplate}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        customHttp: {
                          ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP),
                          bodyTemplate: e.target.value,
                        },
                      })
                    }
                  />
                  <span className="form-hint">
                    支持变量：{"{{json_model}} {{json_system}} {{json_prompt}} {{json_text}} {{json_sourceLang}} {{json_targetLang}} {{apiKey}}"}
                  </span>
                </div>
                <div className="form-field">
                  <label className="form-label">响应提取路径 (点号分隔)</label>
                  <input
                    className="input"
                    value={form.customHttp?.responsePath ?? ""}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        customHttp: {
                          ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP),
                          responsePath: e.target.value,
                        },
                      })
                    }
                    placeholder="choices.0.message.content"
                  />
                </div>
                <div className="form-field">
                  <label className="form-label">流式 SSE 模式</label>
                  <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 4 }}>
                    <button
                      type="button"
                      className={`toggle ${form.customHttp?.stream ? "on" : ""}`}
                      onClick={() =>
                        setForm({
                          ...form,
                          customHttp: {
                            ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP),
                            stream: !form.customHttp?.stream,
                          },
                        })
                      }
                    >
                      <span className="toggle-knob" />
                    </button>
                    <span className="form-hint">启用后按 SSE data 行增量解析</span>
                  </div>
                </div>
                {form.customHttp?.stream && (
                  <div className="form-field full">
                    <label className="form-label">SSE 增量字段路径</label>
                    <input
                      className="input"
                      value={form.customHttp?.streamDeltaPath ?? ""}
                      onChange={(e) =>
                        setForm({
                          ...form,
                          customHttp: {
                            ...(form.customHttp ?? DEFAULT_CUSTOM_HTTP),
                            streamDeltaPath: e.target.value,
                          },
                        })
                      }
                      placeholder="choices.0.delta.content"
                    />
                  </div>
                )}
              </div>
            </div>
          )}

          {/* Custom Headers */}
          <div className="form-field">
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
              <span className="form-label">自定义请求头 (Custom Headers，可选)</span>
              <button
                type="button"
                className="btn btn-ghost"
                onClick={() => setHeaders((prev) => [...prev, { key: "", value: "" }])}
              >
                <Plus size={13} /> 添加 Header
              </button>
            </div>
            {headers.map((row, idx) => (
              <div key={idx} style={{ display: "flex", gap: 6, marginTop: 4 }}>
                <input
                  className="input"
                  placeholder="Header 名称，如 HTTP-Referer"
                  value={row.key}
                  onChange={(e) =>
                    setHeaders((prev) =>
                      prev.map((item, i) => (i === idx ? { ...item, key: e.target.value } : item)),
                    )
                  }
                />
                <input
                  className="input"
                  placeholder="值（支持 {{apiKey}}）"
                  value={row.value}
                  onChange={(e) =>
                    setHeaders((prev) =>
                      prev.map((item, i) => (i === idx ? { ...item, value: e.target.value } : item)),
                    )
                  }
                />
                <button
                  type="button"
                  className="btn-icon"
                  onClick={() => setHeaders((prev) => prev.filter((_, i) => i !== idx))}
                >
                  <Trash2 size={14} />
                </button>
              </div>
            ))}
          </div>

          {testResult && (
            <div
              className="card"
              style={{
                padding: 10,
                background: testResult.ok ? "var(--success-soft)" : "var(--danger-soft)",
                borderColor: testResult.ok ? "var(--success)" : "var(--danger)",
              }}
            >
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 6,
                  fontWeight: 600,
                  color: testResult.ok ? "var(--success)" : "var(--danger)",
                }}
              >
                {testResult.ok ? <CheckCircle2 size={15} /> : <XCircle size={15} />}
                {testResult.ok
                  ? `连接成功（${testResult.latencyMs} ms）`
                  : `连接失败（${testResult.latencyMs} ms）`}
              </div>
              <div style={{ fontSize: 12, marginTop: 4, wordBreak: "break-word" }}>
                {testResult.ok ? `示例译文：${testResult.reply || "(空)"}` : testResult.error}
              </div>
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={handleTest} disabled={testing}>
            {testing ? <Loader2 size={14} /> : null}
            {testing ? "测试中..." : "测试连接"}
          </button>
          <div style={{ display: "flex", gap: 8 }}>
            <button type="button" className="btn" onClick={onClose}>
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => onSave(buildPayload())}
            >
              保存提供商
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
