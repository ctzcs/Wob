import { useCallback, useEffect, useRef, useState } from "react";
import {
  Translator,
  events,
  type AggregationMode,
  type Protocol,
  type StreamEvent,
} from "../mygo";

export interface ProviderCardState {
  providerId: string;
  providerName: string;
  protocol: Protocol;
  model: string;
  status: "streaming" | "done" | "error";
  content: string;
  reasoning: string;
  error?: string;
  latencyMs?: number;
}

export function useTranslationSession() {
  const [sessionId, setSessionId] = useState("");
  const sessionRef = useRef("");
  const [cards, setCards] = useState<ProviderCardState[]>([]);
  const [effectiveTarget, setEffectiveTarget] = useState("");
  const [detectedSourceLang, setDetectedSourceLang] = useState("");
  const [fallbackNotice, setFallbackNotice] = useState("");
  const [globalError, setGlobalError] = useState("");
  const [running, setRunning] = useState(false);

  const attachSession = useCallback((id: string, clearCards = true) => {
    sessionRef.current = id;
    setSessionId(id);
    setGlobalError("");
    setFallbackNotice("");
    if (clearCards) {
      setCards([]);
      setEffectiveTarget("");
      setDetectedSourceLang("");
    }
  }, []);

  useEffect(() => {
    const off = events.translationStream.on((ev: StreamEvent) => {
      if (!sessionRef.current || ev.sessionId !== sessionRef.current) {
        return;
      }
      if (ev.effectiveTarget) {
        setEffectiveTarget(ev.effectiveTarget);
      }
      if (ev.detectedSourceLang) {
        setDetectedSourceLang(ev.detectedSourceLang);
      }
      if (ev.kind === "fallback") {
        setFallbackNotice(ev.error ?? "主模型失败，正在自动切换备用模型...");
        return;
      }

      setCards((prev) => {
        const idx = prev.findIndex((c) => c.providerId === ev.providerId);
        const existing: ProviderCardState =
          idx >= 0
            ? prev[idx]
            : {
                providerId: ev.providerId,
                providerName: ev.providerName,
                protocol: ev.protocol,
                model: ev.model,
                status: "streaming",
                content: "",
                reasoning: "",
              };

        let updated: ProviderCardState;
        switch (ev.kind) {
          case "start":
            updated = {
              providerId: ev.providerId,
              providerName: ev.providerName,
              protocol: ev.protocol,
              model: ev.model,
              status: "streaming",
              content: "",
              reasoning: "",
              error: undefined,
              latencyMs: undefined,
            };
            break;
          case "delta":
            updated = {
              ...existing,
              status: "streaming",
              content: existing.content + (ev.delta ?? ""),
            };
            break;
          case "reasoning":
            updated = {
              ...existing,
              status: "streaming",
              reasoning: existing.reasoning + (ev.reasoning ?? ""),
            };
            break;
          case "done":
            updated = {
              ...existing,
              status: "done",
              latencyMs: ev.latencyMs,
            };
            break;
          case "error":
            updated = {
              ...existing,
              status: "error",
              error: ev.error ?? "翻译失败",
              latencyMs: ev.latencyMs,
            };
            break;
          default:
            updated = existing;
        }

        if (idx >= 0) {
          const next = [...prev];
          next[idx] = updated;
          return next;
        }
        return [...prev, updated];
      });
    });
    return off;
  }, []);

  useEffect(() => {
    setRunning(cards.some((c) => c.status === "streaming"));
  }, [cards]);

  const runTranslate = useCallback(
    async (params: {
      text: string;
      sourceLang: string;
      targetLang: string;
      secondaryTarget?: string;
      aggregationMode?: AggregationMode;
      enableWordMode: boolean;
      systemPrompt?: string;
      providerIds?: string[];
    }) => {
      const trimmed = params.text.trim();
      if (!trimmed) {
        return;
      }

      const isSingleRetry = Boolean(params.providerIds && params.providerIds.length === 1);
      let sid = sessionRef.current;
      if (!isSingleRetry || !sid) {
        if (sid) {
          void Translator.cancel(sid);
        }
        sid = `ui-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        attachSession(sid, true);
      } else {
        setGlobalError("");
      }

      setRunning(true);
      try {
        await Translator.translate({
          sessionId: sid,
          text: trimmed,
          sourceLang: params.sourceLang,
          targetLang: params.targetLang,
          secondaryTarget: params.secondaryTarget,
          aggregationMode: params.aggregationMode,
          enableWordMode: params.enableWordMode,
          systemPrompt: params.systemPrompt,
          providerIds: params.providerIds,
        });
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        setGlobalError(msg);
      } finally {
        setRunning(false);
      }
    },
    [attachSession],
  );

  const cancel = useCallback(() => {
    if (sessionRef.current) {
      void Translator.cancel(sessionRef.current);
    }
    setRunning(false);
  }, []);

  return {
    sessionId,
    cards,
    effectiveTarget,
    detectedSourceLang,
    fallbackNotice,
    globalError,
    running,
    attachSession,
    runTranslate,
    cancel,
  };
}
