import { useEffect, useState } from "react";
import { servicesChip, startText, useServices, type ProjectService } from "../services";
import { FormSection } from "./FormSection";
import { CopyIcon, WarningIcon } from "./Icons";
import { StatusChip } from "./StatusChip";
import { IconButton } from "./ui/Button";

/**
 * The Windows services that run the project (mockup S161, design/mockups/s161-service.html).
 * Only shown: what needs administrator rights is a command to copy, because the editor has
 * no login and must not get them (B1 of the threat model).
 */

/** A command to copy into a console. */
function Command({ label, text }: { label: string; text: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <div className="mt-2.5 flex items-center gap-2 rounded-md border border-border bg-muted py-1 pr-1 pl-2.5 text-2xs">
      <span className="flex-none text-muted-foreground">{label}</span>
      <code className="min-w-0 flex-1 font-mono break-words text-foreground">{text}</code>
      <IconButton
        label={copied ? "Copied" : `Copy the command: ${label}`}
        tooltip={copied ? "Copied" : "Copy"}
        onMuted
        onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true), () => setCopied(false))}
      >
        {copied ? "✔" : <CopyIcon width={13} height={13} />}
      </IconButton>
    </div>
  );
}

function Service({ service }: { service: ProjectService }) {
  const running = service.state === "running";
  const rows: [string, string | number][] = [
    ["Account", service.account],
    ["Start", startText(service.start)],
    ...(service.environment ? ([["Environment", service.environment]] as [string, string | number][]) : []),
    ["Port", service.port],
  ];
  return (
    <div data-testid="service" className="[&+&]:mt-3 [&+&]:border-t [&+&]:border-border [&+&]:pt-3">
      <div className="mb-1.5 flex items-center gap-2">
        <b className="font-mono text-xs font-semibold">{service.name}</b>
        <span className={"ml-auto " + (running ? "text-success" : "text-warning")}>
          {running ? "●" : "■"} {service.state}
        </span>
      </div>
      <dl className="m-0 grid grid-cols-[88px_1fr] gap-x-2.5 gap-y-0.75">
        {rows.map(([name, value]) => (
          <div key={name} className="contents">
            <dt className="text-muted-foreground">{name}</dt>
            <dd className="m-0">{value}</dd>
          </div>
        ))}
        <dt className="text-muted-foreground">Log</dt>
        <dd className="m-0 font-mono text-2xs/5 break-all">{service.log}</dd>
      </dl>
      {running ? <Command label="Stop" text={service.stopCommand} /> : <Command label="Start" text={service.startCommand} />}
    </div>
  );
}

const footClass = "m-0 mt-2 text-2xs text-muted-foreground";
const AdminNote = () => <p className={footClass}>Starting and stopping needs a console opened “as administrator”.</p>;

/** The chip in the status bar; not there without a service of the project. */
export function ServicesChip() {
  const info = useServices();
  const [open, setOpen] = useState(false);
  const chip = servicesChip(info);
  if (!info || !chip) return null;
  const several = info.services.length > 1;
  const title = several ? "Windows services of this project" : "Windows service of this project";
  const [subject, are] = several ? ["the services", "are"] : ["the service", "is"];
  return (
    <StatusChip
      testId="services-chip"
      open={open}
      onOpen={setOpen}
      dialog={title}
      width="w-115"
      chip={
        <>
          <span className={chip.ok ? "text-success" : "text-warning"}>{chip.symbol}</span>
          {chip.text}
        </>
      }
    >
      <h4 className="m-0 mb-2 text-sm font-semibold">{title}</h4>
      {info.triggers && (
        <div data-testid="services-hint" className="mb-3 flex gap-2 rounded-md bg-warning-soft px-2.5 py-2">
          <WarningIcon width={14} height={14} className="mt-0.5 flex-none text-warning" />
          {info.triggers === "none" ? (
            <span>
              <b>No triggers run now:</b> {subject} {are} stopped, and they are off in this editor.
            </span>
          ) : (
            <span>
              <b>Triggers run twice:</b> {several ? "a service" : "the service"} and this editor both start them. Restart the editor with{" "}
              <span className="font-mono text-2xs">runnel serve --no-triggers</span>.
            </span>
          )}
        </div>
      )}
      {info.services.map((s) => (
        <Service key={s.name} service={s} />
      ))}
      <AdminNote />
    </StatusChip>
  );
}

/** The section "Windows service" of project.yaml: the services, or how to set one up; only on Windows. */
export function ServicesSection() {
  const info = useServices();
  if (!info) return null;
  return (
    <FormSection title={info.services.length > 1 ? "Windows services" : "Windows service"} count={info.services.length || undefined}>
      <div className="px-4 pb-2 text-xs">
        {info.services.map((s) => (
          <Service key={s.name} service={s} />
        ))}
        {info.services.length > 0 && <AdminNote />}
        {info.install && info.start && (
          <>
            <p className="m-0">
              No Windows service runs this project.{" "}
              <span className="text-muted-foreground">A service runs the triggers without anyone logged in, also after a restart of the computer.</span>
            </p>
            <Command label="Set up" text={info.install} />
            <Command label="Then" text={info.start} />
            <p className={footClass}>Both need a console opened “as administrator”. This page shows the service as soon as it is there.</p>
          </>
        )}
      </div>
    </FormSection>
  );
}
