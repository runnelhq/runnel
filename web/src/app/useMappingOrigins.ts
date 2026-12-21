import { useEffect, useMemo, useState } from "react";
import { openMappedEvent, openStepEvent, type MappingOrigin } from "../mapping";
import { useWindowEvent } from "./hooks";

/**
 * Where the open pipelines were opened from (mockup S56b, state open): a pipeline opened from a mapping keeps its
 * mapping while its tab is open, for "↳ <id>" in the tab and the bar back to the mapping. And a transform to select
 * in a file that opens, e.g. the mapping when going back.
 */
export function useMappingOrigins(tabs: string[], open: (path: string) => void) {
  const [all, setAll] = useState<Record<string, MappingOrigin>>({});
  const [showStep, setShowStep] = useState<{ path: string; id: string; seq: number } | null>(null);
  useWindowEvent<{ path: string; origin: MappingOrigin | null }>(openMappedEvent, ({ path, origin }) => {
    open(path);
    setAll((o) => {
      const { [path]: _, ...rest } = o;
      return origin ? { ...rest, [path]: origin } : rest;
    });
  });
  useWindowEvent<{ path: string; id: string }>(openStepEvent, ({ path, id }) => {
    open(path);
    setShowStep((s) => ({ path, id, seq: (s?.seq ?? 0) + 1 }));
  });
  // A closed tab forgets where it came from; opened again, it is an ordinary tab.
  const origins = useMemo(() => Object.fromEntries(Object.entries(all).filter(([path]) => tabs.includes(path))), [all, tabs]);
  useEffect(() => {
    if (Object.keys(origins).length !== Object.keys(all).length) setAll(origins);
  }, [origins, all]);
  return { origins, showStep };
}
