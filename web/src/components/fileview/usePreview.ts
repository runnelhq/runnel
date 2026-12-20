import { useCallback, useEffect, useEffectEvent, useRef, useState, type RefObject } from "react";
import { runPreview, type PreviewResult } from "../../preview";
import { loadRunSettings } from "../../run";
import type { BottomTab } from "../BottomPanel";
import type { Selection } from "../Canvas";
import type { PreviewSelection } from "../PreviewPanel";
import type { Doc, Setter } from "./types";

/** The data preview of a pipeline (S44): up to which transform, its result and what is shown. */
export interface Preview {
  upTo: string;
  limit: number;
  result: PreviewResult | null;
  error: string | null;
  loading: boolean;
  selected: PreviewSelection;
}

/** The data preview (S44): runs the text shown, with the values remembered for Run. */
export function usePreview(opts: {
  path: string;
  selection: Selection;
  docRef: RefObject<Doc | null>;
  pending: RefObject<Promise<unknown> | null>;
  flushTyping: RefObject<(() => void) | null>;
  setBottomTab: Setter<BottomTab | null>;
}) {
  const { path, selection, docRef, pending, flushTyping, setBottomTab } = opts;
  const [preview, setPreview] = useState<Preview | null>(null);
  const previewSeq = useRef(0);
  const startPreview = useCallback(
    async (upTo: string, limit?: number) => {
      flushTyping.current?.();
      await pending.current?.catch(() => undefined);
      const current = docRef.current;
      if (!current) return;
      const seq = ++previewSeq.current;
      const lim = limit ?? 100;
      setPreview((p) => ({
        upTo,
        limit: lim,
        result: p?.upTo === upTo ? p.result : null,
        error: null,
        loading: true,
        selected: p?.upTo === upTo ? p.selected : "output",
      }));
      setBottomTab("preview");
      const settings = loadRunSettings(path);
      try {
        const result = await runPreview({ path, content: current.text, transform: upTo, limit: lim, environment: settings?.environment, params: settings?.params });
        if (seq === previewSeq.current) setPreview((p) => p && { ...p, result, loading: false });
      } catch (err) {
        if (seq === previewSeq.current) setPreview((p) => p && { ...p, result: null, error: err instanceof Error ? err.message : String(err), loading: false });
      }
    },
    [path, docRef, pending, flushTyping, setBottomTab],
  );
  const endPreview = useCallback(() => {
    previewSeq.current++;
    setPreview(null);
    setBottomTab((t) => (t === "preview" ? null : t));
  }, [setBottomTab]);
  // A link selected on the canvas shows its records in the preview; only a new selection
  // switches the link, a new preview keeps the shown one.
  const showLink = useEffectEvent((link: number) => {
    if (preview?.result?.links[link]) setPreview((p) => p && { ...p, selected: link });
  });
  useEffect(() => {
    const link = selection.links.length === 1 && selection.actions.length === 0 ? selection.links[0] : undefined;
    if (link !== undefined) showLink(link);
  }, [selection]);
  return { preview, setPreview, startPreview, endPreview };
}
