import { type ComponentProps, useEffect, useState } from "react";
import { HistoryIcon, StateIcon } from "./Icons";
import { RunsView } from "./RunsView";
import { StateView } from "./StateView";

const views = [
  ["runs", "Runs", HistoryIcon],
  ["state", "State", StateIcon],
] as const;
type View = (typeof views)[number][0];

/**
 * The tab "Runs" with its two views (mockup S104c2): the list of runs and the state they leave behind. Both stay
 * mounted once open, so that filters and typed values stay.
 */
export function RunsTab(props: Omit<ComponentProps<typeof RunsView>, "switcher">) {
  const { active, request } = props;
  const [view, setView] = useState<View>("runs");
  const [stateOpened, setStateOpened] = useState(false);
  // Requests from elsewhere ("All runs of this file") and from the state ("Show the run") mean the list.
  const [own, setOwn] = useState<typeof request>(null);
  useEffect(() => {
    if (!request) return;
    setOwn(request);
    setView("runs");
  }, [request]);
  const show = (v: View) => {
    setView(v);
    if (v === "state") setStateOpened(true);
  };

  const switcher = (
    <>
      <div role="group" aria-label="View" className="inline-flex shrink-0 gap-0.5 rounded-md border border-border bg-muted p-0.5">
        {views.map(([v, label, Icon]) => (
          <button
            key={v}
            type="button"
            aria-pressed={view === v}
            onClick={() => show(v)}
            className="inline-flex h-5.5 cursor-pointer items-center gap-1.5 rounded-sm border-0 bg-transparent px-2 text-xs text-muted-foreground aria-pressed:bg-background aria-pressed:font-medium aria-pressed:text-foreground aria-pressed:shadow-sm"
          >
            <Icon width={13} height={13} />
            {label}
          </button>
        ))}
      </div>
      <span className="mx-1 h-5 w-px shrink-0 bg-border" />
    </>
  );
  return (
    <>
      <div className={view === "runs" ? "flex min-h-0 min-w-0 flex-1" : "hidden"}>
        <RunsView {...props} active={active && view === "runs"} request={own} switcher={switcher} />
      </div>
      {stateOpened && (
        <div className={view === "state" ? "flex min-h-0 min-w-0 flex-1" : "hidden"}>
          <StateView
            active={active && view === "state"}
            tick={props.tick}
            switcher={switcher}
            onSummary={props.onSummary}
            onShowRun={(id) => {
              setOwn((r) => ({ filter: {}, select: id, seq: (r?.seq ?? 0) + 1 }));
              setView("runs");
            }}
          />
        </div>
      )}
    </>
  );
}
