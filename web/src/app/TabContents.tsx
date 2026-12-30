import type { MappingOf } from "../run";
import type { MappingOrigin } from "../mapping";
import type { ComponentProps } from "react";
import { ErrorBoundary, FileError, PanelError } from "../components/ErrorBoundary";
import { FileView } from "../components/FileView";
import { ImageView } from "../components/ImageView";
import { RunsView } from "../components/RunsView";
import { StateView } from "../components/StateView";
import { kindOf } from "../files";
import type { ProjectInfo } from "../api";
import type { CallView } from "../calls";
import type { ReferenceAction, ReferenceTarget } from "../components/ReferencePanel";
import type { VariablesInfo } from "../reference";
import { isToolTab, runsTab, stateTab } from "../runs";
import type { TabViews } from "../tabmemory";
import type { Problem } from "../workflow";
import { variableWarning } from "./tabs";

type FileProps = ComponentProps<typeof FileView>;
type RunsProps = ComponentProps<typeof RunsView>;

/**
 * The contents of the open tabs: the list of runs (S26e1), the state (S165) and a view per file. Every tab stays mounted; the inactive
 * ones are hidden. An error in a file stays in its tab.
 */
export function TabContents(props: {
  tabs: string[];
  active: string;
  runFiles: string[];
  triggers: RunsProps["triggers"];
  project: ProjectInfo | null;
  files: Set<string>;
  views: TabViews;
  reloads: Record<string, number>;
  request: { path: string; seq: number; action: ReferenceAction } | null;
  showRun: { path: string; id: string; seq: number; mapping?: MappingOf } | null;
  showCall: (CallView & { seq: number }) | null;
  showStep: { path: string; id: string; seq: number } | null;
  /** Where pipelines were opened from (S56c3). */
  origins: Record<string, MappingOrigin>;
  runsRequest: RunsProps["request"];
  stateRequest: ComponentProps<typeof StateView>["request"];
  variables: VariablesInfo | null;
  secretsMissing: number;
  secretProblemsOf: Map<string, Problem[]>;
  onOpen: (path: string) => void;
  onOpenRun: (path: string, id: string) => void;
  /** Asks for a file to open. */
  onFindFile: () => void;
  /** Opens the list of runs with a filter and the run to select. */
  onRunsOf: (filter: { path?: string }, select?: string) => void;
  onSummary: FileProps["onSummary"];
  onRun: FileProps["onRun"];
  onPalette: FileProps["onPalette"];
  onReference: (target: ReferenceTarget | null) => void;
  onDirty: FileProps["onDirty"];
  onRegister: FileProps["onRegister"];
  onView: FileProps["onView"];
}) {
  const { tabs, active, runFiles, triggers, project, files, views, reloads, request, showRun, showCall, runsRequest, variables, secretsMissing, secretProblemsOf, onDirty, onRegister, onView } = props;
  return (
    <>
      {tabs.includes(runsTab) && (
        <div className={active === runsTab ? "flex min-h-0 flex-1" : "hidden"}>
          <ErrorBoundary fallback={(error, retry) => <PanelError error={error} onRetry={retry} />}>
            <RunsView
              active={active === runsTab}
              files={runFiles}
              triggers={triggers}
              keepDays={project?.history?.keepDays}
              maxRuns={project?.history?.maxRuns}
              onOpenFile={props.onOpen}
              onFindFile={props.onFindFile}
              onOpenRun={props.onOpenRun}
              request={runsRequest}
              onSummary={props.onSummary}
            />
          </ErrorBoundary>
        </div>
      )}
      {tabs.includes(stateTab) && (
        <div className={active === stateTab ? "flex min-h-0 flex-1" : "hidden"}>
          <ErrorBoundary fallback={(error, retry) => <PanelError error={error} onRetry={retry} />}>
            <StateView active={active === stateTab} request={props.stateRequest} onSummary={props.onSummary} onShowRun={(id) => props.onRunsOf({}, id)} />
          </ErrorBoundary>
        </div>
      )}
      {tabs.filter((path) => !isToolTab(path)).map((path) => (
        // An error in a file stays in its tab; the message shows while the tab is active.
        <ErrorBoundary
          key={`${path}#${reloads[path] ?? 0}`}
          fallback={(error, retry) => (path === active ? <FileError path={path} error={error} onRetry={retry} /> : null)}
        >
          {kindOf(path) === "image" ? (
            <ImageView
              path={path}
              projectDir={project?.dir ?? null}
              active={path === active}
              onSummary={props.onSummary}
              onRun={props.onRun}
              onPalette={props.onPalette}
              onReference={props.onReference}
            />
          ) : (
            <FileView
              path={path}
              active={path === active}
              projectDir={project?.dir ?? null}
              project={project}
              onRun={props.onRun}
              onSummary={props.onSummary}
              onPalette={props.onPalette}
              onReference={props.onReference}
              request={request?.path === path ? request : null}
              variableWarning={variableWarning(variables, path, secretsMissing)}
              onDirty={onDirty}
              onRegister={onRegister}
              secretProblems={secretProblemsOf.get(path)}
              files={files}
              onOpenFile={props.onOpen}
              showRun={showRun?.path === path ? showRun : null}
              showCall={showCall?.path === path ? showCall : null}
              showStep={props.showStep?.path === path ? props.showStep : null}
              origin={props.origins[path] ?? null}
              initialView={views[path]}
              onView={onView}
              onRunsOf={(p) => props.onRunsOf({ path: p })}
              onShowRun={(id) => props.onRunsOf({}, id)}
            />
          )}
        </ErrorBoundary>
      ))}
    </>
  );
}
