"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import matter from "gray-matter";
import {
  AlertCircle,
  CheckCircle2,
  Code2,
  ExternalLink,
  Eye,
  FileText,
  Loader2,
  Save,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { safeParseSkillMd } from "@/lib/skill-parser";

/** Skill shape edited by {@link SkillEditor}, with `content` holding the Markdown body without frontmatter. */
export interface EditableSkill {
  id: string;
  name: string;
  description: string;
  content: string;
  profiles: string[];
  enabled: boolean;
  sourceUrl: string | null;
  updatedAt: string;
}

/** Props for {@link SkillEditor}. */
export interface SkillEditorProps {
  mode: "skill" | "agents";
  skill: EditableSkill | null;
  agentsMd: string;
  onSaveSkill: (id: string, rawMarkdown: string, enabled: boolean) => Promise<void>;
  onDeleteSkill: (id: string) => Promise<void>;
  onToggleSkill: (id: string, enabled: boolean) => Promise<void>;
  onSaveAgentsMd: (agentsMd: string) => Promise<void>;
}

function ensureBrowserBuffer(): void {
  if (typeof globalThis === "undefined" || typeof globalThis.Buffer !== "undefined") {
    return;
  }

  class BrowserBufferShim {
    private readonly bytes: Uint8Array;

    constructor(bytes: Uint8Array) {
      this.bytes = bytes;
    }

    static from(input: string): BrowserBufferShim {
      return new BrowserBufferShim(new TextEncoder().encode(input));
    }

    static isBuffer(value: unknown): boolean {
      return value instanceof BrowserBufferShim;
    }

    toString(): string {
      return new TextDecoder().decode(this.bytes);
    }
  }

  (globalThis as unknown as { Buffer: typeof BrowserBufferShim }).Buffer =
    BrowserBufferShim;
}

ensureBrowserBuffer();

function serializeSkill(skill: EditableSkill): string {
  ensureBrowserBuffer();
  const frontmatter = {
    name: skill.name,
    description: skill.description,
    ...(skill.profiles.length > 0 ? { profiles: skill.profiles } : {}),
  };

  try {
    return matter.stringify(skill.content, frontmatter);
  } catch {
    const lines = [
      "---",
      `name: ${skill.name}`,
      `description: ${JSON.stringify(skill.description)}`,
    ];
    if (skill.profiles.length > 0) {
      lines.push("profiles:");
      for (const profile of skill.profiles) {
        lines.push(`  - ${profile}`);
      }
    }
    lines.push("---", "", skill.content.trim(), "");
    return lines.join("\n");
  }
}

function extractMarkdownBody(raw: string): string {
  const match = raw.match(/^---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$)/);
  if (match) {
    return raw.slice(match[0].length);
  }
  return raw;
}

function isSafeHttpUrl(url: string): boolean {
  try {
    const parsed = new URL(url);
    return parsed.protocol === "http:" || parsed.protocol === "https:";
  } catch {
    return false;
  }
}

function renderInline(text: string): React.ReactNode[] {
  const tokenRegex =
    /(`[^`]+`|\[[^\]]+\]\([^)]+\)|\*\*[^*]+\*\*|__[^_]+__|\*[^*]+\*|_[^_]+_)/g;
  const nodes: React.ReactNode[] = [];
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let keyIndex = 0;

  while ((match = tokenRegex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }

    const token = match[0];
    const key = `inline-${keyIndex++}`;

    if (token.startsWith("`") && token.endsWith("`")) {
      nodes.push(
        <code
          key={key}
          className="rounded bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[12px] text-emerald-300 border border-zinc-700/60"
        >
          {token.slice(1, -1)}
        </code>
      );
    } else if (token.startsWith("[")) {
      const linkMatch = token.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
      if (linkMatch) {
        const [, label, href] = linkMatch;
        if (isSafeHttpUrl(href)) {
          nodes.push(
            <a
              key={key}
              href={href}
              target="_blank"
              rel="noopener noreferrer"
              className="text-cyan-400 underline decoration-cyan-500/40 underline-offset-2 hover:text-cyan-300"
            >
              {label}
            </a>
          );
        } else {
          nodes.push(
            <span key={key} className="text-cyan-400">
              {label}
            </span>
          );
        }
      } else {
        nodes.push(token);
      }
    } else if (
      (token.startsWith("**") && token.endsWith("**")) ||
      (token.startsWith("__") && token.endsWith("__"))
    ) {
      nodes.push(
        <strong key={key} className="font-semibold text-zinc-100">
          {token.slice(2, -2)}
        </strong>
      );
    } else if (
      (token.startsWith("*") && token.endsWith("*")) ||
      (token.startsWith("_") && token.endsWith("_"))
    ) {
      nodes.push(
        <em key={key} className="italic text-zinc-200">
          {token.slice(1, -1)}
        </em>
      );
    } else {
      nodes.push(token);
    }

    lastIndex = match.index + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }

  return nodes;
}

function isTableSeparatorLine(line: string): boolean {
  const trimmed = line.trim();
  return /^\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?$/.test(trimmed);
}

function splitTableRow(line: string): string[] {
  return line
    .trim()
    .replace(/^\|/, "")
    .replace(/\|$/, "")
    .split("|")
    .map((cell) => cell.trim());
}

function MarkdownPreview({ markdown }: { markdown: string }) {
  const blocks = useMemo(() => {
    const lines = markdown.split(/\r?\n/);
    const elements: React.ReactNode[] = [];
    let i = 0;
    let blockKey = 0;

    while (i < lines.length) {
      const line = lines[i];
      const trimmed = line.trim();

      if (trimmed.length === 0) {
        i++;
        continue;
      }

      if (trimmed.startsWith("```")) {
        const lang = trimmed.slice(3).trim();
        const codeLines: string[] = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith("```")) {
          codeLines.push(lines[i]);
          i++;
        }
        if (i < lines.length) {
          i++;
        }
        elements.push(
          <div
            key={`block-${blockKey++}`}
            className="my-3 overflow-hidden rounded-lg border border-zinc-800 bg-zinc-950"
          >
            {lang && (
              <div className="border-b border-zinc-800/80 bg-zinc-900/70 px-3 py-1 font-mono text-[11px] uppercase tracking-wider text-zinc-400">
                {lang}
              </div>
            )}
            <pre className="overflow-x-auto p-3 font-mono text-[12px] leading-5 text-zinc-200">
              <code>{codeLines.join("\n")}</code>
            </pre>
          </div>
        );
        continue;
      }

      if (/^(?:---|\*\*\*|___)\s*$/.test(trimmed)) {
        elements.push(
          <hr key={`block-${blockKey++}`} className="my-4 border-zinc-800" />
        );
        i++;
        continue;
      }

      const headingMatch = line.match(/^(#{1,4})\s+(.+)$/);
      if (headingMatch) {
        const level = headingMatch[1].length;
        const text = headingMatch[2];
        const key = `block-${blockKey++}`;
        if (level === 1) {
          elements.push(
            <h1
              key={key}
              className="mt-4 mb-2 text-xl font-semibold tracking-tight text-zinc-50 first:mt-0"
            >
              {renderInline(text)}
            </h1>
          );
        } else if (level === 2) {
          elements.push(
            <h2
              key={key}
              className="mt-5 mb-2 border-b border-zinc-800/80 pb-1 text-base font-semibold text-zinc-100 first:mt-0"
            >
              {renderInline(text)}
            </h2>
          );
        } else if (level === 3) {
          elements.push(
            <h3 key={key} className="mt-4 mb-1.5 text-sm font-semibold text-zinc-200">
              {renderInline(text)}
            </h3>
          );
        } else {
          elements.push(
            <h4 key={key} className="mt-3 mb-1 text-xs font-semibold uppercase tracking-wide text-zinc-300">
              {renderInline(text)}
            </h4>
          );
        }
        i++;
        continue;
      }

      if (trimmed.startsWith(">")) {
        const quoteLines: string[] = [];
        while (i < lines.length && lines[i].trim().startsWith(">")) {
          quoteLines.push(lines[i].trim().replace(/^>\s?/, ""));
          i++;
        }
        elements.push(
          <blockquote
            key={`block-${blockKey++}`}
            className="my-3 border-l-2 border-emerald-500/60 bg-zinc-900/50 py-1.5 pl-3 pr-2 text-sm text-zinc-300"
          >
            {renderInline(quoteLines.join(" "))}
          </blockquote>
        );
        continue;
      }

      if (
        trimmed.includes("|") &&
        i + 1 < lines.length &&
        isTableSeparatorLine(lines[i + 1])
      ) {
        const headers = splitTableRow(line);
        i += 2;
        const rows: string[][] = [];
        while (i < lines.length && lines[i].trim().includes("|") && lines[i].trim().length > 0) {
          rows.push(splitTableRow(lines[i]));
          i++;
        }
        elements.push(
          <div
            key={`block-${blockKey++}`}
            className="my-3 overflow-x-auto rounded-lg border border-zinc-800"
          >
            <table className="w-full border-collapse text-left text-xs">
              <thead className="bg-zinc-900/90 text-zinc-300">
                <tr>
                  {headers.map((header, idx) => (
                    <th key={idx} className="border-b border-zinc-800 px-3 py-2 font-medium">
                      {renderInline(header)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-800/70 text-zinc-300">
                {rows.map((row, rowIdx) => (
                  <tr key={rowIdx} className="bg-zinc-950/60">
                    {headers.map((_, colIdx) => (
                      <td key={colIdx} className="px-3 py-2 align-top">
                        {renderInline(row[colIdx] ?? "")}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
        continue;
      }

      if (/^\s*[-*]\s+/.test(line)) {
        const items: string[] = [];
        while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
          items.push(lines[i].replace(/^\s*[-*]\s+/, ""));
          i++;
        }
        elements.push(
          <ul
            key={`block-${blockKey++}`}
            className="my-2.5 list-disc space-y-1.5 pl-5 text-sm leading-6 text-zinc-300"
          >
            {items.map((item, idx) => (
              <li key={idx}>{renderInline(item)}</li>
            ))}
          </ul>
        );
        continue;
      }

      if (/^\s*\d+\.\s+/.test(line)) {
        const items: string[] = [];
        while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
          items.push(lines[i].replace(/^\s*\d+\.\s+/, ""));
          i++;
        }
        elements.push(
          <ol
            key={`block-${blockKey++}`}
            className="my-2.5 list-decimal space-y-1.5 pl-5 text-sm leading-6 text-zinc-300"
          >
            {items.map((item, idx) => (
              <li key={idx}>{renderInline(item)}</li>
            ))}
          </ol>
        );
        continue;
      }

      const paragraphLines: string[] = [];
      while (
        i < lines.length &&
        lines[i].trim().length > 0 &&
        !lines[i].trim().startsWith("```") &&
        !/^(#{1,4})\s+/.test(lines[i]) &&
        !lines[i].trim().startsWith(">") &&
        !/^\s*[-*]\s+/.test(lines[i]) &&
        !/^\s*\d+\.\s+/.test(lines[i]) &&
        !/^(?:---|\*\*\*|___)\s*$/.test(lines[i].trim())
      ) {
        paragraphLines.push(lines[i].trim());
        i++;
      }

      if (paragraphLines.length > 0) {
        elements.push(
          <p
            key={`block-${blockKey++}`}
            className="my-2.5 text-sm leading-6 text-zinc-300"
          >
            {renderInline(paragraphLines.join(" "))}
          </p>
        );
      }
    }

    return elements;
  }, [markdown]);

  if (blocks.length === 0) {
    return (
      <p className="text-sm italic text-zinc-500">
        Nothing to preview yet. Start writing markdown in the editor pane.
      </p>
    );
  }

  return <div className="space-y-1">{blocks}</div>;
}

/**
 * Split-pane Markdown editor and live preview for `SKILL.md` (with live Zod spec validation) and `AGENTS.md`.
 * Supports `Cmd/Ctrl+S` saving, enable/disable toggling, and two-step skill deletion.
 */
export function SkillEditor({
  mode,
  skill,
  agentsMd,
  onSaveSkill,
  onDeleteSkill,
  onToggleSkill,
  onSaveAgentsMd,
}: SkillEditorProps) {
  const initialContent = useMemo(() => {
    if (mode === "agents") {
      return agentsMd;
    }
    return skill ? serializeSkill(skill) : "";
  }, [mode, skill, agentsMd]);

  const sessionKey =
    mode === "agents"
      ? `agents:${agentsMd.length}:${agentsMd}`
      : `skill:${skill?.id ?? "none"}:${skill?.updatedAt ?? ""}`;

  return (
    <SkillEditorSession
      key={sessionKey}
      mode={mode}
      skill={skill}
      initialContent={initialContent}
      onSaveSkill={onSaveSkill}
      onDeleteSkill={onDeleteSkill}
      onToggleSkill={onToggleSkill}
      onSaveAgentsMd={onSaveAgentsMd}
    />
  );
}

interface SkillEditorSessionProps {
  mode: "skill" | "agents";
  skill: EditableSkill | null;
  initialContent: string;
  onSaveSkill: (id: string, rawMarkdown: string, enabled: boolean) => Promise<void>;
  onDeleteSkill: (id: string) => Promise<void>;
  onToggleSkill: (id: string, enabled: boolean) => Promise<void>;
  onSaveAgentsMd: (agentsMd: string) => Promise<void>;
}

function SkillEditorSession({
  mode,
  skill,
  initialContent,
  onSaveSkill,
  onDeleteSkill,
  onToggleSkill,
  onSaveAgentsMd,
}: SkillEditorSessionProps) {
  const [draft, setDraft] = useState<string>(initialContent);
  const [isSaving, setIsSaving] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const [isToggling, setIsToggling] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const isDirty = draft !== initialContent;

  const validation = useMemo(() => {
    if (mode !== "skill" || !skill) {
      return null;
    }
    return safeParseSkillMd(draft);
  }, [mode, skill, draft]);

  const lineCount = useMemo(() => {
    if (draft.length === 0) {
      return 0;
    }
    return draft.split(/\r?\n/).length;
  }, [draft]);

  const previewMarkdown = useMemo(() => {
    if (mode === "agents") {
      return draft;
    }
    return extractMarkdownBody(draft);
  }, [mode, draft]);

  const canSave =
    !isSaving &&
    isDirty &&
    (mode === "agents" || (skill !== null && validation?.success === true));

  const handleSave = useCallback(async () => {
    if (!canSave) {
      return;
    }
    setActionError(null);
    setIsSaving(true);
    try {
      if (mode === "agents") {
        await onSaveAgentsMd(draft);
      } else if (skill) {
        await onSaveSkill(skill.id, draft, skill.enabled);
      }
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Failed to save changes");
    } finally {
      setIsSaving(false);
    }
  }, [canSave, draft, mode, onSaveAgentsMd, onSaveSkill, skill]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
        event.preventDefault();
        void handleSave();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [handleSave]);

  const handleToggle = async () => {
    if (!skill || isToggling) {
      return;
    }
    setActionError(null);
    setIsToggling(true);
    try {
      await onToggleSkill(skill.id, !skill.enabled);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Failed to toggle skill");
    } finally {
      setIsToggling(false);
    }
  };

  const handleDelete = async () => {
    if (!skill || isDeleting) {
      return;
    }
    setActionError(null);
    setIsDeleting(true);
    try {
      await onDeleteSkill(skill.id);
      setConfirmDelete(false);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Failed to delete skill");
    } finally {
      setIsDeleting(false);
    }
  };

  if (mode === "skill" && !skill) {
    return (
      <div className="flex h-full flex-col items-center justify-center bg-zinc-950 p-8 text-center">
        <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-xl border border-zinc-800 bg-zinc-900 text-zinc-400">
          <Sparkles className="h-5 w-5" />
        </div>
        <h2 className="text-sm font-medium text-zinc-200">No skill selected</h2>
        <p className="mt-1 max-w-sm text-xs leading-5 text-zinc-500">
          Choose a skill from the sidebar, open <code className="font-mono text-zinc-300">AGENTS.md</code>, or run{" "}
          <code className="font-mono text-emerald-400">/new &lt;name&gt;</code> in the command bar.
        </p>
      </div>
    );
  }

  const activeProfiles =
    mode === "skill"
      ? validation?.success
        ? validation.data.profiles
        : skill?.profiles ?? []
      : [];

  return (
    <div className="flex h-full min-h-0 flex-col bg-zinc-950">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800 bg-zinc-950/90 px-4 py-2.5">
        <div className="flex min-w-0 items-center gap-3">
          <div className="flex items-center gap-2 min-w-0">
            {mode === "agents" ? (
              <FileText className="h-4 w-4 shrink-0 text-cyan-400" />
            ) : (
              <Sparkles className="h-4 w-4 shrink-0 text-emerald-400" />
            )}
            <h1 className="truncate font-mono text-sm font-semibold text-zinc-100">
              {mode === "agents" ? "AGENTS.md" : skill?.name}
            </h1>
            <span className="hidden rounded border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-zinc-400 sm:inline-block">
              {mode === "agents" ? "always-on" : "SKILL.md"}
            </span>
          </div>

          {mode === "skill" && validation && (
            <div
              title={validation.success ? "Matches Agent Skills Spec" : validation.error}
              className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${
                validation.success
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                  : "border-rose-500/30 bg-rose-500/10 text-rose-400"
              }`}
            >
              {validation.success ? (
                <>
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  <span>Valid Spec</span>
                </>
              ) : (
                <>
                  <AlertCircle className="h-3.5 w-3.5" />
                  <span className="max-w-[200px] truncate">Spec Error</span>
                </>
              )}
            </div>
          )}

          {mode === "agents" && (
            <div
              className={`inline-flex items-center rounded-full border px-2.5 py-0.5 font-mono text-xs ${
                lineCount > 40
                  ? "border-amber-500/30 bg-amber-500/10 text-amber-300"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400"
              }`}
            >
              {lineCount} / 40 lines
            </div>
          )}
        </div>

        <div className="flex items-center gap-2">
          {mode === "skill" && skill && (
            <button
              type="button"
              role="switch"
              aria-checked={skill.enabled}
              disabled={isToggling}
              onClick={() => void handleToggle()}
              className={`inline-flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors ${
                skill.enabled
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
              } disabled:opacity-50`}
            >
              <span
                className={`h-2 w-2 rounded-full ${
                  skill.enabled ? "bg-emerald-400" : "bg-zinc-600"
                }`}
              />
              <span>{skill.enabled ? "Enabled" : "Disabled"}</span>
            </button>
          )}

          <button
            type="button"
            disabled={!canSave}
            onClick={() => void handleSave()}
            className={`inline-flex items-center gap-1.5 rounded-md border px-3 py-1.5 text-xs font-medium transition-colors ${
              canSave
                ? "border-emerald-500/40 bg-emerald-500 text-zinc-950 hover:bg-emerald-400"
                : "border-zinc-800 bg-zinc-900 text-zinc-500 cursor-not-allowed"
            }`}
          >
            {isSaving ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Save className="h-3.5 w-3.5" />
            )}
            <span>Save</span>
            {isDirty && (
              <span
                className={`ml-0.5 h-1.5 w-1.5 rounded-full ${
                  canSave ? "bg-zinc-950" : "bg-amber-400"
                }`}
                aria-label="Unsaved changes"
              />
            )}
          </button>

          {mode === "skill" && skill && (
            <div className="flex items-center gap-1">
              {confirmDelete ? (
                <>
                  <button
                    type="button"
                    disabled={isDeleting}
                    onClick={() => void handleDelete()}
                    className="inline-flex items-center gap-1.5 rounded-md border border-rose-500/50 bg-rose-600 px-2.5 py-1.5 text-xs font-medium text-white transition-colors hover:bg-rose-500 disabled:opacity-50"
                  >
                    {isDeleting ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Trash2 className="h-3.5 w-3.5" />
                    )}
                    <span>Confirm Delete</span>
                  </button>
                  <button
                    type="button"
                    disabled={isDeleting}
                    onClick={() => setConfirmDelete(false)}
                    aria-label="Cancel delete"
                    className="inline-flex items-center justify-center rounded-md border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-400 hover:text-zinc-200"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  onClick={() => setConfirmDelete(true)}
                  className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-400 transition-colors hover:border-rose-500/40 hover:text-rose-400"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>Delete</span>
                </button>
              )}
            </div>
          )}
        </div>
      </header>

      <div className="grid min-h-0 flex-1 grid-cols-1 divide-y divide-zinc-800 lg:grid-cols-2 lg:divide-x lg:divide-y-0">
        <section className="flex min-h-0 flex-col bg-zinc-950">
          <div className="flex items-center justify-between border-b border-zinc-800/80 bg-zinc-900/40 px-4 py-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
            <span className="inline-flex items-center gap-1.5">
              <Code2 className="h-3.5 w-3.5" />
              <span>Raw Markdown</span>
            </span>
            <span className="font-mono text-zinc-500">
              {isDirty ? "Unsaved · Cmd/Ctrl+S" : "Synced"}
            </span>
          </div>

          <textarea
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            spellCheck={false}
            aria-label={mode === "agents" ? "AGENTS.md editor" : `${skill?.name} SKILL.md editor`}
            className="min-h-[260px] flex-1 resize-none bg-zinc-950 p-4 font-mono text-[13px] leading-6 text-zinc-100 placeholder-zinc-600 focus:outline-none"
          />

          {mode === "skill" && validation && !validation.success && (
            <div className="flex items-start gap-2 border-t border-rose-500/30 bg-rose-950/30 px-4 py-2.5 text-xs text-rose-300">
              <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-400" />
              <div className="min-w-0 flex-1 font-mono leading-5">
                {validation.error}
              </div>
            </div>
          )}

          {actionError && (
            <div className="flex items-center justify-between gap-2 border-t border-rose-500/30 bg-rose-950/40 px-4 py-2 text-xs text-rose-300">
              <span className="truncate">{actionError}</span>
              <button
                type="button"
                onClick={() => setActionError(null)}
                className="text-rose-400 hover:text-rose-200"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          )}
        </section>

        <section className="flex min-h-0 flex-col bg-zinc-950/60">
          <div className="flex items-center justify-between border-b border-zinc-800/80 bg-zinc-900/40 px-4 py-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
            <span className="inline-flex items-center gap-1.5">
              <Eye className="h-3.5 w-3.5" />
              <span>Preview</span>
            </span>
            <span className="font-mono text-zinc-500">
              {mode === "agents" ? "System Identity" : "Agent Skills Spec"}
            </span>
          </div>

          {mode === "skill" && skill && (
            <div className="flex flex-wrap items-center gap-2 border-b border-zinc-800/80 bg-zinc-900/20 px-4 py-2.5">
              {activeProfiles.length > 0 ? (
                activeProfiles.map((profile) => (
                  <span
                    key={profile}
                    className="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-emerald-300"
                  >
                    {profile}
                  </span>
                ))
              ) : (
                <span className="font-mono text-[11px] text-zinc-500">
                  no profiles
                </span>
              )}

              {validation?.success && validation.data.license && (
                <span className="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
                  license: {validation.data.license}
                </span>
              )}

              {validation?.success && validation.data.disableModelInvocation && (
                <span className="rounded border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 font-mono text-[11px] text-amber-300">
                  disable-model-invocation
                </span>
              )}

              {skill.sourceUrl && isSafeHttpUrl(skill.sourceUrl) && (
                <a
                  href={skill.sourceUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="ml-auto inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-cyan-400 transition-colors hover:border-cyan-500/40 hover:text-cyan-300"
                >
                  <ExternalLink className="h-3 w-3" />
                  <span className="max-w-[200px] truncate">{skill.sourceUrl}</span>
                </a>
              )}
            </div>
          )}

          <div className="min-h-0 flex-1 overflow-y-auto p-5">
            {mode === "skill" && validation?.success && (
              <div className="mb-4 rounded-lg border border-zinc-800 bg-zinc-900/50 p-3">
                <div className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  Trigger Description
                </div>
                <p className="mt-1 text-xs leading-5 text-zinc-300">
                  {validation.data.description}
                </p>
              </div>
            )}
            <MarkdownPreview markdown={previewMarkdown} />
          </div>
        </section>
      </div>
    </div>
  );
}
