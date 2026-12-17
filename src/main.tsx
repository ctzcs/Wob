import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import { HoverPage } from "./pages/HoverPage";
import { PopupPage } from "./pages/PopupPage";
import { SettingsPage } from "./pages/SettingsPage";

function AppRouter() {
  const [hash, setHash] = useState(() => window.location.hash);

  useEffect(() => {
    const onHashChange = () => setHash(window.location.hash);
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  if (hash === "#hover") {
    return <HoverPage />;
  }
  if (hash === "#popup") {
    return <PopupPage />;
  }
  return <SettingsPage />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <AppRouter />
  </StrictMode>,
);
