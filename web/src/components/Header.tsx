import type { ReactNode } from "react";
import icon from "../../../design/logo/runnel-icon.svg";
import wordmark from "../../../design/logo/runnel-wordmark.svg";
import wordmarkInverse from "../../../design/logo/runnel-wordmark-inverse.svg";
import type { ProjectInfo } from "../api";
import type { ThemeChoice } from "../theme";
import { keyHint } from "../shortcuts";
import { HistoryIcon, KeyboardIcon, MonitorIcon, MoonIcon, StateIcon, SunIcon } from "./Icons";
import { Button, IconButton } from "./ui/Button";
import { tip } from "./ui/Tooltip";
import { Views } from "./ui/Views";

const themes: { value: ThemeChoice; label: string; title?: string; Icon: typeof SunIcon }[] = [
  { value: "system", label: "System", title: "Follow Windows setting", Icon: MonitorIcon },
  { value: "light", label: "Light", Icon: SunIcon },
  { value: "dark", label: "Dark", Icon: MoonIcon },
];

export function Header(props: {
  project: ProjectInfo | null;
  theme: ThemeChoice;
  onTheme: (t: ThemeChoice) => void;
  /** Runs of the project running now, shown on the button "Runs" (mockup S26d). */
  running: number;
  runsOpen: boolean;
  onRuns: () => void;
  /** The state between runs (mockup S165); missing in a project without. */
  state: { open: boolean; onOpen: () => void } | null;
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
      <Button icon={<HistoryIcon width={14} height={14} />} tooltip="Runs of the project" pressed={props.runsOpen} onClick={props.onRuns}>
        Runs
        {props.running > 0 && (
          <span {...tip(`${props.running} running`)} className="inline-grid h-4 min-w-4.5 place-items-center rounded-full bg-status-running/15 px-1.5 text-2xs font-semibold text-status-running">
            {props.running}
          </span>
        )}
      </Button>
      {props.state && (
        <Button icon={<StateIcon width={14} height={14} />} tooltip="Values kept between runs" pressed={props.state.open} onClick={props.state.onOpen}>
          State
        </Button>
      )}
      <IconButton size={30} label="Keyboard shortcuts" keys={keyHint("shortcuts")} aria-keyshortcuts="Shift+? Control+/" pressed={props.shortcutsOpen} onClick={props.onShortcuts}>
        <KeyboardIcon width={17} height={17} />
      </IconButton>
      <Views
        label="Theme"
        value={props.theme}
        options={themes.map(({ value, label, title, Icon }) => ({ value, label, icon: <Icon width={14} height={14} />, tooltip: title }))}
        onChange={props.onTheme}
      />
      {props.layout && (
        <>
          <div className="h-6 w-px bg-border" />
          {props.layout}
        </>
      )}
    </header>
  );
}
