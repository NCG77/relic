"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Download,
  GitBranch,
  Loader2,
  X,
} from "lucide-react";

/** Props for {@link ImportModal}. */
export interface ImportModalProps {
  open: boolean;
  onClose: () => void;
  onImported: () => void | Promise<void>;
}

interface DiscoveredSkill {
  name: string;
  description?: string;
  profiles?: string[];
  valid: boolean;
  error?: string;
  alreadyExists?: boolean;
  sourceUrl?: string;
}

interface ImportApiResponse {
  skills?: DiscoveredSkill[];
  error?: string;
  message?: string;
}

/**
 * Modal dialog for discovering, validating, selecting, and importing `SKILL.md` files from GitHub via `/api/import`.
 */
export function ImportModal({ open, onClose, onImported }: ImportModalProps) {
  if (!open) {
    return null;
  }

  return <ImportModalContent onClose={onClose} onImported={onImported} />;
}

function ImportModalContent({
  onClose,
  onImported,
}: Omit<ImportModalProps, "open">) {
  const [url, setUrl] = useState("");
  const [discoveredUrl, setDiscoveredUrl] = useState("");
  const [discovered, setDiscovered] = useState<DiscoveredSkill[] | null>(null);
  const [selectedNames, setSelectedNames] = useState<Set<string>>(new Set());
  const [isDiscovering, setIsDiscovering] = useState(false);
  const [isImporting, setIsImporting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  const validSkills = useMemo(
    () => (discovered ?? []).filter((skill) => skill.valid),
    [discovered]
  );

  const allValidSelected = useMemo(
    () =>
      validSkills.length > 0 &&
      validSkills.every((skill) => selectedNames.has(skill.name)),
    [validSkills, selectedNames]
  );

  const handleDiscover = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      const targetUrl = url.trim();
      if (!targetUrl) {
        setError("Enter a GitHub repository (owner/repo) or SKILL.md URL.");
        return;
      }

      setIsDiscovering(true);
      setError(null);

      try {
        const res = await fetch("/api/import", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ url: targetUrl }),
        });

        const data = (await res.json().catch(() => ({}))) as ImportApiResponse;
        if (!res.ok) {
          setError(data.error ?? data.message ?? "Failed to discover skills.");
          setDiscovered(null);
          setSelectedNames(new Set());
          return;
        }

        const skills = Array.isArray(data.skills) ? data.skills : [];
        setDiscoveredUrl(targetUrl);
        setDiscovered(skills);
        setSelectedNames(
          new Set(skills.filter((s) => s.valid).map((s) => s.name))
        );
      } catch (err) {
        const message =
          err instanceof Error ? err.message : "Network error discovering skills.";
        setError(message);
        setDiscovered(null);
        setSelectedNames(new Set());
      } finally {
        setIsDiscovering(false);
      }
    },
    [url]
  );

  const handleToggleSkill = useCallback((name: string) => {
    setSelectedNames((prev) => {
      const next = new Set(prev);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });
  }, []);

  const handleToggleAll = useCallback(() => {
    if (allValidSelected) {
      setSelectedNames(new Set());
    } else {
      setSelectedNames(new Set(validSkills.map((s) => s.name)));
    }
  }, [allValidSelected, validSkills]);

  const handleImportSelected = useCallback(async () => {
    if (selectedNames.size === 0 || isImporting) return;

    setIsImporting(true);
    setError(null);

    try {
      const res = await fetch("/api/import?commit=true", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          url: discoveredUrl || url.trim(),
          selectedNames: Array.from(selectedNames),
        }),
      });

      const data = (await res.json().catch(() => ({}))) as ImportApiResponse;
      if (!res.ok) {
        setError(data.error ?? data.message ?? "Failed to import selected skills.");
        return;
      }

      await onImported();
      onClose();
    } catch (err) {
      const message =
        err instanceof Error ? err.message : "Network error importing skills.";
      setError(message);
    } finally {
      setIsImporting(false);
    }
  }, [selectedNames, isImporting, discoveredUrl, url, onImported, onClose]);

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Import Skills"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      onClick={onClose}
    >
      <div
        className="flex max-h-[85vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-950 text-zinc-100 shadow-2xl shadow-black/70"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-zinc-800/90 px-5 py-4">
          <div className="flex items-center gap-2.5">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg border border-zinc-800 bg-zinc-900 text-emerald-400">
              <GitBranch className="h-4 w-4" />
            </span>
            <div>
              <h2 className="text-sm font-semibold text-zinc-100">
                Import Skills
              </h2>
              <p className="text-xs text-zinc-400">
                Fetch validated SKILL.md definitions from GitHub or a direct URL
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close import modal"
            className="rounded-lg p-1.5 text-zinc-400 transition-colors hover:bg-zinc-900 hover:text-zinc-200 focus:outline-none focus:ring-2 focus:ring-zinc-700"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form
          onSubmit={handleDiscover}
          className="border-b border-zinc-800/80 bg-zinc-900/40 px-5 py-4"
        >
          <label
            htmlFor="import-skill-url"
            className="mb-2 block text-xs font-medium text-zinc-300"
          >
            GitHub Repository or SKILL.md URL
          </label>
          <div className="flex flex-col gap-2.5 sm:flex-row">
            <input
              id="import-skill-url"
              type="text"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://github.com/cursor/plugins/blob/main/pstack/skills/no-comments/SKILL.md"
              disabled={isDiscovering || isImporting}
              autoFocus
              className="flex-1 rounded-xl border border-zinc-800 bg-zinc-950 px-3.5 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-emerald-500/60 focus:outline-none focus:ring-2 focus:ring-emerald-500/20 disabled:opacity-60"
            />
            <button
              type="submit"
              disabled={isDiscovering || isImporting || url.trim().length === 0}
              className="inline-flex shrink-0 items-center justify-center gap-2 rounded-xl border border-emerald-500/30 bg-emerald-500/15 px-4 py-2 text-sm font-medium text-emerald-300 transition-colors hover:bg-emerald-500/25 focus:outline-none focus:ring-2 focus:ring-emerald-500/40 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {isDiscovering ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Discovering...
                </>
              ) : (
                "Discover Skills"
              )}
            </button>
          </div>
          <p className="mt-2 text-[11px] text-zinc-500">
            Supports <code className="font-mono text-zinc-400">owner/repo</code>,{" "}
            <code className="font-mono text-zinc-400">
              https://github.com/owner/repo
            </code>
            , or a direct{" "}
            <code className="font-mono text-zinc-400">SKILL.md</code> link.
          </p>
        </form>

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {error && (
            <div
              role="alert"
              className="mb-4 flex items-start gap-2.5 rounded-xl border border-red-500/30 bg-red-500/10 px-3.5 py-3 text-xs text-red-300"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-red-400" />
              <span>{error}</span>
            </div>
          )}

          {isDiscovering && (
            <div className="flex flex-col items-center justify-center gap-2.5 py-12 text-xs text-zinc-400">
              <Loader2 className="h-6 w-6 animate-spin text-emerald-400" />
              <span>Scanning repository for SKILL.md files...</span>
            </div>
          )}

          {!isDiscovering && discovered === null && !error && (
            <div className="rounded-xl border border-dashed border-zinc-800 bg-zinc-900/20 px-4 py-10 text-center text-xs text-zinc-500">
              Enter a GitHub repository or direct SKILL.md URL above and click{" "}
              <span className="font-medium text-zinc-300">Discover Skills</span>{" "}
              to preview and validate skills before importing.
            </div>
          )}

          {!isDiscovering && discovered !== null && discovered.length === 0 && (
            <div className="rounded-xl border border-zinc-800 bg-zinc-900/30 px-4 py-10 text-center text-xs text-zinc-400">
              No <code className="font-mono text-zinc-300">SKILL.md</code> files
              were found at that location.
            </div>
          )}

          {!isDiscovering && discovered !== null && discovered.length > 0 && (
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-zinc-400">
                  Discovered {discovered.length}{" "}
                  {discovered.length === 1 ? "skill" : "skills"} (
                  {validSkills.length} valid)
                </span>
                <button
                  type="button"
                  onClick={handleToggleAll}
                  disabled={validSkills.length === 0 || isImporting}
                  className="text-xs font-medium text-emerald-400 transition-colors hover:text-emerald-300 disabled:cursor-not-allowed disabled:opacity-40"
                >
                  {allValidSelected ? "Deselect All" : "Select All"}
                </button>
              </div>

              <ul className="space-y-2">
                {discovered.map((skill, idx) => {
                  const isChecked = skill.valid && selectedNames.has(skill.name);
                  const rowKey = `${skill.name || "invalid"}-${idx}`;
                  return (
                    <li
                      key={rowKey}
                      className={`rounded-xl border p-3.5 transition-colors ${
                        skill.valid
                          ? isChecked
                            ? "border-emerald-500/30 bg-emerald-500/5"
                            : "border-zinc-800 bg-zinc-900/40"
                          : "border-red-500/20 bg-zinc-900/30 opacity-75"
                      }`}
                    >
                      <label
                        className={`flex items-start gap-3 ${
                          skill.valid ? "cursor-pointer" : "cursor-not-allowed"
                        }`}
                      >
                        <input
                          type="checkbox"
                          checked={isChecked}
                          disabled={!skill.valid || isImporting}
                          onChange={() => handleToggleSkill(skill.name)}
                          className="mt-1 h-4 w-4 shrink-0 rounded border-zinc-700 bg-zinc-900 text-emerald-500 focus:ring-emerald-500/40 disabled:cursor-not-allowed disabled:opacity-40"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-mono text-xs font-semibold text-zinc-100">
                              {skill.name || "(unnamed)"}
                            </span>

                            {skill.valid ? (
                              <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300">
                                <CheckCircle2 className="h-3 w-3" />
                                Valid
                              </span>
                            ) : (
                              <span className="inline-flex items-center gap-1 rounded-full border border-red-500/30 bg-red-500/15 px-2 py-0.5 text-[10px] font-medium text-red-300">
                                <AlertCircle className="h-3 w-3" />
                                Invalid{skill.error ? `: ${skill.error}` : ""}
                              </span>
                            )}

                            {skill.alreadyExists && (
                              <span className="rounded-full border border-amber-500/30 bg-amber-500/15 px-2 py-0.5 text-[10px] font-medium text-amber-300">
                                Already in brain
                              </span>
                            )}
                          </div>

                          {skill.description && (
                            <p className="mt-1 text-xs leading-relaxed text-zinc-400">
                              {skill.description}
                            </p>
                          )}

                          {skill.profiles && skill.profiles.length > 0 && (
                            <div className="mt-2 flex flex-wrap gap-1.5">
                              {skill.profiles.map((profile) => (
                                <span
                                  key={profile}
                                  className="rounded-md border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400"
                                >
                                  {profile}
                                </span>
                              ))}
                            </div>
                          )}
                        </div>
                      </label>
                    </li>
                  );
                })}
              </ul>
            </div>
          )}
        </div>

        <div className="flex items-center justify-end gap-2.5 border-t border-zinc-800/90 bg-zinc-900/40 px-5 py-3.5">
          <button
            type="button"
            onClick={onClose}
            className="rounded-xl border border-zinc-800 bg-zinc-900 px-4 py-2 text-xs font-medium text-zinc-300 transition-colors hover:bg-zinc-800 focus:outline-none focus:ring-2 focus:ring-zinc-700"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={() => void handleImportSelected()}
            disabled={selectedNames.size === 0 || isImporting || isDiscovering}
            className="inline-flex items-center gap-2 rounded-xl bg-emerald-500 px-4 py-2 text-xs font-semibold text-zinc-950 transition-colors hover:bg-emerald-400 focus:outline-none focus:ring-2 focus:ring-emerald-400/50 disabled:cursor-not-allowed disabled:opacity-40"
          >
            {isImporting ? (
              <>
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                Importing...
              </>
            ) : (
              <>
                <Download className="h-3.5 w-3.5" />
                Import Selected ({selectedNames.size})
              </>
            )}
          </button>
        </div>
      </div>
    </div>
  );
}
