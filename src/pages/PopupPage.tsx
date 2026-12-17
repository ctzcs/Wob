import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowLeftRight,
  Layers,
  Pin,
  PinOff,
  Play,
  Settings as SettingsIcon,
  ShieldAlert,
  Square,
  X,
} from "lucide-react";
import {
  Settings,
  Translator,
  events,
  type AggregationMode,
  type AppConfig,
  type LanguageOption,
  type PopupSessionPayload,
} from "../mygo";
import { ProviderCard } from "../components/ProviderCard";
import { useTranslationSession } from "../hooks/useTranslationSession";

export function PopupPage() {
  const [config, setConfig] = useState<AppConfig | null>(null);
  const [languages, setLanguages] = useState<LanguageOption[]>([]);
  const [text, setText] = useState("");
  const [sourceLang, setSourceLang] = useState("auto");
  const [targetLang, setTargetLang] = useState("zh-CN");
  const [mode, setMode] = useState<AggregationMode>("parallel");
  const [pinned, setPinned] = useState(false);
  const [notice, setNotice] = useState("");

  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const session = useTranslationSession();

  useEffect(() => {
    void Promise.all([Settings.getConfig(), Translator.languages(), Translator.isPinned()]).then(
      ([cfg, langs, isPin]) => {
        setConfig(cfg);
        setLanguages(langs);
        setSourceLang(cfg.translation.sourceLang);
        setTargetLang(cfg.translation.targetLang);
        setMode(cfg.translation.aggregationMode);
        setPinned(isPin);
      },
    );

    const offCfg = events.configChanged.on((nextCfg) => {
      setConfig(nextCfg);
    });
    const offSession = events.popupSession.on((payload: PopupSessionPayload) => {
      setText(payload.text);
      setSourceLang(payload.sourceLang);
      setTargetLang(payload.targetLang);
      setMode(payload.aggregationMode);
      setNotice(payload.notice ?? "");
      session.attachSession(payload.sessionId, true);
      if (!payload.autoTranslate) {
        setTimeout(() => textareaRef.current?.focus(), 40);
      }
    });
    return () => {
      offCfg();
      offSession();
    };
  }, [session.attachSession]);

  // ESC hides popup cleanly.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        session.cancel();
        void Translator.hidePopup();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [session.cancel]);

  const triggerTranslate = useCallback(
    (override?: {
      sourceLang?: string;
      targetLang?: string;
      mode?: AggregationMode;
      providerIds?: string[];
    }) => {
      setNotice("");
      void session.runTranslate({
        text,
        sourceLang: override?.sourceLang ?? sourceLang,
        targetLang: override?.targetLang ?? targetLang,
        secondaryTarget: config?.translation.secondaryTarget ?? "en",
        aggregationMode: override?.mode ?? mode,
        enableWordMode: config?.translation.enableWordMode ?? true,
        systemPrompt: config?.translation.systemPrompt ?? "",
        providerIds: override?.providerIds,
      });
    },
    [text, sourceLang, targetLang, mode, config, session.runTranslate],
  );

  const togglePin = async () => {
    const next = await Translator.setPinned(!pinned);
    setPinned(next);
  };

  const swapLanguages = () => {
    if (sourceLang === "auto") {
      const nextTarget = targetLang === "zh-CN" ? "en" : "zh-CN";
      setTargetLang(nextTarget);
      if (text.trim()) {
        triggerTranslate({ targetLang: nextTarget });
      }
      return;
    }
    const prevSource = sourceLang;
    setSourceLang(targetLang);
    setTargetLang(prevSource);
    if (text.trim()) {
      triggerTranslate({ sourceLang: targetLang, targetLang: prevSource });
    }
  };

  const toggleMode = () => {
    const nextMode: AggregationMode = mode === "parallel" ? "fallback" : "parallel";
    setMode(nextMode);
    if (text.trim()) {
      triggerTranslate({ mode: nextMode });
    }
  };

  const targetOptions = languages.filter((l) => l.code !== "auto");
  const langLabel = (code: string) =>
    languages.find((l) => l.code === code)?.label ?? code;

  return (
    <div className="popup-root">
      <div className="popup-header">
        <div className="popup-header-left">
          <span className="brand-dot">W</span>
          <select
            className="lang-select-compact no-drag"
            value={sourceLang}
            onChange={(e) => {
              const v = e.target.value;
              setSourceLang(v);
              if (text.trim()) triggerTranslate({ sourceLang: v });
            }}
          >
            {languages.map((l) => (
              <option key={l.code} value={l.code}>
                {l.label}
              </option>
            ))}
          </select>
          <button
            className="btn-icon no-drag"
            title="切换语言方向"
            onClick={swapLanguages}
          >
            <ArrowLeftRight size={13} />
          </button>
          <select
            className="lang-select-compact no-drag"
            value={targetLang}
            onChange={(e) => {
              const v = e.target.value;
              setTargetLang(v);
              if (text.trim()) triggerTranslate({ targetLang: v });
            }}
          >
            {targetOptions.map((l) => (
              <option key={l.code} value={l.code}>
                {l.label}
              </option>
            ))}
          </select>
        </div>

        <div className="popup-header-right no-drag">
          <button
            className="btn btn-ghost"
            style={{ padding: "3px 7px", fontSize: 11.5 }}
            title={mode === "parallel" ? "当前：多模型并行对比" : "当前：故障自动降级"}
            onClick={toggleMode}
          >
            {mode === "parallel" ? <Layers size={12} /> : <ShieldAlert size={12} />}
            {mode === "parallel" ? "并行" : "降级"}
          </button>
          <button
            className={`btn-icon ${pinned ? "active" : ""}`}
            title={pinned ? "取消置顶固定" : "固定窗口（失焦不自动隐藏）"}
            onClick={togglePin}
          >
            {pinned ? <Pin size={14} /> : <PinOff size={14} />}
          </button>
          <button
            className="btn-icon"
            title="打开设置与工作台"
            onClick={() => void Translator.openSettings()}
          >
            <SettingsIcon size={14} />
          </button>
          <button
            className="btn-icon"
            title="关闭 (Esc)"
            onClick={() => {
              session.cancel();
              void Translator.hidePopup();
            }}
          >
            <X size={15} />
          </button>
        </div>
      </div>

      <div className="popup-body">
        <div className="source-box">
          <textarea
            ref={textareaRef}
            value={text}
            placeholder="输入或粘贴要翻译的内容，按 Ctrl+Enter 翻译..."
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                e.preventDefault();
                triggerTranslate();
              }
            }}
          />
          <div className="source-footer">
            <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
              {session.effectiveTarget && (
                <span className="pill pill-accent">
                  {session.detectedSourceLang && session.detectedSourceLang !== "auto"
                    ? `${langLabel(session.detectedSourceLang)} → `
                    : ""}
                  {langLabel(session.effectiveTarget)}
                </span>
              )}
              {session.fallbackNotice && (
                <span className="pill pill-warn">{session.fallbackNotice}</span>
              )}
              {notice && <span className="form-hint">{notice}</span>}
            </div>
            <div style={{ display: "flex", gap: 6 }}>
              {session.running ? (
                <button className="btn btn-danger" onClick={session.cancel}>
                  <Square size={12} /> 停止
                </button>
              ) : (
                <button
                  className="btn btn-primary"
                  disabled={!text.trim()}
                  onClick={() => triggerTranslate()}
                >
                  <Play size={12} /> 翻译
                </button>
              )}
            </div>
          </div>
        </div>

        <div className="results-scroll">
          {session.globalError && (
            <div className="error-banner" style={{ margin: 0 }}>
              <div>{session.globalError}</div>
              <button
                className="btn"
                style={{ marginTop: 8 }}
                onClick={() => void Translator.openSettings()}
              >
                前往配置 AI API
              </button>
            </div>
          )}

          {session.cards.map((card) => (
            <ProviderCard
              key={card.providerId}
              card={card}
              onRetry={(providerId) => triggerTranslate({ providerIds: [providerId] })}
            />
          ))}

          {session.cards.length === 0 && !session.globalError && (
            <div className="empty-state">
              <div style={{ fontSize: 13 }}>选中文字后按快捷键即可多模型流式翻译</div>
              <div className="form-hint">
                当前已启用 {config?.providers.filter((p) => p.enabled).length ?? 0} 个 AI 提供商 ·{" "}
                {mode === "parallel" ? "多模型并行对比模式" : "主备自动降级模式"}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
