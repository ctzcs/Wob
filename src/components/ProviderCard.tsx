import { useState } from "react";
import { Check, ChevronDown, ChevronRight, Copy, RotateCw, Sparkles } from "lucide-react";
import { Translator } from "../mygo";
import type { ProviderCardState } from "../hooks/useTranslationSession";
import { protocolShortLabel } from "../lib/protocols";

interface ProviderCardProps {
  card: ProviderCardState;
  onRetry?: (providerId: string) => void;
}

export function ProviderCard({ card, onRetry }: ProviderCardProps) {
  const [copied, setCopied] = useState(false);
  const [showReasoning, setShowReasoning] = useState(false);

  const handleCopy = async () => {
    if (!card.content) return;
    await Translator.copyText(card.content);
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };

  return (
    <div className={`provider-card ${card.status}`}>
      <div className="provider-card-header">
        <div className="provider-card-meta">
          {card.status === "streaming" && <span className="pulse-dot" />}
          <span className="provider-card-title">{card.providerName}</span>
          <span className="pill">{protocolShortLabel(card.protocol)}</span>
          {card.model && <span className="pill">{card.model}</span>}
          {card.status === "done" && card.latencyMs !== undefined && (
            <span className="pill pill-success">{card.latencyMs} ms</span>
          )}
          {card.status === "error" && <span className="pill pill-danger">失败</span>}
        </div>

        <div className="provider-card-actions">
          {onRetry && (
            <button
              className="btn-icon"
              title="重新翻译"
              onClick={() => onRetry(card.providerId)}
            >
              <RotateCw size={13} />
            </button>
          )}
          <button
            className="btn-icon"
            title="复制译文"
            onClick={handleCopy}
            disabled={!card.content}
          >
            {copied ? <Check size={13} color="var(--success)" /> : <Copy size={13} />}
          </button>
        </div>
      </div>

      {card.reasoning && (
        <div className="reasoning-box">
          <button
            className="reasoning-toggle"
            onClick={() => setShowReasoning((v) => !v)}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
              <Sparkles size={12} />
              思考过程 ({card.reasoning.length} 字)
            </span>
            {showReasoning ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
          </button>
          {showReasoning && <div className="reasoning-content">{card.reasoning}</div>}
        </div>
      )}

      {card.error ? (
        <div className="error-banner">{card.error}</div>
      ) : (
        <div className="provider-card-body">
          {card.content || (
            <span style={{ color: "var(--text-faint)" }}>
              {card.status === "streaming" ? "正在流式生成译文..." : "（无输出内容）"}
            </span>
          )}
        </div>
      )}
    </div>
  );
}
