import type { ReactNode } from "react";
import icon from "../../../design/logo/runnel-icon.svg";
import wordmark from "../../../design/logo/runnel-wordmark.svg";
import wordmarkInverse from "../../../design/logo/runnel-wordmark-inverse.svg";
import type { ProjectInfo } from "../api";
import { CopyPath } from "./fileview/controls";
import { HistoryIcon, ProjectIcon, StateIcon } from "./Icons";
import { MoreMenu, type MoreMenuProps } from "./MoreMenu";
import { Button } from "./ui/Button";
import { tip } from "./ui/Tooltip";

/**
 * The header (mockup E58): the project like an open file, then places with symbol and text, the
 * switches of the panels as symbols, and everything rare in one menu.
 */
export function Header(props: {
  project: ProjectInfo | null;
  /** Runs of the project running now, shown on the button "Runs" (mockup S26d). */
  running: number;
  runsOpen: boolean;
  onRuns: () => void;
  /** The state between runs (mockup S165); missing in a project without. */
  state: { open: boolean; onOpen: () => void } | null;
  /** Switches of the layout (mockup E30). */
  layout: ReactNode;
  more: MoreMenuProps;
}) {
  return (
    <header className="flex min-w-0 items-center gap-4 border-b border-border bg-background px-4 *:shrink-0">
      <div className="flex items-center gap-2">
        <img src={icon} alt="" width={20} height={20} />
        <img src={wordmark} alt="Runnel" className="h-3.75 [[data-theme=dark]_&]:hidden" />
        <img src={wordmarkInverse} alt="Runnel" className="hidden h-3.75 [[data-theme=dark]_&]:inline" />
      </div>
      <div className="h-6 w-px bg-border" />
      {/* In a narrow window only the name of the project gets shorter (mockup E30). */}
      <div className="flex min-w-0 shrink! items-center gap-2" data-testid="project">
        <ProjectIcon className="shrink-0 text-muted-foreground" />
        <span className="truncate font-semibold" {...tip(props.project?.dir)}>{props.project?.name || "…"}</span>
        <CopyPath project path={props.project?.dir || null} />
      </div>
      <div className="flex-1 shrink!" />
      <div className="flex items-center gap-0.5">
        <Button kind="ghost" className="text-sm!" icon={<HistoryIcon />} tooltip="Runs of the project" pressed={props.runsOpen} onClick={props.onRuns}>
          Runs
          {props.running > 0 && (
            <span {...tip(`${props.running} running`)} className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-status-running/15 px-1.5 text-2xs font-semibold text-status-running">
              {props.running}
            </span>
          )}
        </Button>
        {props.state && (
          <Button kind="ghost" className="text-sm!" icon={<StateIcon />} tooltip="Values kept between runs" pressed={props.state.open} onClick={props.state.onOpen}>
            State
          </Button>
        )}
      </div>
      <div className="h-6 w-px bg-border" />
      {props.layout}
      <div className="h-6 w-px bg-border" />
      <MoreMenu {...props.more} />
    </header>
  );
}
