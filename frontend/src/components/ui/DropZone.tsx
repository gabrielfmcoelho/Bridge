"use client";

import { useState } from "react";
import Icon from "@/components/ui/Icon";
import { ICON_PATHS } from "@/lib/icon-paths";

/**
 * A file drop area that is also a real, labelled file input: click it, drop on
 * it, or focus it and press Enter. It only hands the files over — checking
 * and uploading them is the caller's.
 */
export default function DropZone({ label, hint, accept, multiple, disabled, onFiles }: {
  /** The visible prompt; with the hint, the input's accessible name. */
  label: string;
  hint?: string;
  /** For the file picker; dropped files are not filtered by it. */
  accept?: string;
  multiple?: boolean;
  disabled?: boolean;
  onFiles: (files: File[]) => void;
}) {
  const [over, setOver] = useState(false);
  const take = (list: FileList | null) => {
    const files = Array.from(list ?? []);
    if (files.length && !disabled) onFiles(multiple ? files : files.slice(0, 1));
  };
  const tone = disabled
    ? "opacity-50 cursor-not-allowed border-[var(--border-default)]"
    : `cursor-pointer hover:border-[var(--accent)] hover:bg-[var(--accent-muted)]/5 ${over ? "border-[var(--accent)] bg-[var(--accent-muted)]/5" : "border-[var(--border-default)]"}`;
  return (
    <label
      onDragOver={(e) => { e.preventDefault(); setOver(true); }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => { e.preventDefault(); setOver(false); take(e.dataTransfer.files); }}
      // The input is visually hidden, so the area shows its focus ring.
      className={`group flex w-full flex-col items-center gap-2 px-4 py-8 text-center border-2 border-dashed rounded-[var(--radius-lg)] transition has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-[var(--accent)] ${tone}`}
    >
      <input
        type="file"
        accept={accept}
        multiple={multiple}
        disabled={disabled}
        className="sr-only"
        // Reset so picking the same file twice still fires onChange.
        onChange={(e) => { take(e.target.files); e.target.value = ""; }}
      />
      <Icon path={ICON_PATHS.cloudUpload} className="w-8 h-8 text-[var(--text-faint)] group-hover:text-[var(--accent)] transition-colors" strokeWidth={1.5} />
      <span className="text-sm text-[var(--text-secondary)]">{label}</span>
      {hint && <span className="text-xs text-[var(--text-muted)]">{hint}</span>}
    </label>
  );
}
