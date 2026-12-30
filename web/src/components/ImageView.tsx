import { useEffect, useState } from "react";
import { fetchBlob, kindLabel } from "../files";
import { useLoad } from "../load";
import { formatBytes } from "../plugins";
import { FileBar } from "./fileview/FileBar";
import { FileNotice } from "./fileview/notices";
import { APIError } from "../request";

/**
 * Shows an image of the project (R8): loaded through the file API as a blob, centered and
 * scaled down to the view (never up), with its dimensions and file size. SVG is shown only
 * as <img>, which runs no scripts. The view stays mounted while its tab is open.
 */
export function ImageView(props: {
  path: string;
  /** Absolute path of the project, for "Copy path". */
  projectDir: string | null;
  active: boolean;
  onSummary: (summary: string | null) => void;
  /** No run, palette or reference for an image: cleared while its tab is active. */
  onRun: (run: null) => void;
  onPalette: (target: null) => void;
  onReference: (target: null) => void;
}) {
  const { path, active, onSummary, onRun, onPalette, onReference } = props;
  const { data: blob, error } = useLoad(path, () => fetchBlob(path), { on: ["server"] });
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    if (!blob) return;
    const url = URL.createObjectURL(blob);
    setUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [blob]);
  // The blob the browser could not show.
  const [broken, setBroken] = useState<Blob | null>(null);
  const [dims, setDims] = useState<{ width: number; height: number } | null>(null);

  const invalid = !!blob && broken === blob;
  const info = blob && !invalid && dims ? `${dims.width} × ${dims.height} px · ${formatBytes(blob.size)}` : null;
  useEffect(() => {
    if (active) onSummary(info && `${kindLabel.image} · ${info}`);
  }, [active, info, onSummary]);

  useEffect(() => {
    if (!active) return;
    onRun(null);
    onPalette(null);
    onReference(null);
  }, [active, onRun, onPalette, onReference]);

  if (!active) return null;
  if (error) return <FileNotice path={path} code={error instanceof APIError ? error.status : undefined} message={error.message} />;
  if (invalid) return <FileNotice path={path} message="it is not a valid image" />;

  const name = path.slice(path.lastIndexOf("/") + 1);
  return (
    <>
      <FileBar path={path} projectDir={props.projectDir} editsText={false} readOnly="This file can be changed in your image editor" validation={null} checking={false} />
      <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 overflow-hidden p-6">
        {blob && url && (
          <img
            src={url}
            alt={name}
            data-testid="image"
            className="min-h-0 max-w-full object-contain"
            onLoad={(e) => setDims({ width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight })}
            onError={() => setBroken(blob)}
          />
        )}
        <span className="shrink-0 text-xs text-muted-foreground" data-testid="image-info">
          {info ?? "Loading…"}
        </span>
      </div>
    </>
  );
}
