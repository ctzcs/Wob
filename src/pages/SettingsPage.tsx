import { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  Bot,
  Check,
  Copy,
  Download,
  ExternalLink,
  History as HistoryIcon,
  Info,
  Keyboard,
  Languages,
  Layers,
  Loader2,
  MousePointerClick,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  Sliders,
  Square,
  Trash2,
} from "lucide-react";
import {
  History,
  Settings,
  Translator,
  Updates,
  events,
  type AggregationMode,
  type AppConfig,
  type AppInfo,
  type HistoryEntry,
  type InstallResult,
  type LanguageOption,
  type MouseTriggerButton,
  type Provider,
  type ProviderPreset,
  type ThemeMode,
  type UpdateInfo,
  type UpdateProgress,
} from "../mygo";
import { ProviderCard } from "../components/ProviderCard";
import { ProviderEditorModal } from "../components/ProviderEditorModal";
import { useTranslationSession } from "../hooks/useTranslationSession";
import { protocolShortLabel } from "../lib/protocols";

type TabKey = "workbench" | "providers" | "triggers" | "translation" | "history" | "updates";

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function mouseButtonLabel(btn: MouseTriggerButton): string {
  switch (btn) {
    case "xbutton1":
      return "鼠标侧键 1 (后退)";
    case "xbutton2":
      return "鼠标侧键 2 (前进)";
    case "middle":
      return "鼠标中键";
    default:
      return "未启用";
  }
}

export function SettingsPage() {
  const [tab, setTab] = useState<TabKey>("providers");
  const [config, setConfig] = useState<AppConfig | null>(null);
  const [presets, setPresets] = useState<ProviderPreset[]>([]);
  const [languages, setLanguages] = useState<LanguageOption[]>([]);
  const [configPath, setConfigPath] = useState("");
  const [saving, setSaving] = useState(false);
  const [toast, setToast] = useState<{ msg: string; error?: boolean } | null>(null);

  // Provider editor modal
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingProvider, setEditingProvider] = useState<Provider | null>(null);

  // Workbench state
  const [wbText, setWbText] = useState("");
  const [wbSource, setWbSource] = useState("auto");
  const [wbTarget, setWbTarget] = useState("zh-CN");
  const [wbMode, setWbMode] = useState<AggregationMode>("parallel");
  const session = useTranslationSession();

  // History state
  const [historyItems, setHistoryItems] = useState<HistoryEntry[]>([]);
  const [historyQuery, setHistoryQuery] = useState("");
  const [copiedId, setCopiedId] = useState("");

  // Trigger draft text for blacklist & mouse button capture
  const [blacklistText, setBlacklistText] = useState("");
  const [capturingMouseBtn, setCapturingMouseBtn] = useState(false);
  const captureAbortRef = useRef<AbortController | null>(null);

  // Version & updater state
  const [appInfo, setAppInfo] = useState<AppInfo | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateInfo, setUpdateInfo] = useState<UpdateInfo | null>(null);
  const [updateErr, setUpdateErr] = useState("");
  const [installingUpdate, setInstallingUpdate] = useState(false);
  const [updateProgress, setUpdateProgress] = useState<UpdateProgress | null>(null);
  const [installResult, setInstallResult] = useState<InstallResult | null>(null);

  const showToast = (msg: string, error = false) => {
    setToast({ msg, error });
    setTimeout(() => {
      setToast((cur) => (cur?.msg === msg ? null : cur));
    }, 2800);
  };

  useEffect(() => {
    void Promise.all([
      Settings.getConfig(),
      Settings.presets(),
      Translator.languages(),
      Settings.configPath(),
      Updates.appInfo(),
    ]).then(([cfg, presetList, langs, path, info]) => {
      setConfig(cfg);
      setPresets(presetList);
      setLanguages(langs);
      setConfigPath(path);
      setAppInfo(info);
      setWbSource(cfg.translation.sourceLang);
      setWbTarget(cfg.translation.targetLang);
      setWbMode(cfg.translation.aggregationMode);
      setBlacklistText(cfg.triggers.processBlacklist.join("\n"));

      const hasReadyProvider = cfg.providers.some(
        (p) =>
          p.enabled &&
          (p.apiKey.trim() !== "" || p.protocol === "ollama" || p.protocol === "opencode"),
      );
      setTab(hasReadyProvider ? "workbench" : "providers");
    });

    const offCfg = events.configChanged.on((nextCfg) => {
      setConfig(nextCfg);
      setBlacklistText(nextCfg.triggers.processBlacklist.join("\n"));
      void Updates.appInfo().then(setAppInfo);
    });
    const offAvail = events.updateAvailable.on((info) => {
      setUpdateInfo(info);
    });
    const offProg = events.updateProgress.on((prog) => {
      setUpdateProgress(prog);
    });
    const offNav = events.appNavigateTab.on((targetTab) => {
      if (targetTab === "updates") {
        setTab("updates");
      }
    });
    return () => {
      offCfg();
      offAvail();
      offProg();
      offNav();
    };
  }, []);

  useEffect(() => {
    if (tab !== "history") return;
    void History.list(historyQuery, 100).then(setHistoryItems);
  }, [tab, historyQuery]);

  const persistConfig = async (next: AppConfig, successMsg = "配置已保存并立即生效") => {
    setSaving(true);
    try {
      const saved = await Settings.saveConfig(next);
      setConfig(saved);
      showToast(successMsg);
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setSaving(false);
    }
  };

  const enabledCount = useMemo(
    () => config?.providers.filter((p) => p.enabled).length ?? 0,
    [config],
  );

  if (!config) {
    return (
      <div className="empty-state" style={{ height: "100%", justifyContent: "center" }}>
        正在加载 Wob 配置...
      </div>
    );
  }

  const handleSaveProvider = (prov: Provider) => {
    const exists = config.providers.some((p) => p.id === prov.id);
    const providers = exists
      ? config.providers.map((p) => (p.id === prov.id ? prov : p))
      : [...config.providers, prov];
    setEditorOpen(false);
    setEditingProvider(null);
    void persistConfig({ ...config, providers }, exists ? "提供商已更新" : "已添加 AI 提供商");
  };

  const handleDeleteProvider = (id: string) => {
    const providers = config.providers.filter((p) => p.id !== id);
    void persistConfig({ ...config, providers }, "已删除提供商");
  };

  const handleToggleProvider = (id: string) => {
    const providers = config.providers.map((p) =>
      p.id === id ? { ...p, enabled: !p.enabled } : p,
    );
    void persistConfig({ ...config, providers }, "已更新启用状态");
  };

  const handleMoveProvider = (index: number, delta: -1 | 1) => {
    const target = index + delta;
    if (target < 0 || target >= config.providers.length) return;
    const providers = [...config.providers];
    [providers[index], providers[target]] = [providers[target], providers[index]];
    void persistConfig({ ...config, providers }, "已更新优先级顺序");
  };

  const runWorkbenchTranslate = (providerIds?: string[]) => {
    void session.runTranslate({
      text: wbText,
      sourceLang: wbSource,
      targetLang: wbTarget,
      secondaryTarget: config.translation.secondaryTarget,
      aggregationMode: wbMode,
      enableWordMode: config.translation.enableWordMode,
      systemPrompt: config.translation.systemPrompt,
      providerIds,
    });
  };

  const handleCaptureMouseButton = async () => {
    if (capturingMouseBtn) {
      captureAbortRef.current?.abort();
      setCapturingMouseBtn(false);
      return;
    }
    const ac = new AbortController();
    captureAbortRef.current = ac;
    setCapturingMouseBtn(true);
    try {
      const res = await Settings.captureMouseButton.with({ signal: ac.signal })();
      if (res.button && res.button !== "none") {
        const next: AppConfig = {
          ...config,
          triggers: {
            ...config.triggers,
            mouseTriggerButton: res.button,
            interceptMouseTrigger: true,
          },
        };
        await persistConfig(
          next,
          `已绑定 ${mouseButtonLabel(res.button)}（信号：${res.detail}）`,
        );
      }
    } catch {
      if (!ac.signal.aborted) {
        showToast(
          "8 秒内未检测到标准侧键信号：罗技 MX Master 请确认按的是前后两个拇指侧键（手势键/Actions Ring 需在 Logi Options+ 映射为“后退/前进”或 Alt+T）",
          true,
        );
      }
    } finally {
      captureAbortRef.current = null;
      setCapturingMouseBtn(false);
    }
  };

  const handleCheckUpdates = async () => {
    setCheckingUpdate(true);
    setUpdateErr("");
    setInstallResult(null);
    setUpdateProgress(null);
    try {
      // Save any edited GitHub repo / update toggles before checking
      if (config) {
        const saved = await Settings.saveConfig(config);
        setConfig(saved);
      }
      const info = await Updates.check();
      setUpdateInfo(info);
      if (info.available) {
        showToast(`发现新版本 v${info.latestVersion}`);
      } else {
        showToast(`当前已是最新版本 v${info.currentVersion}`);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setUpdateErr(msg);
      showToast(msg, true);
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleInstallUpdate = async () => {
    setInstallingUpdate(true);
    setUpdateErr("");
    setInstallResult(null);
    try {
      const res = await Updates.install();
      setInstallResult(res);
      showToast(res.message);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setUpdateErr(msg);
      showToast(msg, true);
    } finally {
      setInstallingUpdate(false);
    }
  };

  const targetLangOptions = languages.filter((l) => l.code !== "auto");

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="sidebar-brand">
          <span className="brand-dot" style={{ width: 28, height: 28, fontSize: 15 }}>
            W
          </span>
          <div>
            <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
              <span className="sidebar-brand-title">Wob</span>
              {appInfo?.version && (
                <span className="pill" style={{ fontSize: 10.5, padding: "1px 6px" }}>
                  v{appInfo.version}
                </span>
              )}
            </div>
            <div className="sidebar-brand-sub">AI 多协议划词翻译</div>
          </div>
        </div>

        <button
          className={`nav-item ${tab === "workbench" ? "active" : ""}`}
          onClick={() => setTab("workbench")}
        >
          <Languages size={16} /> 翻译工作台
        </button>
        <button
          className={`nav-item ${tab === "providers" ? "active" : ""}`}
          onClick={() => setTab("providers")}
        >
          <Bot size={16} /> AI 接口聚合
          <span className="pill" style={{ marginLeft: "auto" }}>
            {enabledCount}
          </span>
        </button>
        <button
          className={`nav-item ${tab === "triggers" ? "active" : ""}`}
          onClick={() => setTab("triggers")}
        >
          <Keyboard size={16} /> 划词与快捷键
        </button>
        <button
          className={`nav-item ${tab === "translation" ? "active" : ""}`}
          onClick={() => setTab("translation")}
        >
          <Sliders size={16} /> 翻译与提示词
        </button>
        <button
          className={`nav-item ${tab === "history" ? "active" : ""}`}
          onClick={() => setTab("history")}
        >
          <HistoryIcon size={16} /> 历史记录
        </button>
        <button
          className={`nav-item ${tab === "updates" ? "active" : ""}`}
          onClick={() => setTab("updates")}
        >
          <Info size={16} /> 关于与更新
          {updateInfo?.available && (
            <span className="pill pill-accent" style={{ marginLeft: "auto" }}>
              新版本
            </span>
          )}
        </button>

        <div className="sidebar-footer">
          <button
            className="btn"
            style={{ width: "100%" }}
            onClick={() => void Translator.openPopup()}
          >
            <ExternalLink size={14} /> 打开悬浮翻译窗
          </button>
          <div className="form-hint" style={{ textAlign: "center", paddingTop: 2 }}>
            {config.triggers.mouseTriggerButton !== "none"
              ? `侧键：${mouseButtonLabel(config.triggers.mouseTriggerButton)}`
              : `快捷键：${config.triggers.selectionShortcut}`}
          </div>
        </div>
      </aside>

      <main className="main-content">
        {/* TAB 1: WORKBENCH */}
        {tab === "workbench" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">翻译工作台</h1>
                <p className="section-desc">
                  支持多模型并发流式对比；在任意 Windows 软件中选中文本后，
                  {config.triggers.mouseTriggerButton !== "none" ? (
                    <>
                      按 <strong>{mouseButtonLabel(config.triggers.mouseTriggerButton)}</strong> 或{" "}
                    </>
                  ) : null}
                  <strong>{config.triggers.selectionShortcut}</strong> 即可立即呼出翻译。
                </p>
              </div>
              <div style={{ display: "flex", gap: 8 }}>
                <select
                  className="select"
                  style={{ width: "auto" }}
                  value={wbSource}
                  onChange={(e) => setWbSource(e.target.value)}
                >
                  {languages.map((l) => (
                    <option key={l.code} value={l.code}>
                      {l.label}
                    </option>
                  ))}
                </select>
                <select
                  className="select"
                  style={{ width: "auto" }}
                  value={wbTarget}
                  onChange={(e) => setWbTarget(e.target.value)}
                >
                  {targetLangOptions.map((l) => (
                    <option key={l.code} value={l.code}>
                      {l.label}
                    </option>
                  ))}
                </select>
                <button
                  className="btn"
                  onClick={() => setWbMode((m) => (m === "parallel" ? "fallback" : "parallel"))}
                >
                  {wbMode === "parallel" ? <Layers size={14} /> : <ShieldAlert size={14} />}
                  {wbMode === "parallel" ? "多模型并行" : "主备降级"}
                </button>
              </div>
            </div>

            <div className="card">
              <textarea
                className="textarea"
                style={{ minHeight: 110 }}
                value={wbText}
                onChange={(e) => setWbText(e.target.value)}
                placeholder="输入任意文本测试多协议 AI 聚合翻译（Ctrl+Enter 立即翻译）..."
                onKeyDown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                    e.preventDefault();
                    runWorkbenchTranslate();
                  }
                }}
              />
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  marginTop: 10,
                }}
              >
                <div className="form-hint">
                  当前已启用 {enabledCount} 个 AI 提供商
                  {session.fallbackNotice ? ` · ${session.fallbackNotice}` : ""}
                </div>
                <div style={{ display: "flex", gap: 8 }}>
                  {wbText && (
                    <button className="btn btn-ghost" onClick={() => setWbText("")}>
                      清空
                    </button>
                  )}
                  {session.running ? (
                    <button className="btn btn-danger" onClick={session.cancel}>
                      <Square size={13} /> 停止生成
                    </button>
                  ) : (
                    <button
                      className="btn btn-primary"
                      disabled={!wbText.trim()}
                      onClick={() => runWorkbenchTranslate()}
                    >
                      <Play size={13} /> 开始翻译
                    </button>
                  )}
                </div>
              </div>
            </div>

            {session.globalError && (
              <div className="error-banner" style={{ margin: "14px 0 0" }}>
                {session.globalError}
              </div>
            )}

            <div style={{ display: "flex", flexDirection: "column", gap: 10, marginTop: 14 }}>
              {session.cards.map((card) => (
                <ProviderCard
                  key={card.providerId}
                  card={card}
                  onRetry={(providerId) => runWorkbenchTranslate([providerId])}
                />
              ))}
            </div>
          </div>
        )}

        {/* TAB 2: PROVIDERS */}
        {tab === "providers" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">AI 接口聚合与多协议管理</h1>
                <p className="section-desc">
                  支持 OpenAI Chat（DeepSeek / OpenRouter / 硅基流动 / Qwen / Kimi / 中转站）、OpenAI Responses、Anthropic Claude、Google Gemini、Ollama 与自定义 HTTP 协议。
                </p>
              </div>
              <button
                className="btn btn-primary"
                onClick={() => {
                  setEditingProvider(null);
                  setEditorOpen(true);
                }}
              >
                <Plus size={15} /> 添加 AI 接口
              </button>
            </div>

            <div className="card" style={{ marginBottom: 14 }}>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
                <div>
                  <div className="form-label">聚合执行策略</div>
                  <div className="form-hint">
                    并行对比：同时请求所有已启用的提供商并流式展示；故障降级：按下方列表优先级依次尝试，失败自动切下一个。
                  </div>
                </div>
                <div style={{ display: "flex", gap: 6 }}>
                  <button
                    className={`btn ${config.translation.aggregationMode === "parallel" ? "btn-primary" : ""}`}
                    onClick={() =>
                      void persistConfig({
                        ...config,
                        translation: { ...config.translation, aggregationMode: "parallel" },
                      })
                    }
                  >
                    <Layers size={14} /> 多模型并行对比
                  </button>
                  <button
                    className={`btn ${config.translation.aggregationMode === "fallback" ? "btn-primary" : ""}`}
                    onClick={() =>
                      void persistConfig({
                        ...config,
                        translation: { ...config.translation, aggregationMode: "fallback" },
                      })
                    }
                  >
                    <ShieldAlert size={14} /> 故障自动降级
                  </button>
                </div>
              </div>
            </div>

            <div className="card">
              {config.providers.length === 0 ? (
                <div className="empty-state">
                  <div>还没有配置任何 AI 提供商</div>
                  <button
                    className="btn btn-primary"
                    onClick={() => {
                      setEditingProvider(null);
                      setEditorOpen(true);
                    }}
                  >
                    <Plus size={14} /> 添加第一个 AI 接口
                  </button>
                </div>
              ) : (
                config.providers.map((p, idx) => {
                  const missingKey =
                    p.protocol !== "ollama" &&
                    p.protocol !== "opencode" &&
                    p.protocol !== "custom_http" &&
                    !p.apiKey.trim() &&
                    !p.baseUrl.includes("127.0.0.1") &&
                    !p.baseUrl.includes("localhost");

                  return (
                    <div key={p.id} className="provider-row">
                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ display: "flex", alignItems: "center", gap: 7, flexWrap: "wrap" }}>
                          <strong style={{ fontSize: 14 }}>{p.name}</strong>
                          <span className="pill pill-accent">{protocolShortLabel(p.protocol)}</span>
                          <span className="pill">{p.model || "未指定模型"}</span>
                          {missingKey && <span className="pill pill-warn">未填写 API Key</span>}
                        </div>
                        <div
                          className="form-hint"
                          style={{
                            marginTop: 4,
                            overflow: "hidden",
                            textOverflow: "ellipsis",
                            whiteSpace: "nowrap",
                          }}
                        >
                          {p.baseUrl}
                        </div>
                      </div>

                      <div style={{ display: "flex", alignItems: "center", gap: 6, flexShrink: 0 }}>
                        <button
                          className="btn-icon"
                          title="上移优先级"
                          disabled={idx === 0}
                          onClick={() => handleMoveProvider(idx, -1)}
                        >
                          <ArrowUp size={14} />
                        </button>
                        <button
                          className="btn-icon"
                          title="下移优先级"
                          disabled={idx === config.providers.length - 1}
                          onClick={() => handleMoveProvider(idx, 1)}
                        >
                          <ArrowDown size={14} />
                        </button>
                        <button
                          className={`toggle ${p.enabled ? "on" : ""}`}
                          title={p.enabled ? "已启用" : "已停用"}
                          onClick={() => handleToggleProvider(p.id)}
                        >
                          <span className="toggle-knob" />
                        </button>
                        <button
                          className="btn"
                          onClick={() => {
                            setEditingProvider(p);
                            setEditorOpen(true);
                          }}
                        >
                          <Pencil size={13} /> 配置
                        </button>
                        <button
                          className="btn-icon"
                          title="删除"
                          onClick={() => handleDeleteProvider(p.id)}
                        >
                          <Trash2 size={14} color="var(--danger)" />
                        </button>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>
        )}

        {/* TAB 3: TRIGGERS & SHORTCUTS */}
        {tab === "triggers" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">划词触发与快捷键</h1>
                <p className="section-desc">
                  配置 Windows 全局划词快捷键、鼠标划词悬浮图标与防误触黑名单。
                </p>
              </div>
              <button
                className="btn btn-primary"
                disabled={saving}
                onClick={() => {
                  const blacklist = blacklistText
                    .split(/[\r\n,]+/)
                    .map((s) => s.trim().toLowerCase())
                    .filter(Boolean);
                  void persistConfig({
                    ...config,
                    triggers: { ...config.triggers, processBlacklist: blacklist },
                  });
                }}
              >
                {saving ? "保存中..." : "保存设置"}
              </button>
            </div>

            <div className="card">
              <div className="form-grid">
                <div className="form-field full">
                  <label className="form-label">鼠标侧键 / 中键直接呼出翻译（推荐）</label>
                  <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
                    <select
                      className="select"
                      value={config.triggers.mouseTriggerButton}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          triggers: {
                            ...config.triggers,
                            mouseTriggerButton: e.target.value as MouseTriggerButton,
                          },
                        })
                      }
                    >
                      <option value="none">关闭（不使用鼠标按键直接呼出）</option>
                      <option value="xbutton1">鼠标侧键 1（后退 / XButton1）</option>
                      <option value="xbutton2">鼠标侧键 2（前进 / XButton2）</option>
                      <option value="middle">鼠标中键（Middle）</option>
                    </select>
                    <button
                      type="button"
                      className={`btn ${capturingMouseBtn ? "btn-danger" : "btn-primary"}`}
                      onClick={() => void handleCaptureMouseButton()}
                    >
                      <MousePointerClick size={14} />
                      {capturingMouseBtn ? "请按下侧键... (点击取消)" : "按一下侧键自动识别"}
                    </button>
                  </div>
                  <span className="form-hint">
                    已兼容 Logi Options+ 等驱动软件注入的侧键与浏览器后退/前进键。罗技 MX Master 4 若想使用拇指底部手势键/触控环，请在 Logi Options+ 中将其分配为“键盘快捷键 Alt+T”（与下方划词快捷键一致）。
                  </span>
                </div>

                <div className="form-field">
                  <label className="form-label">划词翻译全局快捷键</label>
                  <input
                    className="input"
                    value={config.triggers.selectionShortcut}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        triggers: { ...config.triggers, selectionShortcut: e.target.value },
                      })
                    }
                    placeholder="Alt+T"
                  />
                  <span className="form-hint">
                    在任意软件选中文字后按下，自动复制并弹出翻译面板（例如 Alt+T、Ctrl+Alt+D）。
                  </span>
                </div>

                <div className="form-field">
                  <label className="form-label">输入翻译全局快捷键</label>
                  <input
                    className="input"
                    value={config.triggers.inputShortcut}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        triggers: { ...config.triggers, inputShortcut: e.target.value },
                      })
                    }
                    placeholder="Alt+Shift+T"
                  />
                  <span className="form-hint">直接唤起悬浮窗进行手动输入或粘贴翻译。</span>
                </div>

                <div className="form-field">
                  <label className="form-label">外观主题</label>
                  <select
                    className="select"
                    value={config.theme}
                    onChange={(e) =>
                      setConfig({ ...config, theme: e.target.value as ThemeMode })
                    }
                  >
                    <option value="system">跟随 Windows 系统</option>
                    <option value="light">浅色模式</option>
                    <option value="dark">深色模式</option>
                  </select>
                </div>

                <div className="form-field">
                  <label className="form-label">悬浮图标自动消失延迟 (毫秒)</label>
                  <input
                    className="input"
                    type="number"
                    min={0}
                    max={30000}
                    step={500}
                    value={config.triggers.mouseHoverDelayMs}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        triggers: {
                          ...config.triggers,
                          mouseHoverDelayMs: Math.max(0, parseInt(e.target.value || "0", 10)),
                        },
                      })
                    }
                  />
                  <span className="form-hint">0 表示直到点击其他区域才隐藏。</span>
                </div>
              </div>
            </div>

            <div className="card">
              <div className="switch-row">
                <div>
                  <div className="form-label">拦截侧键原功能（防止浏览器误触发前进 / 后退）</div>
                  <div className="form-hint">
                    开启后，按下已绑定的鼠标侧键时不会触发浏览器或资源管理器的“后退/前进”跳转；下方黑名单进程（如游戏）中会自动放行。
                  </div>
                </div>
                <button
                  className={`toggle ${config.triggers.interceptMouseTrigger ? "on" : ""}`}
                  onClick={() =>
                    setConfig({
                      ...config,
                      triggers: {
                        ...config.triggers,
                        interceptMouseTrigger: !config.triggers.interceptMouseTrigger,
                      },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>

              <div className="switch-row">
                <div>
                  <div className="form-label">启用鼠标划词悬浮小图标 (Win32 鼠标钩子)</div>
                  <div className="form-hint">
                    鼠标左键拖拽或双击选中文字后，在光标旁显示不抢占焦点的小图标，点击再触发翻译。也可从托盘右键快速开关。
                  </div>
                </div>
                <button
                  className={`toggle ${config.triggers.mouseHoverEnabled ? "on" : ""}`}
                  onClick={() =>
                    setConfig({
                      ...config,
                      triggers: {
                        ...config.triggers,
                        mouseHoverEnabled: !config.triggers.mouseHoverEnabled,
                      },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>

              <div className="switch-row">
                <div>
                  <div className="form-label">划词后自动恢复原剪贴板内容</div>
                  <div className="form-hint">
                    模拟 Ctrl+C 获取选中文本后自动还原之前的剪贴板文本，避免覆盖你的剪贴板。
                  </div>
                </div>
                <button
                  className={`toggle ${config.triggers.restoreClipboard ? "on" : ""}`}
                  onClick={() =>
                    setConfig({
                      ...config,
                      triggers: {
                        ...config.triggers,
                        restoreClipboard: !config.triggers.restoreClipboard,
                      },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>

              <div className="switch-row">
                <div>
                  <div className="form-label">悬浮窗失焦时自动隐藏</div>
                  <div className="form-hint">
                    点击其他窗口时自动收起翻译悬浮窗（点按悬浮窗右上角图钉可临时固定）。
                  </div>
                </div>
                <button
                  className={`toggle ${config.triggers.hideOnBlur ? "on" : ""}`}
                  onClick={() =>
                    setConfig({
                      ...config,
                      triggers: { ...config.triggers, hideOnBlur: !config.triggers.hideOnBlur },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>

              <div className="switch-row">
                <div>
                  <div className="form-label">随 Windows 开机自启动</div>
                  <div className="form-hint">开机后自动在系统托盘静默运行。</div>
                </div>
                <button
                  className={`toggle ${config.triggers.launchAtLogin ? "on" : ""}`}
                  onClick={() =>
                    setConfig({
                      ...config,
                      triggers: {
                        ...config.triggers,
                        launchAtLogin: !config.triggers.launchAtLogin,
                      },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>
            </div>

            <div className="card">
              <div className="form-field">
                <label className="form-label">鼠标触发黑名单进程（每行一个 .exe 文件名）</label>
                <textarea
                  className="textarea"
                  value={blacklistText}
                  onChange={(e) => setBlacklistText(e.target.value)}
                  placeholder={"mstsc.exe\ntaskmgr.exe\ncs2.exe"}
                />
                <span className="form-hint">
                  在以上应用中（如远程桌面或游戏）不会拦截鼠标侧键，也不会弹出悬浮图标（键盘快捷键划词依然有效）。
                </span>
              </div>
            </div>
          </div>
        )}

        {/* TAB 4: TRANSLATION & PROMPTS */}
        {tab === "translation" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">翻译偏好与提示词</h1>
                <p className="section-desc">
                  配置默认目标语言、中英自动互译反转、单词词典模式和自定义系统提示词。
                </p>
              </div>
              <button
                className="btn btn-primary"
                disabled={saving}
                onClick={() => void persistConfig(config)}
              >
                {saving ? "保存中..." : "保存设置"}
              </button>
            </div>

            <div className="card">
              <div className="form-grid">
                <div className="form-field">
                  <label className="form-label">默认源语言</label>
                  <select
                    className="select"
                    value={config.translation.sourceLang}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        translation: { ...config.translation, sourceLang: e.target.value },
                      })
                    }
                  >
                    {languages.map((l) => (
                      <option key={l.code} value={l.code}>
                        {l.label}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="form-field">
                  <label className="form-label">默认目标语言</label>
                  <select
                    className="select"
                    value={config.translation.targetLang}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        translation: { ...config.translation, targetLang: e.target.value },
                      })
                    }
                  >
                    {targetLangOptions.map((l) => (
                      <option key={l.code} value={l.code}>
                        {l.label}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="form-field">
                  <label className="form-label">自动互译备选目标语言</label>
                  <select
                    className="select"
                    value={config.translation.secondaryTarget}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        translation: { ...config.translation, secondaryTarget: e.target.value },
                      })
                    }
                  >
                    {targetLangOptions.map((l) => (
                      <option key={l.code} value={l.code}>
                        {l.label}
                      </option>
                    ))}
                  </select>
                  <span className="form-hint">
                    当源语言为“自动检测”且选中文本已是默认目标语言（例如选中中文）时，自动翻译为该语言（例如英文）。
                  </span>
                </div>

                <div className="form-field">
                  <label className="form-label">单词词典增强模式</label>
                  <div style={{ display: "flex", alignItems: "center", gap: 10, marginTop: 6 }}>
                    <button
                      className={`toggle ${config.translation.enableWordMode ? "on" : ""}`}
                      onClick={() =>
                        setConfig({
                          ...config,
                          translation: {
                            ...config.translation,
                            enableWordMode: !config.translation.enableWordMode,
                          },
                        })
                      }
                    >
                      <span className="toggle-knob" />
                    </button>
                    <span className="form-hint">选中单个词或短语时输出音标、词性释义与例句</span>
                  </div>
                </div>

                <div className="form-field full">
                  <label className="form-label">自定义 System Prompt（留空使用内置高质量翻译提示词）</label>
                  <textarea
                    className="textarea"
                    style={{ minHeight: 110 }}
                    value={config.translation.systemPrompt}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        translation: { ...config.translation, systemPrompt: e.target.value },
                      })
                    }
                    placeholder="例如：你是一位精通计算机与技术文档的翻译专家，请将文本精准翻译为 {{targetLang}}，保留所有专业术语和代码标识..."
                  />
                  <span className="form-hint">
                    支持占位符：{"{{targetLang}}"}、{"{{sourceLang}}"}
                  </span>
                </div>
              </div>
            </div>

            {configPath && (
              <div className="card">
                <div className="form-label">本地配置文件路径</div>
                <div className="form-hint" style={{ marginTop: 4, fontFamily: "Consolas, monospace" }}>
                  {configPath}
                </div>
              </div>
            )}
          </div>
        )}

        {/* TAB 5: HISTORY */}
        {tab === "history" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">翻译历史</h1>
                <p className="section-desc">所有历史仅保存在本地磁盘，可随时搜索、复制或清空。</p>
              </div>
              {historyItems.length > 0 && (
                <button
                  className="btn btn-danger"
                  onClick={() => {
                    void History.clear().then(() => {
                      setHistoryItems([]);
                      showToast("已清空翻译历史");
                    });
                  }}
                >
                  <Trash2 size={14} /> 清空历史
                </button>
              )}
            </div>

            <div style={{ position: "relative", marginBottom: 14 }}>
              <Search
                size={15}
                style={{
                  position: "absolute",
                  left: 10,
                  top: "50%",
                  transform: "translateY(-50%)",
                  color: "var(--text-faint)",
                }}
              />
              <input
                className="input"
                style={{ paddingLeft: 32 }}
                value={historyQuery}
                onChange={(e) => setHistoryQuery(e.target.value)}
                placeholder="搜索原文、译文或模型名称..."
              />
            </div>

            {historyItems.length === 0 ? (
              <div className="card empty-state">暂无匹配的翻译历史</div>
            ) : (
              <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
                {historyItems.map((entry) => (
                  <div key={entry.id} className="card">
                    <div
                      style={{
                        display: "flex",
                        alignItems: "flex-start",
                        justifyContent: "space-between",
                        gap: 10,
                      }}
                    >
                      <div style={{ fontWeight: 600, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
                        {entry.sourceText}
                      </div>
                      <div style={{ display: "flex", alignItems: "center", gap: 6, flexShrink: 0 }}>
                        <span className="pill">{entry.effectiveTarget}</span>
                        <span className="form-hint">
                          {new Date(entry.createdAt).toLocaleString()}
                        </span>
                        <button
                          className="btn-icon"
                          title="删除"
                          onClick={() => {
                            void History.delete(entry.id).then(() =>
                              setHistoryItems((prev) => prev.filter((i) => i.id !== entry.id)),
                            );
                          }}
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>

                    <div style={{ display: "flex", flexDirection: "column", gap: 8, marginTop: 10 }}>
                      {entry.results
                        .filter((r) => !r.error && r.content)
                        .map((r) => {
                          const key = `${entry.id}-${r.providerId}`;
                          return (
                            <div
                              key={key}
                              style={{
                                padding: "8px 10px",
                                borderRadius: 8,
                                background: "var(--bg)",
                                border: "1px solid var(--border)",
                              }}
                            >
                              <div
                                style={{
                                  display: "flex",
                                  alignItems: "center",
                                  justifyContent: "space-between",
                                  marginBottom: 4,
                                }}
                              >
                                <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
                                  <span style={{ fontWeight: 600, fontSize: 12 }}>
                                    {r.providerName}
                                  </span>
                                  <span className="pill">{r.model}</span>
                                  <span className="pill pill-success">{r.latencyMs} ms</span>
                                </div>
                                <button
                                  className="btn-icon"
                                  onClick={() => {
                                    void Translator.copyText(r.content);
                                    setCopiedId(key);
                                    setTimeout(() => setCopiedId(""), 1200);
                                  }}
                                >
                                  {copiedId === key ? (
                                    <Check size={13} color="var(--success)" />
                                  ) : (
                                    <Copy size={13} />
                                  )}
                                </button>
                              </div>
                              <div style={{ whiteSpace: "pre-wrap", fontSize: 13 }}>{r.content}</div>
                            </div>
                          );
                        })}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {/* TAB 6: ABOUT & UPDATES */}
        {tab === "updates" && (
          <div>
            <div className="section-header">
              <div>
                <h1 className="section-title">关于与软件更新</h1>
                <p className="section-desc">
                  查看当前版本信息、检查并一键下载安装新版本。
                </p>
              </div>
              <button
                className="btn btn-primary"
                disabled={checkingUpdate || installingUpdate}
                onClick={() => void handleCheckUpdates()}
              >
                {checkingUpdate ? <Loader2 size={14} /> : <RefreshCw size={14} />}
                {checkingUpdate ? "正在检查..." : "检查更新"}
              </button>
            </div>

            <div className="card">
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 12,
                  flexWrap: "wrap",
                }}
              >
                <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
                  <span className="brand-dot" style={{ width: 42, height: 42, fontSize: 22, borderRadius: 11 }}>
                    W
                  </span>
                  <div>
                    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                      <strong style={{ fontSize: 17 }}>Wob</strong>
                      <span className="pill pill-accent">v{appInfo?.version ?? "0.1.0"}</span>
                      <span className="pill">
                        {appInfo?.signedEnabled
                          ? "MyGo 签名增量更新"
                          : config.updates.githubRepo
                            ? "GitHub Releases 更新"
                            : "未配置更新源"}
                      </span>
                    </div>
                    <div className="form-hint" style={{ marginTop: 4 }}>
                      {appInfo
                        ? `${appInfo.os}/${appInfo.arch} · ${appInfo.goVersion}`
                        : "Windows AI 多协议划词翻译"}
                    </div>
                  </div>
                </div>
              </div>

              {appInfo?.rolledBackFrom && (
                <div className="error-banner" style={{ margin: "12px 0 0" }}>
                  上次升级到 v{appInfo.rolledBackFrom} 启动异常，已自动回滚到当前稳定版本。
                </div>
              )}
            </div>

            {updateErr && (
              <div className="error-banner" style={{ margin: "14px 0 0" }}>
                {updateErr}
              </div>
            )}

            {updateInfo && (
              <div className="card" style={{ marginTop: 14 }}>
                <div
                  style={{
                    display: "flex",
                    alignItems: "center",
                    justifyContent: "space-between",
                    gap: 12,
                    flexWrap: "wrap",
                  }}
                >
                  <div>
                    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                      <strong style={{ fontSize: 15 }}>
                        {updateInfo.available
                          ? `发现新版本 v${updateInfo.latestVersion}`
                          : `当前已是最新版本 (v${updateInfo.currentVersion})`}
                      </strong>
                      {updateInfo.available && <span className="pill pill-success">可更新</span>}
                    </div>
                    <div className="form-hint" style={{ marginTop: 3 }}>
                      当前版本：v{updateInfo.currentVersion}
                      {updateInfo.publishedAt
                        ? ` · 发布于 ${new Date(updateInfo.publishedAt).toLocaleString()}`
                        : ""}
                      {updateInfo.assetName
                        ? ` · 更新包：${updateInfo.assetName} (${formatBytes(updateInfo.assetSize ?? 0)})`
                        : ""}
                    </div>
                  </div>

                  <div style={{ display: "flex", gap: 8 }}>
                    {updateInfo.releaseUrl && (
                      <button
                        className="btn"
                        onClick={() => void Updates.openExternal(updateInfo.releaseUrl!)}
                      >
                        <ExternalLink size={14} /> Release 页面
                      </button>
                    )}
                    {updateInfo.available && updateInfo.canAutoInstall && !installResult?.needsRelaunch && (
                      <button
                        className="btn btn-primary"
                        disabled={installingUpdate}
                        onClick={() => void handleInstallUpdate()}
                      >
                        {installingUpdate ? <Loader2 size={14} /> : <Download size={14} />}
                        {installingUpdate ? "正在下载更新..." : "立即下载并更新"}
                      </button>
                    )}
                    {installResult?.needsRelaunch && (
                      <button
                        className="btn btn-primary"
                        onClick={() => void Updates.relaunch()}
                      >
                        <RotateCcw size={14} /> 立即重启生效
                      </button>
                    )}
                  </div>
                </div>

                {updateProgress && (
                  <div style={{ marginTop: 12 }}>
                    <div
                      style={{
                        display: "flex",
                        justifyContent: "space-between",
                        fontSize: 12,
                        color: "var(--text-muted)",
                        marginBottom: 5,
                      }}
                    >
                      <span>{updateProgress.message || "正在更新..."}</span>
                      <span>
                        {updateProgress.total > 0
                          ? `${formatBytes(updateProgress.downloaded)} / ${formatBytes(updateProgress.total)} (${updateProgress.percent.toFixed(0)}%)`
                          : `${updateProgress.percent.toFixed(0)}%`}
                      </span>
                    </div>
                    <div className="progress-track">
                      <div
                        className="progress-fill"
                        style={{ width: `${Math.min(100, Math.max(0, updateProgress.percent))}%` }}
                      />
                    </div>
                  </div>
                )}

                {installResult && (
                  <div
                    className="pill pill-success"
                    style={{ marginTop: 12, padding: "6px 10px", fontSize: 12.5 }}
                  >
                    {installResult.message}
                  </div>
                )}

                {updateInfo.notes && (
                  <div style={{ marginTop: 12 }}>
                    <div className="form-label" style={{ marginBottom: 6 }}>
                      更新日志
                    </div>
                    <div className="release-notes">{updateInfo.notes}</div>
                  </div>
                )}
              </div>
            )}

            <div className="card" style={{ marginTop: 14 }}>
              <div className="form-grid">
                <div className="form-field full">
                  <label className="form-label">GitHub 仓库（用于检查 Releases 更新）</label>
                  <div style={{ display: "flex", gap: 8 }}>
                    <input
                      className="input"
                      value={config.updates.githubRepo}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          updates: { ...config.updates, githubRepo: e.target.value },
                        })
                      }
                      placeholder="例如：yourname/Wob 或 https://github.com/yourname/Wob"
                    />
                    <button
                      className="btn"
                      disabled={saving}
                      onClick={() => void persistConfig(config, "更新设置已保存")}
                    >
                      保存
                    </button>
                  </div>
                  <span className="form-hint">
                    未启用 MyGo 签名密钥构建时，软件会直接读取该 GitHub 仓库的 Releases 自动检查并下载新版 Wob.exe 或安装程序。
                  </span>
                </div>
              </div>

              <div className="switch-row" style={{ marginTop: 8 }}>
                <div>
                  <div className="form-label">启动时自动后台检查更新</div>
                  <div className="form-hint">
                    每次启动 5 秒后静默检查一次，有新版本时在侧边栏显示提示角标。
                  </div>
                </div>
                <button
                  className={`toggle ${config.updates.autoCheck ? "on" : ""}`}
                  onClick={() =>
                    void persistConfig({
                      ...config,
                      updates: { ...config.updates, autoCheck: !config.updates.autoCheck },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>

              <div className="switch-row">
                <div>
                  <div className="form-label">接收预发布版本 (Pre-release / Beta)</div>
                  <div className="form-hint">开启后也会检测到带 beta / rc 标记的测试版本。</div>
                </div>
                <button
                  className={`toggle ${config.updates.includePrereleases ? "on" : ""}`}
                  onClick={() =>
                    void persistConfig({
                      ...config,
                      updates: {
                        ...config.updates,
                        includePrereleases: !config.updates.includePrereleases,
                      },
                    })
                  }
                >
                  <span className="toggle-knob" />
                </button>
              </div>
            </div>
          </div>
        )}
      </main>

      {editorOpen && (
        <ProviderEditorModal
          initial={editingProvider}
          presets={presets}
          onClose={() => {
            setEditorOpen(false);
            setEditingProvider(null);
          }}
          onSave={handleSaveProvider}
        />
      )}

      {toast && <div className={`toast ${toast.error ? "error" : ""}`}>{toast.msg}</div>}
    </div>
  );
}
