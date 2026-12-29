import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Root } from "./Root";
import { ErrorBoundary, PageError } from "./components/ErrorBoundary";
// The styles of the canvas (loaded on demand) stay in the first stylesheet, before the editor's own.
import "@xyflow/react/dist/base.css";
import "./index.css";
import { Tooltips } from "./components/ui/Tooltip";
import { keepFocusInDialog } from "./components/returnFocus";

window.addEventListener("keydown", keepFocusInDialog);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ErrorBoundary fallback={(error) => <PageError error={error} />}>
      <Root />
      <Tooltips />
    </ErrorBoundary>
  </StrictMode>,
);
