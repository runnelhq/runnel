import { useId, useState, type ReactNode } from "react";
import { environmentOptions, useProjectFiles } from "../files";
import { otherAccount, proposedSetup, setupCommands, setupProblems, type ServiceSetup, type SetupChoice } from "../services";
import { WarningIcon } from "./Icons";
import { Command, footClass } from "./ServiceCommand";
import { Checkbox, TextField } from "./ui/fields";
import { Fold } from "./ui/Fold";
import type { Option } from "./ui/options";
import { Select } from "./ui/Select";

/**
 * Options that build the command to set up a Windows service (mockup S164,
 * design/mockups/s164-service-setup.html). Nothing here is saved, so the fields have no key
 * and their help stands beside them.
 */

function Row(props: { label: string; help: ReactNode; error?: string; children: (f: { id: string; labelledBy: string; invalid: boolean }) => ReactNode }) {
  const id = useId();
  return (
    <div className="mt-2.5 grid grid-cols-[110px_minmax(0,240px)_1fr] items-start gap-x-3" data-testid="setup-row">
      <label id={`${id}-label`} htmlFor={id} className="pt-1.5 font-medium">
        {props.label}
      </label>
      <div>{props.children({ id, labelledBy: `${id}-label`, invalid: !!props.error })}</div>
      {props.error ? (
        <div role="alert" className="pt-1.5 text-2xs text-status-failed">
          ✖ {props.error}
        </div>
      ) : (
        <div className="pt-1.5 text-2xs text-muted-foreground">{props.help}</div>
      )}
    </div>
  );
}

const accounts: Option[] = [
  { value: "", label: "LocalService" },
  { value: "NetworkService", label: "NetworkService" },
  { value: otherAccount, label: "Other account…" },
];
const accountHelp: Record<string, string> = {
  "": "Few rights, no password; hardly any network shares",
  NetworkService: "Reaches shares as the computer, no password",
  [otherAccount]: "Needs the right “Log on as a service”",
};
const starts: Option[] = [
  { value: "", label: "Automatic, delayed" },
  { value: "auto", label: "Automatic" },
  { value: "manual", label: "Manual" },
];
const startHelp: Record<string, string> = { "": "With Windows, shortly after its start", auto: "With Windows", manual: "Only when someone starts it" };
const listeners: Option[] = [
  { value: "local", label: "Only from this computer" },
  { value: "network", label: "From the network, HTTPS" },
  { value: "off", label: "Off" },
];

export function ServiceSetupForm({ setup, environments }: { setup: ServiceSetup; environments: string[] }) {
  const files = useProjectFiles();
  // Only what was chosen: the proposed values may change, e.g. a port taken meanwhile.
  const [chosen, setChosen] = useState<Partial<SetupChoice>>({});
  const [more, setMore] = useState(false);
  const c = { ...proposedSetup(setup), ...chosen };
  const set = (change: Partial<SetupChoice>) => setChosen((last) => ({ ...last, ...change }));
  const problems = setupProblems(c, setup);
  const wrong = Object.keys(problems).length > 0;
  const commands = setupCommands(c, setup);
  const listenerHelp = {
    local: `Port ${setup.listenerPort}`,
    network: `Port ${setup.listenerPort}, self-signed certificate; open the firewall`,
    off: "All other triggers still run",
  };
  return (
    <>
      {environments.length > 0 && (
        <Row label="Environment" help={c.environment ? "Triggers of other environments stay inactive" : "The triggers of all environments run"}>
          {(f) => (
            <Select {...f} value={c.environment} options={[{ value: "", label: "None" }, ...environmentOptions(environments, c.environment, files)]} onChange={(environment) => set({ environment })} />
          )}
        </Row>
      )}
      <Row label="Account" help={accountHelp[c.account]}>
        {(f) => <Select {...f} value={c.account} options={accounts} onChange={(account) => set({ account })} />}
      </Row>
      {c.account === otherAccount && (
        <Row label="Account name" help="The console asks for the password; it is not entered here" error={c.user ? problems.user : undefined}>
          {(f) => <TextField id={f.id} invalid={f.invalid} code value={c.user} placeholder="CORP\svc-orders" onChange={(e) => set({ user: e.target.value.trim() })} />}
        </Row>
      )}
      <Row label="Start" help={startHelp[c.start]}>
        {(f) => <Select {...f} value={c.start} options={starts} onChange={(start) => set({ start })} />}
      </Row>
      {setup.httpTriggers && (
        <Row label="HTTP triggers" help={listenerHelp[c.http]}>
          {(f) => <Select {...f} value={c.http} options={listeners} onChange={(http) => set({ http: http as SetupChoice["http"] })} />}
        </Row>
      )}
      <div className="mt-3 flex items-center gap-1.5">
        <Fold open={more} onToggle={() => setMore(!more)} className="-ml-1 text-xs font-medium">
          More options
        </Fold>
        {!more && <span className="text-2xs text-muted-foreground">name, port, editor</span>}
      </div>
      {more && (
        <>
          <Row label="Name" help="Another name for each further service" error={problems.name}>
            {(f) => <TextField id={f.id} invalid={f.invalid} code value={c.name} onChange={(e) => set({ name: e.target.value.trim() })} />}
          </Row>
          <Row label="Port" help="For health and metrics on this computer" error={problems.port}>
            {(f) => <TextField id={f.id} invalid={f.invalid} code inputMode="numeric" value={c.port} onChange={(e) => set({ port: e.target.value.trim() })} />}
          </Row>
          <Row
            label="Editor"
            help={
              <>
                Otherwise edit with <span className="font-mono">runnel serve --no-triggers</span>
              </>
            }
          >
            {(f) => (
              <span className="flex items-center gap-2 pt-1.5">
                <Checkbox id={f.id} checked={c.editor} onChange={(e) => set({ editor: e.target.checked })} />
                <label htmlFor={f.id}>Also serve the editor</label>
              </span>
            )}
          </Row>
          {c.editor && (
            <div className="mt-2.5 flex gap-2 rounded-md bg-warning-soft px-2.5 py-2" data-testid="editor-warning">
              <WarningIcon width={14} height={14} className="mt-0.5 flex-none text-warning" />
              <span>
                <b>The editor has no login:</b> anyone on this computer could change and start workflows with the rights of the service account.
              </span>
            </div>
          )}
        </>
      )}
      <div className="mt-4">
        {wrong ? (
          <p className="m-0 text-muted-foreground" data-testid="setup-incomplete">
            {problems.user && !c.user ? "Enter the account to get the command." : "Correct the marked options to get the command."}
          </p>
        ) : (
          <>
            <Command label="Set up" text={commands.install} />
            <Command label="Then" text={commands.start} />
          </>
        )}
      </div>
      <p className={footClass}>Both need a console opened “as administrator”. This page shows the service as soon as it is there.</p>
    </>
  );
}
