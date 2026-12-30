import { useEffect, useState } from "react";
import { CopyIcon } from "./Icons";
import { IconButton } from "./ui/Button";

export const footClass = "m-0 mt-2 text-2xs text-muted-foreground";

/** A command to copy into a console. */
export function Command({ label, text }: { label: string; text: string }) {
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
