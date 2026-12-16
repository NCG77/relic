"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import {
  AlertCircle,
  ArrowUpRight,
  Brain,
  CheckCircle2,
  FileText,
  FolderGit2,
  Plus,
  RefreshCw,
  Sparkles,
  Upload,
  X,
} from "lucide-react";
import { CommandBar } from "@/components/CommandBar";
import { ImportModal } from "@/components/ImportModal";
import { EditableSkill, SkillEditor } from "@/components/SkillEditor";

interface BrainDTO {
  id: string;
  username: string;
  agentsMd: string;
  updatedAt: string;
}

interface SkillDTO extends EditableSkill {
  brainId: string;
  profilesJson: string;
}

interface SkillsApiResponse {
  brain: BrainDTO;
  skills: SkillDTO[];
}

interface ToastMessage {
  id: number;
  text: string;
  variant: "success" | "error";
}

function normalizeSkillSlug(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, "-")
    .replace(/-{2,}/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 64);
}

function buildScaffoldMarkdown(name: string): string {
  return [
    "---",
    `name: ${name}`,
    "description: Describe when and how the agent should trigger this skill.",
    "profiles:",
    "  - core",
    "---",
    "",
    `# ${name}`,
    "",
    "## Instructions",
    "",
    "- Add clear, actionable instructions here.",
    "",
  ].join("\n");
}

async function readErrorMessage(res: Response, fallback: string): Promise<string> {
  try {
    const body = (await res.json()) as { error?: string; message?: string };
    return body.error || body.message || fallback;
  } catch {
    return fallback;
  }
}

export default function DashboardPage() {
  const [brain, setBrain] = useState<BrainDTO | null>(null);
  const [skills, setSkills] = useState<SkillDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [mode, setMode] = useState<"skill" | "agents">("agents");
  const [selectedSkillId, setSelectedSkillId] = useState<string | null>(null);
  const [importOpen, setImportOpen] = useState(false);

  const [creatingInline, setCreatingInline] = useState(false);
  const [newSkillName, setNewSkillName] = useState("");
  const [isCreating, setIsCreating] = useState(false);
  const [togglingId, setTogglingId] = useState<string | null>(null);

  const [toast, setToast] = useState<ToastMessage | null>(null);
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const showToast = useCallback(
    (text: string, variant: "success" | "error" = "success") => {
      if (toastTimerRef.current) {
        clearTimeout(toastTimerRef.current);
      }
      const id = Date.now();
      setToast({ id, text, variant });
      toastTimerRef.current = setTimeout(() => {
        setToast((current) => (current?.id === id ? null : current));
      }, 3600);
    },
    []
  );

  useEffect(() => {
    return () => {
      if (toastTimerRef.current) {
        clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const loadBrainFromApi = useCallback(async (): Promise<SkillsApiResponse> => {
    const res = await fetch("/api/skills", { cache: "no-store" });
    if (!res.ok) {
      throw new Error(await readErrorMessage(res, `Failed to load brain (${res.status})`));
    }
    return (await res.json()) as SkillsApiResponse;
  }, []);

  const fetchBrainState = useCallback(
    async (selectFirstIfUnset = false) => {
      setLoadError(null);
      try {
        const data = await loadBrainFromApi();
        setBrain(data.brain);
        setSkills(data.skills);

        if (selectFirstIfUnset && data.skills.length > 0) {
          setSelectedSkillId((prev) => prev ?? data.skills[0].id);
          setMode("skill");
        }
        return data;
      } catch (err) {
        const message = err instanceof Error ? err.message : "Failed to load brain";
        setLoadError(message);
        return null;
      } finally {
        setLoading(false);
      }
    },
    [loadBrainFromApi]
  );

  useEffect(() => {
    let active = true;
    loadBrainFromApi()
      .then((data) => {
        if (!active) {
          return;
        }
        setLoadError(null);
        setBrain(data.brain);
        setSkills(data.skills);
        if (data.skills.length > 0) {
          setSelectedSkillId((prev) => prev ?? data.skills[0].id);
          setMode("skill");
        }
      })
      .catch((err) => {
        if (!active) {
          return;
        }
        const message = err instanceof Error ? err.message : "Failed to load brain";
        setLoadError(message);
      })
      .finally(() => {
        if (active) {
          setLoading(false);
        }
      });

    return () => {
      active = false;
    };
  }, [loadBrainFromApi]);

  const selectedSkill = useMemo(
    () => skills.find((s) => s.id === selectedSkillId) ?? null,
    [skills, selectedSkillId]
  );

  const handleSelectSkill = useCallback((skillId: string) => {
    if (skillId === "agents") {
      setMode("agents");
      return;
    }
    setSelectedSkillId(skillId);
    setMode("skill");
  }, []);

  const handleCreateSkill = useCallback(
    async (rawName: string) => {
      const name = normalizeSkillSlug(rawName);
      if (!name) {
        showToast("Provide a valid skill slug (letters, numbers, hyphens).", "error");
        return;
      }

      setIsCreating(true);
      try {
        const rawMarkdown = buildScaffoldMarkdown(name);
        const res = await fetch("/api/skills", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ rawMarkdown, enabled: true }),
        });

        if (!res.ok) {
          throw new Error(await readErrorMessage(res, "Failed to create skill"));
        }

        const data = (await res.json()) as { skill: SkillDTO };
        setSkills((prev) => [data.skill, ...prev]);
        setSelectedSkillId(data.skill.id);
        setMode("skill");
        setCreatingInline(false);
        setNewSkillName("");
        showToast(`Created skill "${data.skill.name}"`);
      } catch (err) {
        const message = err instanceof Error ? err.message : "Failed to create skill";
        showToast(message, "error");
      } finally {
        setIsCreating(false);
      }
    },
    [showToast]
  );

  const handleSaveSkill = useCallback(
    async (id: string, rawMarkdown: string, enabled: boolean) => {
      const res = await fetch(`/api/skills/${id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ rawMarkdown, enabled }),
      });

      if (!res.ok) {
        throw new Error(await readErrorMessage(res, "Failed to save skill"));
      }

      const data = (await res.json()) as { skill: SkillDTO };
      setSkills((prev) => prev.map((item) => (item.id === id ? data.skill : item)));
      showToast(`Saved "${data.skill.name}"`);
    },
    [showToast]
  );

  const handleDeleteSkill = useCallback(
    async (id: string) => {
      const target = skills.find((s) => s.id === id);
      const res = await fetch(`/api/skills/${id}`, { method: "DELETE" });

      if (!res.ok) {
        throw new Error(await readErrorMessage(res, "Failed to delete skill"));
      }

      const remaining = skills.filter((item) => item.id !== id);
      setSkills(remaining);

      if (selectedSkillId === id) {
        if (remaining.length > 0) {
          setSelectedSkillId(remaining[0].id);
          setMode("skill");
        } else {
          setSelectedSkillId(null);
          setMode("agents");
        }
      }

      showToast(`Deleted "${target?.name ?? "skill"}"`);
    },
    [selectedSkillId, showToast, skills]
  );

  const handleToggleSkill = useCallback(
    async (id: string, nextEnabled?: boolean) => {
      const target = skills.find((s) => s.id === id);
      if (!target) {
        return;
      }

      const desiredEnabled = nextEnabled ?? !target.enabled;
      setTogglingId(id);

      try {
        const res = await fetch(`/api/skills/${id}`, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ enabled: desiredEnabled }),
        });

        if (!res.ok) {
          throw new Error(await readErrorMessage(res, "Failed to toggle skill"));
        }

        const data = (await res.json()) as { skill: SkillDTO };
        setSkills((prev) => prev.map((item) => (item.id === id ? data.skill : item)));
        showToast(
          `${data.skill.name} ${data.skill.enabled ? "enabled" : "disabled"}`
        );
      } catch (err) {
        const message = err instanceof Error ? err.message : "Failed to toggle skill";
        showToast(message, "error");
        throw err;
      } finally {
        setTogglingId(null);
      }
    },
    [showToast, skills]
  );

  const handleSaveAgentsMd = useCallback(
    async (agentsMd: string) => {
      const res = await fetch("/api/skills", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ agentsMd }),
      });

      if (!res.ok) {
        throw new Error(await readErrorMessage(res, "Failed to save AGENTS.md"));
      }

      const data = (await res.json()) as { brain: BrainDTO };
      setBrain(data.brain);
      showToast("Saved AGENTS.md");
    },
    [showToast]
  );

  const handleImported = useCallback(async () => {
    const previousIds = new Set(skills.map((s) => s.id));
    const data = await fetchBrainState(false);
    if (data) {
      const newlyAdded = data.skills.find((s) => !previousIds.has(s.id));
      if (newlyAdded) {
        setSelectedSkillId(newlyAdded.id);
        setMode("skill");
      }
    }
    showToast("Skills imported into brain");
  }, [fetchBrainState, showToast, skills]);

  const username = brain?.username ?? "ncg77";
  const agentsLineCount = useMemo(() => {
    const content = brain?.agentsMd ?? "";
    return content.length === 0 ? 0 : content.split(/\r?\n/).length;
  }, [brain?.agentsMd]);

  const commandBarSkills = useMemo(
    () =>
      skills.map((skill) => ({
        id: skill.id,
        name: skill.name,
        description: skill.description,
        enabled: skill.enabled,
      })),
    [skills]
  );

  if (loading) {
    return (
      <div className="flex h-screen flex-col bg-zinc-950 text-zinc-100 font-sans">
        <div className="flex h-14 items-center justify-between border-b border-zinc-800 px-4">
          <div className="h-6 w-36 animate-pulse rounded bg-zinc-900" />
          <div className="h-8 w-80 animate-pulse rounded-md bg-zinc-900" />
          <div className="h-8 w-24 animate-pulse rounded-md bg-zinc-900" />
        </div>
        <div className="flex flex-1 min-h-0">
          <aside className="w-72 border-r border-zinc-800 p-4 space-y-3">
            <div className="h-12 animate-pulse rounded-lg bg-zinc-900" />
            <div className="h-4 w-20 animate-pulse rounded bg-zinc-900" />
            <div className="h-14 animate-pulse rounded-lg bg-zinc-900" />
            <div className="h-14 animate-pulse rounded-lg bg-zinc-900" />
            <div className="h-14 animate-pulse rounded-lg bg-zinc-900" />
          </aside>
          <main className="flex-1 p-6">
            <div className="h-full animate-pulse rounded-xl border border-zinc-800 bg-zinc-900/40" />
          </main>
        </div>
      </div>
    );
  }

  if (loadError && !brain) {
    return (
      <div className="flex min-h-screen flex-col items-center justify-center bg-zinc-950 p-6 text-zinc-100 font-sans">
        <div className="w-full max-w-md rounded-xl border border-zinc-800 bg-zinc-900/60 p-6 text-center">
          <AlertCircle className="mx-auto mb-3 h-8 w-8 text-rose-400" />
          <h1 className="text-base font-semibold text-zinc-100">
            Could not load Relic brain
          </h1>
          <p className="mt-1.5 text-xs leading-5 text-zinc-400">{loadError}</p>
          <div className="mt-5 flex items-center justify-center gap-3">
            <button
              type="button"
              onClick={() => {
                setLoading(true);
                void fetchBrainState(true);
              }}
              className="inline-flex items-center gap-1.5 rounded-md bg-emerald-500 px-3.5 py-2 text-xs font-medium text-zinc-950 hover:bg-emerald-400"
            >
              <RefreshCw className="h-3.5 w-3.5" />
              <span>Retry</span>
            </button>
            <Link
              href="/"
              className="rounded-md border border-zinc-800 bg-zinc-900 px-3.5 py-2 text-xs font-medium text-zinc-300 hover:text-zinc-100"
            >
              Back Home
            </Link>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-zinc-950 text-zinc-100 font-sans">
      <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-zinc-800 bg-zinc-950 px-4">
        <div className="flex items-center gap-3">
          <Link
            href="/"
            className="inline-flex items-center gap-2 rounded-md px-1.5 py-1 text-sm font-semibold tracking-tight text-zinc-100 transition-colors hover:bg-zinc-900"
          >
            <span className="flex h-6 w-6 items-center justify-center rounded-md border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              <Brain className="h-3.5 w-3.5" />
            </span>
            <span>Relic</span>
          </Link>

          <span className="text-zinc-700">/</span>

          <Link
            href={`/u/${username}`}
            className="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900/70 px-2.5 py-1 font-mono text-xs text-zinc-300 transition-colors hover:border-zinc-700 hover:text-emerald-300"
          >
            <span>/u/{username}</span>
            <ArrowUpRight className="h-3 w-3 text-zinc-500" />
          </Link>
        </div>

        <div className="flex-1 max-w-xl">
          <CommandBar
            skills={commandBarSkills}
            username={username}
            onSelectSkill={handleSelectSkill}
            onCreateSkill={handleCreateSkill}
            onToggleSkill={(skillId) => handleToggleSkill(skillId)}
            onOpenImport={() => setImportOpen(true)}
            onToast={(message) => showToast(message)}
          />
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setImportOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-700 hover:bg-zinc-800"
          >
            <Upload className="h-3.5 w-3.5 text-cyan-400" />
            <span>Import</span>
          </button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1 flex-col md:flex-row">
        <aside className="flex w-full shrink-0 flex-col border-b border-zinc-800 bg-zinc-950 md:w-72 md:border-r md:border-b-0">
          <div className="border-b border-zinc-800/80 p-3">
            <button
              type="button"
              onClick={() => setMode("agents")}
              className={`flex w-full items-start justify-between gap-2 rounded-lg border px-3 py-2.5 text-left transition-colors ${
                mode === "agents"
                  ? "border-cyan-500/40 bg-cyan-500/10 text-zinc-100"
                  : "border-zinc-800/80 bg-zinc-900/40 text-zinc-300 hover:border-zinc-700 hover:bg-zinc-900/80"
              }`}
            >
              <div className="flex min-w-0 items-start gap-2.5">
                <FileText
                  className={`mt-0.5 h-4 w-4 shrink-0 ${
                    mode === "agents" ? "text-cyan-400" : "text-zinc-500"
                  }`}
                />
                <div className="min-w-0">
                  <div className="font-mono text-xs font-semibold">AGENTS.md</div>
                  <div className="mt-0.5 text-[11px] text-zinc-500">
                    Always-on identity
                  </div>
                </div>
              </div>
              <span className="shrink-0 rounded bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400 border border-zinc-800">
                {agentsLineCount}L
              </span>
            </button>
          </div>

          <div className="flex items-center justify-between px-3.5 pt-3 pb-2">
            <div className="flex items-center gap-2">
              <span className="font-mono text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                Skills
              </span>
              <span className="rounded-full border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                {skills.length}
              </span>
            </div>
            <button
              type="button"
              onClick={() => {
                setCreatingInline((prev) => !prev);
                setNewSkillName("");
              }}
              className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition-colors hover:border-emerald-500/40 hover:text-emerald-300"
            >
              <Plus className="h-3 w-3" />
              <span>New</span>
            </button>
          </div>

          {creatingInline && (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                void handleCreateSkill(newSkillName);
              }}
              className="mx-3 mb-2 rounded-lg border border-emerald-500/30 bg-zinc-900/80 p-2"
            >
              <input
                type="text"
                autoFocus
                value={newSkillName}
                onChange={(event) => setNewSkillName(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Escape") {
                    setCreatingInline(false);
                    setNewSkillName("");
                  }
                }}
                disabled={isCreating}
                placeholder="skill-slug (e.g. code-review)"
                className="w-full rounded border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder-zinc-600 focus:border-emerald-500/50 focus:outline-none"
              />
              <div className="mt-2 flex items-center justify-end gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    setCreatingInline(false);
                    setNewSkillName("");
                  }}
                  className="rounded px-2 py-1 text-[11px] text-zinc-400 hover:text-zinc-200"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={isCreating || newSkillName.trim().length === 0}
                  className="rounded bg-emerald-500 px-2.5 py-1 text-[11px] font-medium text-zinc-950 hover:bg-emerald-400 disabled:opacity-50"
                >
                  {isCreating ? "Creating..." : "Create"}
                </button>
              </div>
            </form>
          )}

          <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-3 space-y-1.5">
            {skills.length === 0 ? (
              <div className="rounded-lg border border-dashed border-zinc-800 p-4 text-center">
                <FolderGit2 className="mx-auto mb-2 h-5 w-5 text-zinc-600" />
                <p className="text-xs text-zinc-400">No skills yet</p>
                <p className="mt-1 text-[11px] text-zinc-600">
                  Create one with <code className="font-mono text-zinc-400">+ New</code> or{" "}
                  <code className="font-mono text-emerald-400">/import</code>.
                </p>
              </div>
            ) : (
              skills.map((skill) => {
                const isSelected = mode === "skill" && selectedSkillId === skill.id;
                const isRowToggling = togglingId === skill.id;

                return (
                  <div
                    key={skill.id}
                    role="button"
                    tabIndex={0}
                    onClick={() => handleSelectSkill(skill.id)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        handleSelectSkill(skill.id);
                      }
                    }}
                    className={`group flex cursor-pointer items-start justify-between gap-2 rounded-lg border px-3 py-2.5 transition-colors ${
                      isSelected
                        ? "border-emerald-500/40 bg-emerald-500/10"
                        : "border-zinc-800/70 bg-zinc-900/30 hover:border-zinc-700 hover:bg-zinc-900/70"
                    }`}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <Sparkles
                          className={`h-3.5 w-3.5 shrink-0 ${
                            skill.enabled
                              ? isSelected
                                ? "text-emerald-400"
                                : "text-emerald-500/70"
                              : "text-zinc-600"
                          }`}
                        />
                        <span
                          className={`truncate font-mono text-xs font-medium ${
                            skill.enabled ? "text-zinc-100" : "text-zinc-500"
                          }`}
                        >
                          {skill.name}
                        </span>
                      </div>

                      <p className="mt-1 line-clamp-1 text-[11px] text-zinc-500">
                        {skill.description}
                      </p>

                      {skill.profiles.length > 0 && (
                        <div className="mt-1.5 flex flex-wrap gap-1">
                          {skill.profiles.slice(0, 3).map((profile) => (
                            <span
                              key={profile}
                              className="rounded border border-zinc-800 bg-zinc-950 px-1.5 py-0.2 font-mono text-[10px] text-zinc-400"
                            >
                              {profile}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>

                    <button
                      type="button"
                      role="switch"
                      aria-checked={skill.enabled}
                      aria-label={`Toggle ${skill.name}`}
                      disabled={isRowToggling}
                      onClick={(event) => {
                        event.stopPropagation();
                        void handleToggleSkill(skill.id, !skill.enabled);
                      }}
                      className={`mt-0.5 relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors ${
                        skill.enabled
                          ? "border-emerald-500/50 bg-emerald-500/20"
                          : "border-zinc-700 bg-zinc-900"
                      } disabled:opacity-50`}
                    >
                      <span
                        className={`inline-block h-3.5 w-3.5 transform rounded-full transition-transform ${
                          skill.enabled
                            ? "translate-x-4 bg-emerald-400"
                            : "translate-x-0.5 bg-zinc-500"
                        }`}
                      />
                    </button>
                  </div>
                );
              })
            )}
          </div>
        </aside>

        <main className="min-h-0 min-w-0 flex-1">
          <SkillEditor
            mode={mode}
            skill={selectedSkill}
            agentsMd={brain?.agentsMd ?? ""}
            onSaveSkill={handleSaveSkill}
            onDeleteSkill={handleDeleteSkill}
            onToggleSkill={(id, enabled) => handleToggleSkill(id, enabled)}
            onSaveAgentsMd={handleSaveAgentsMd}
          />
        </main>
      </div>

      <ImportModal
        open={importOpen}
        onClose={() => setImportOpen(false)}
        onImported={handleImported}
      />

      {toast && (
        <div
          role="status"
          className={`fixed right-4 bottom-4 z-50 flex items-center gap-2.5 rounded-lg border px-3.5 py-2.5 text-xs font-medium shadow-xl backdrop-blur ${
            toast.variant === "error"
              ? "border-rose-500/40 bg-rose-950/90 text-rose-200"
              : "border-emerald-500/30 bg-zinc-900/95 text-zinc-100"
          }`}
        >
          {toast.variant === "error" ? (
            <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
          ) : (
            <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
          )}
          <span>{toast.text}</span>
          <button
            type="button"
            onClick={() => setToast(null)}
            aria-label="Dismiss notification"
            className="ml-1 text-zinc-400 hover:text-zinc-200"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}
    </div>
  );
}
