import type { ComponentProps } from "react";
import type { GraphKind } from "../../workflow";
import { BottomPanel } from "../BottomPanel";
import { DataPanel } from "../DataPanel";
import { PreviewPanel } from "../PreviewPanel";
import type { Setter } from "./types";
import type { FileRun } from "./useFileRun";
import type { Preview } from "./usePreview";

/**
 * The panel below the canvas with its tabs: problems, log, the data preview of a pipeline (S44)
 * and the data of each step of a workflow (mockup E23).
 */
export function FileBottomPanel({
  graphKind,
  preview,
  setPreview,
  startPreview,
  endPreview,
  runs,
  onShowInLog,
  onOpenRuns,
  defaultJoin,
  ...rest
}: Omit<ComponentProps<typeof BottomPanel>, "preview" | "data"> & {
  graphKind: GraphKind | null;
  preview: Preview | null;
  setPreview: Setter<Preview | null>;
  startPreview: (upTo: string, limit?: number) => Promise<void>;
  endPreview: () => void;
  runs: FileRun;
  onShowInLog: (actionId: string) => void;
  onOpenRuns: () => void;
  /** settings.defaultJoin of project.yaml (mockup E26). */
  defaultJoin?: string;
}) {
  const graph = rest.workflow;
  const { shownRun, dataAction } = runs;
  return (
    <BottomPanel
      {...rest}
      preview={
        preview && graphKind === "pipeline"
          ? {
              failed: !!preview.error || (!!preview.result && preview.result.status !== "succeeded"),
              onClose: endPreview,
              content: (
                <PreviewPanel
                  upTo={preview.upTo}
                  result={preview.result}
                  loading={preview.loading}
                  error={preview.error}
                  links={graph?.links ?? []}
                  selected={preview.selected}
                  onSelect={(selected) => setPreview((p) => p && { ...p, selected })}
                  limit={preview.limit}
                  onLimit={(limit) => void startPreview(preview.upTo, limit)}
                  onRefresh={() => void startPreview(preview.upTo, preview.limit)}
                />
              ),
            }
          : null
      }
      data={
        graphKind === "workflow" && graph
          ? {
              failed: !!dataAction && shownRun?.actions[dataAction]?.status === "failed",
              following: !!shownRun,
              content: (
                <DataPanel
                  workflow={graph}
                  defaultJoin={defaultJoin}
                  run={shownRun}
                  steps={runs.stepsOfRun}
                  links={runs.linkResults}
                  onShowLink={runs.showLink}
                  actionId={dataAction}
                  onSelect={runs.showData}
                  onRun={() => runs.requestRun(false)}
                  onShowInLog={onShowInLog}
                  onOpenRuns={onOpenRuns}
                />
              ),
            }
          : null
      }
    />
  );
}
