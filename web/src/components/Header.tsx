import type { ReactNode } from "react";
import icon from "../../../design/logo/runnel-icon.svg";
import wordmark from "../../../design/logo/runnel-wordmark.svg";
import wordmarkInverse from "../../../design/logo/runnel-wordmark-inverse.svg";
import type { ProjectInfo } from "../api";
import type { ThemeChoice } from "../theme";
import { keyHint } from "../shortcuts";
import { HistoryIcon, KeyboardIcon, MonitorIcon, MoonIcon, SunIcon } from "./Icons";

const themes: { value: ThemeChoice; label: string; title: string; Icon: typeof SunIcon }[] = [
  { value: "system", label: "System", title: "Follow Windows setting", Icon: MonitorIcon },
  { value: "light", label: "Light", title: "Light", Icon: SunIcon },
  { value: "dark", label: "Dark", title: "Dark", Icon: MoonIcon },
];

export function Header(props: {
  project: ProjectInfo | null;
  theme: ThemeChoice;
  onTheme: (t: ThemeChoice) => void;
  /** Runs of the project running now, shown on the button "Runs" (mockup S26d). */
  running: number;
  runsOpen: boolean;
  onRuns: () => void;
  /** The overview of the keyboard shortcuts is open (mockup E29). */
  shortcutsOpen: boolean;
  onShortcuts: () => void;
  /** Switches of the layout (mockup E30), after the theme. */
  layout?: ReactNode;
}) {
  return (
    <header className="flex min-w-0 items-center gap-4 border-b border-border bg-background px-4 *:shrink-0">
      <div className="flex items-center gap-2">
        <img src={icon} alt="" width={20} height={20} />
        <img src={wordmark} alt="Runnel" className="h-3.75 [[data-theme=dark]_&]:hidden" />
        <img src={wordmarkInverse} alt="Runnel" className="hidden h-3.75 [[data-theme=dark]_&]:inline" />
      </div>
      <div className="h-6 w-px bg-border" />
      {/* In a narrow window only the folder of the project gets shorter (mockup E30). */}
      <div className="flex min-w-0 shrink! items-baseline gap-2" data-testid="project">
        <span className="label-caps">Project</span>
        <span className="font-semibold">{props.project?.name || "…"}</span>
        <span className="truncate font-mono text-xs text-muted-foreground">{props.project?.dir}</span>
      </div>
      <div className="flex-1 shrink!" />
      <button
        type="button"
        title="Runs of the project"
        aria-pressed={props.runsOpen}
        onClick={props.onRuns}
        className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium aria-pressed:border-accent aria-pressed:bg-accent aria-pressed:text-accent-foreground"
      >
        <HistoryIcon width={14} height={14} />
        Runs
        {props.running > 0 && (
          <span title={`${props.running} running`} className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-status-running/15 px-1.5 text-[10px] font-semibold text-status-running">
            {props.running}
          </span>
        )}
      </button>
      <button
        type="button"
        aria-label="Keyboard shortcuts"
        title={`Keyboard shortcuts (${keyHint("shortcuts")})`}
        aria-keyshortcuts="Shift+? Control+/"
        aria-pressed={props.shortcutsOpen}
        onClick={props.onShortcuts}
        className="inline-grid size-7 cursor-pointer place-items-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground aria-pressed:bg-accent aria-pressed:text-accent-foreground"
      >
        <KeyboardIcon width={17} height={17} />
      </button>
      <div
        role="group"
        aria-label="Theme"
        className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5"
      >
        {themes.map(({ value, label, title, Icon }) => (
          <button
            key={value}
            type="button"
            title={title}
            aria-pressed={props.theme === value}
            onClick={() => props.onTheme(value)}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-sm px-2 py-0.75 text-xs text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm"
          >
            <Icon width={14} height={14} />
            {label}
          </button>
        ))}
      </div>
      {props.layout && (
        <>
          <div className="h-6 w-px bg-border" />
          {props.layout}
        </>
      )}
    </header>
  );
}
