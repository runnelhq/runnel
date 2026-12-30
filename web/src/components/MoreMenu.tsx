import { useRef, useState } from "react";
import { keyHint } from "../shortcuts";
import type { ThemeChoice } from "../theme";
import { MoreIcon } from "./Icons";
import { Menu, MenuItem, MenuLine } from "./Menu";
import { useDismiss } from "./useDismiss";
import { IconButton } from "./ui/Button";

const themes: [ThemeChoice, string][] = [
  ["system", "System"],
  ["light", "Light"],
  ["dark", "Dark"],
];

export interface MoreMenuProps {
  theme: ThemeChoice;
  onTheme: (t: ThemeChoice) => void;
  maximized: boolean;
  onMaximize: () => void;
  onShortcuts: () => void;
}

/** The menu at the end of the header (mockup E58) with what is needed rarely: maximize, keyboard shortcuts and theme. */
export function MoreMenu(props: MoreMenuProps) {
  const [open, setOpen] = useState(false);
  // With the button, so that a click on it closes the menu and does not open it again.
  const ref = useRef<HTMLDivElement>(null);
  const run = (f: () => void) => () => {
    setOpen(false);
    f();
  };
  useDismiss(ref, () => setOpen(false));
  return (
    <div ref={ref} className="relative">
      <IconButton size={30} label="More" aria-haspopup="menu" aria-expanded={open} className={open ? "bg-accent! text-accent-foreground!" : ""} onClick={() => setOpen(!open)}>
        <MoreIcon width={18} height={18} />
      </IconButton>
      {open && (
        <Menu label="More" onClose={() => setOpen(false)} className="absolute top-full right-0 z-40 mt-1 w-68">
          <MenuItem label={props.maximized ? "Restore panels" : "Maximize canvas"} hint={keyHint("maximize")} onClick={run(props.onMaximize)} />
          <MenuItem label="Keyboard shortcuts" hint={keyHint("shortcuts")} onClick={run(props.onShortcuts)} />
          <MenuLine />
          <div role="group" aria-label="Theme">
            <div aria-hidden="true" className="label-caps px-2 pt-2 pb-1">Theme</div>
            {themes.map(([value, label]) => (
              <MenuItem key={value} label={label} checked={props.theme === value} onClick={run(() => props.onTheme(value))} />
            ))}
          </div>
        </Menu>
      )}
    </div>
  );
}
