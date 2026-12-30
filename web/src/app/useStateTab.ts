import { useState } from "react";
import { useLoad } from "../load";
import { stateTab } from "../runs";
import { fetchState, openStateEvent, type StateTarget } from "../state";
import { useWindowEvent } from "./hooks";

/**
 * The tab "State" (mockup S165): its button is there once the project uses the state or has values, and while the tab
 * is open; request is the key to select, asked for at the field of a step.
 */
export function useStateTab(tabs: string[], open: (path: string) => void) {
  // Runs store values only where a step uses the state, so the files decide.
  const { data } = useLoad("", fetchState, { on: ["server", "tree", "saved"], keep: { overErrors: true } });
  const [request, setRequest] = useState<(StateTarget & { seq: number }) | null>(null);
  useWindowEvent<StateTarget>(openStateEvent, (target) => {
    open(stateTab);
    setRequest((r) => ({ ...target, seq: (r?.seq ?? 0) + 1 }));
  });
  const shown = tabs.includes(stateTab) || !!data && (data.used || data.values.length > 0);
  return { shown, request };
}
