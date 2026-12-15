import type { ComponentProps } from "react";
import type { GraphKind } from "../../workflow";
import { BottomPanel } from "../BottomPanel";
import { DataPanel } from "../DataPanel";
import { PreviewPanel } from "../PreviewPanel";
import { TestsPanel } from "../TestsPanel";
import { useFailedTests } from "../../tests";
import type { CallRef } from "../../stepdata";
import type { Setter } from "./types";
import type { CallViewState } from "./useCallView";
import type { FileRun } from "./useFileRun";
import type { Preview } from "./usePreview";

/**
 * The panel below the canvas with its tabs: problems, log, the data preview of a pipeline (S44)
 * and the data of each step of a workflow (mockup E23), also of the steps inside a call of a composite
 * action (mockup E44a, state inner).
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
  call,
  onOpenCall,
  testTarget,
  onOpenFile,
  onReloadExplorer,
  ...rest
}: Omit<ComponentProps<typeof BottomPanel>, "preview" | "data" | "tests"> & {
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
  /** A composite action showing a call from a run: its steps replace those of the run of the file. */
  call?: { state: CallViewState; type: string } | null;
  onOpenCall: (chain: CallRef[], actionId: string, type: string, run: number, entry: number) => void;
  /** The pipeline or workflow of the file, for the tab "Tests" (mockup E46a, state list); null: no tab. */
  testTarget: { kind: "pipeline" | "workflow"; name: string } | null;
  onOpenFile: (path: string) => void;
  onReloadExplorer: () => void;
}) {
  const failedTests = useFailedTests(testTarget?.kind ?? "", testTarget?.name ?? "");
  const graph = rest.workflow;
  const inner = call?.state.view ? call.state : null;
  const shownRun = inner ? inner.run : runs.shownRun;
  const dataAction = inner ? inner.dataAction : runs.dataAction;
  const chain = inner?.chain ?? [];
  return (
    <BottomPanel
      {...rest}
      tests={testTarget ? { failed: failedTests, content: <TestsPanel target={testTarget} onOpenFile={onOpenFile} onReloadExplorer={onReloadExplorer} /> } : null}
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
        (graphKind === "workflow" || inner) && graph
          ? {
              failed: !!dataAction && shownRun?.actions[dataAction]?.status === "failed",
              following: !!shownRun,
              inner: !!inner,
              content: (
                <DataPanel
                  workflow={graph}
                  defaultJoin={defaultJoin}
                  run={shownRun}
                  steps={inner ? inner.steps : runs.stepsOfRun}
                  links={inner ? inner.linkResults : runs.linkResults}
                  onShowLink={inner ? undefined : runs.showLink}
                  actionId={dataAction}
                  onSelect={inner ? inner.showData : runs.showData}
                  call={inner && call ? { chain, action: chain[chain.length - 1].action, type: call.type } : undefined}
                  onOpenCall={(id, type, run, entry) => onOpenCall(chain, id, type, run, entry)}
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
