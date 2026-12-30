import { type ComponentProps, useEffect, useState } from "react";
import { HistoryIcon, StateIcon } from "./Icons";
import { RunsView } from "./RunsView";
import { StateView } from "./StateView";
import { Views, type ViewOption } from "./ui/Views";

type View = "runs" | "state";
const views: ViewOption<View>[] = [
  { value: "runs", label: "Runs", icon: <HistoryIcon width={13} height={13} /> },
  { value: "state", label: "State", icon: <StateIcon width={13} height={13} /> },
];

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
      <Views label="View" value={view} options={views} onChange={show} />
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
