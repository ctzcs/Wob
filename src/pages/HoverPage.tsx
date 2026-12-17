import { useEffect } from "react";
import { Languages } from "lucide-react";
import { Translator } from "../mygo";

export function HoverPage() {
  useEffect(() => {
    document.documentElement.classList.add("hover-mode");
    return () => document.documentElement.classList.remove("hover-mode");
  }, []);

  return (
    <div className="hover-container">
      <button
        type="button"
        className="hover-btn"
        title="点击使用 Wob 翻译选中文本"
        onClick={() => {
          void Translator.triggerHoverTranslate();
        }}
      >
        <Languages size={18} strokeWidth={2.2} />
      </button>
    </div>
  );
}
