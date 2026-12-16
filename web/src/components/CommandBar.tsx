"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Command } from "cmdk";
import {
  Check,
  Copy,
  Download,
  FilePlus2,
  Pencil,
  Search,
  Sparkles,
  Terminal,
  ToggleLeft,
  ToggleRight,
} from "lucide-react";
import { SKILL_NAME_REGEX } from "@/lib/skill-parser";

/** Minimal skill metadata displayed and searched inside {@link CommandBar}. */
export interface CommandBarSkillItem {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
}

/** Props for {@link CommandBar}. */
export interface CommandBarProps {
  skills: CommandBarSkillItem[];
  username?: string;
  onSelectSkill: (skillId: string) => void;
  onCreateSkill: (name: string) => void | Promise<void>;
  onToggleSkill: (skillId: string) => void | Promise<void>;
  onOpenImport: () => void;
  onToast?: (message: string) => void;
}

type CommandId = "skills" | "new" | "edit" | "toggle" | "import" | "export";

interface SlashCommandDef {
  id: CommandId;
  command: `/${CommandId}`;
  syntax: string;
  description: string;
  keywords: string[];
}

const SLASH_COMMANDS: SlashCommandDef[] = [
  {
    id: "skills",
    command: "/skills",
    syntax: "/skills [query]",
    description: "Filter and jump to any skill in your brain",
    keywords: ["skills", "search", "find", "jump", "list"],
  },
  {
    id: "new",
    command: "/new",
    syntax: "/new <name>",
    description: "Create and open a new skill scaffold",
    keywords: ["new", "create", "add", "scaffold"],
  },
  {
    id: "edit",
    command: "/edit",
    syntax: "/edit <name>",
    description: "Open a target skill in the editor",
    keywords: ["edit", "open", "modify", "update"],
  },
  {
    id: "toggle",
    command: "/toggle",
    syntax: "/toggle <name>",
    description: "Enable or disable a skill from the keyboard",
    keywords: ["toggle", "enable", "disable", "switch"],
  },
  {
    id: "import",
    command: "/import",
    syntax: "/import",
    description: "Import skills from a GitHub repo or SKILL.md URL",
    keywords: ["import", "github", "fetch", "discover"],
  },
  {
    id: "export",
    command: "/export",
    syntax: "/export",
    description: "Copy your public /full brain URL to clipboard",
    keywords: ["export", "copy", "url", "share", "full"],
  },
];

type ParsedMode =
  | { kind: "root" }
  | { kind: "plain"; query: string }
  | { kind: "command-prefix"; prefix: string }
  | { kind: "skills"; query: string }
  | { kind: "new"; name: string }
  | { kind: "edit"; query: string }
  | { kind: "toggle"; query: string }
  | { kind: "import" }
  | { kind: "export" };

function parseSearch(raw: string): ParsedMode {
  const trimmedStart = raw.trimStart();
  if (!trimmedStart) {
    return { kind: "root" };
  }

  if (!trimmedStart.startsWith("/")) {
    return { kind: "plain", query: trimmedStart.trim() };
  }

  const spaceMatch = /^\/([a-z]+)\s+(.*)$/i.exec(trimmedStart);
  if (spaceMatch) {
    const cmd = spaceMatch[1].toLowerCase();
    const arg = spaceMatch[2];
    if (cmd === "skills") return { kind: "skills", query: arg.trim() };
    if (cmd === "new") return { kind: "new", name: arg.trim() };
    if (cmd === "edit") return { kind: "edit", query: arg.trim() };
    if (cmd === "toggle") return { kind: "toggle", query: arg.trim() };
    if (cmd === "import") return { kind: "import" };
    if (cmd === "export") return { kind: "export" };
    return { kind: "command-prefix", prefix: cmd };
  }

  const bare = trimmedStart.slice(1).toLowerCase();
  if (bare === "import") return { kind: "import" };
  if (bare === "export") return { kind: "export" };

  return { kind: "command-prefix", prefix: bare };
}

function filterAndRankSkills(
  skills: CommandBarSkillItem[],
  query: string
): CommandBarSkillItem[] {
  const q = query.trim().toLowerCase();
  if (!q) return skills;

  const matches = skills.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.description.toLowerCase().includes(q)
  );

  return matches.sort((a, b) => {
    const aName = a.name.toLowerCase();
    const bName = b.name.toLowerCase();
    const aExact = aName === q ? 0 : aName.startsWith(q) ? 1 : aName.includes(q) ? 2 : 3;
    const bExact = bName === q ? 0 : bName.startsWith(q) ? 1 : bName.includes(q) ? 2 : 3;
    if (aExact !== bExact) return aExact - bExact;
    return aName.localeCompare(bName);
  });
}

function getCommandIcon(id: CommandId) {
  switch (id) {
    case "skills":
      return <Search className="h-4 w-4 text-zinc-400" />;
    case "new":
      return <FilePlus2 className="h-4 w-4 text-emerald-400" />;
    case "edit":
      return <Pencil className="h-4 w-4 text-sky-400" />;
    case "toggle":
      return <ToggleRight className="h-4 w-4 text-amber-400" />;
    case "import":
      return <Download className="h-4 w-4 text-violet-400" />;
    case "export":
      return <Copy className="h-4 w-4 text-emerald-400" />;
  }
}

/**
 * Keyboard-first slash-command palette supporting `/skills`, `/new`, `/edit`, `/toggle`, `/import`, and `/export`.
 * Opens with `/` (outside editable elements) or `Cmd/Ctrl+K`.
 */
export function CommandBar({
  skills,
  username,
  onSelectSkill,
  onCreateSkill,
  onToggleSkill,
  onOpenImport,
  onToast,
}: CommandBarProps) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [manualSelection, setManualSelection] = useState<{
    search: string;
    value: string;
  } | null>(null);
  const [localToast, setLocalToast] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const parsed = useMemo(() => parseSearch(search), [search]);

  const closePalette = useCallback(() => {
    setOpen(false);
    setSearch("");
    setManualSelection(null);
  }, []);

  const openPalette = useCallback((initialSearch = "") => {
    setSearch(initialSearch);
    setOpen(true);
  }, []);

  const notify = useCallback(
    (message: string) => {
      if (onToast) {
        onToast(message);
      } else {
        setLocalToast(message);
      }
    },
    [onToast]
  );

  useEffect(() => {
    if (!localToast) return;
    const timer = window.setTimeout(() => setLocalToast(null), 3000);
    return () => window.clearTimeout(timer);
  }, [localToast]);

  useEffect(() => {
    if (open) {
      const raf = window.requestAnimationFrame(() => {
        inputRef.current?.focus();
      });
      return () => window.cancelAnimationFrame(raf);
    }
  }, [open]);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setOpen((prev) => {
          const next = !prev;
          if (!next) {
            setSearch("");
            setManualSelection(null);
          }
          return next;
        });
        return;
      }

      if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const active = document.activeElement;
        const tag = active?.tagName;
        const isEditable =
          tag === "INPUT" ||
          tag === "TEXTAREA" ||
          tag === "SELECT" ||
          (active instanceof HTMLElement && active.isContentEditable);

        if (!isEditable) {
          e.preventDefault();
          openPalette("");
        }
        return;
      }

      if (e.key === "Escape" && open) {
        e.preventDefault();
        closePalette();
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, openPalette, closePalette]);

  const handleExport = useCallback(async () => {
    const resolvedUsername = username ?? "ncg77";
    const fullUrl = `${window.location.origin}/u/${resolvedUsername}/full`;
    try {
      await navigator.clipboard.writeText(fullUrl);
      notify(`Copied ${fullUrl} to clipboard`);
    } catch {
      notify(`Brain URL: ${fullUrl}`);
    }
    closePalette();
  }, [username, notify, closePalette]);

  const handleCreate = useCallback(
    async (name: string) => {
      if (!SKILL_NAME_REGEX.test(name) || name.length > 64) {
        return;
      }
      closePalette();
      await onCreateSkill(name);
    },
    [onCreateSkill, closePalette]
  );

  const handleSelectCommand = useCallback(
    (cmdId: CommandId) => {
      switch (cmdId) {
        case "skills":
          setSearch("/skills ");
          inputRef.current?.focus();
          break;
        case "new":
          setSearch("/new ");
          inputRef.current?.focus();
          break;
        case "edit":
          setSearch("/edit ");
          inputRef.current?.focus();
          break;
        case "toggle":
          setSearch("/toggle ");
          inputRef.current?.focus();
          break;
        case "import":
          closePalette();
          onOpenImport();
          break;
        case "export":
          void handleExport();
          break;
      }
    },
    [closePalette, onOpenImport, handleExport]
  );

  const matchingCommands = useMemo(() => {
    if (parsed.kind === "root") return SLASH_COMMANDS;
    if (parsed.kind === "command-prefix") {
      const p = parsed.prefix;
      if (!p) return SLASH_COMMANDS;
      return SLASH_COMMANDS.filter(
        (cmd) =>
          cmd.id.startsWith(p) ||
          cmd.id.includes(p) ||
          cmd.description.toLowerCase().includes(p)
      );
    }
    if (parsed.kind === "plain") {
      const q = parsed.query.toLowerCase();
      return SLASH_COMMANDS.filter(
        (cmd) =>
          cmd.id.includes(q) ||
          cmd.description.toLowerCase().includes(q) ||
          cmd.keywords.some((kw) => kw.includes(q))
      );
    }
    if (parsed.kind === "import") {
      return SLASH_COMMANDS.filter((c) => c.id === "import");
    }
    if (parsed.kind === "export") {
      return SLASH_COMMANDS.filter((c) => c.id === "export");
    }
    return [];
  }, [parsed]);

  const matchingSkills = useMemo(() => {
    if (parsed.kind === "root") return skills;
    if (
      parsed.kind === "plain" ||
      parsed.kind === "skills" ||
      parsed.kind === "edit" ||
      parsed.kind === "toggle"
    ) {
      return filterAndRankSkills(skills, parsed.query);
    }
    return [];
  }, [parsed, skills]);

  const newSkillValidation = useMemo(() => {
    if (parsed.kind !== "new") return null;
    const name = parsed.name;
    if (!name) {
      return { status: "empty" as const, name: "" };
    }
    if (name.length > 64) {
      return {
        status: "invalid" as const,
        name,
        message: "Skill name must be at most 64 characters.",
      };
    }
    if (!SKILL_NAME_REGEX.test(name)) {
      return {
        status: "invalid" as const,
        name,
        message:
          'Use lowercase letters, numbers, and single hyphens only (e.g. "my-skill").',
      };
    }
    return { status: "valid" as const, name };
  }, [parsed]);

  const firstSelectableValue = useMemo(() => {
    if (parsed.kind === "new") {
      return newSkillValidation?.status === "valid"
        ? `create-${newSkillValidation.name}`
        : "";
    }
    if (
      parsed.kind === "skills" ||
      parsed.kind === "edit" ||
      parsed.kind === "toggle"
    ) {
      const firstSkill = matchingSkills[0];
      return firstSkill ? `${parsed.kind}-skill-${firstSkill.id}` : "";
    }
    if (matchingCommands.length > 0) {
      return `cmd-${matchingCommands[0].id}`;
    }
    if (matchingSkills.length > 0) {
      return `jump-skill-${matchingSkills[0].id}`;
    }
    return "";
  }, [parsed.kind, newSkillValidation, matchingSkills, matchingCommands]);

  const selectedValue =
    manualSelection && manualSelection.search === search
      ? manualSelection.value
      : firstSelectableValue;

  const handleValueChange = useCallback(
    (value: string) => {
      setManualSelection({ search, value });
    },
    [search]
  );

  const showCommandsGroup = matchingCommands.length > 0;
  const showSkillsJumpGroup =
    (parsed.kind === "root" ||
      parsed.kind === "plain" ||
      parsed.kind === "skills") &&
    matchingSkills.length > 0;
  const showEditGroup = parsed.kind === "edit" && matchingSkills.length > 0;
  const showToggleGroup = parsed.kind === "toggle" && matchingSkills.length > 0;

  return (
    <>
      <button
        type="button"
        onClick={() => openPalette("")}
        aria-label="Open command bar"
        className="group flex w-full items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-zinc-900/80 px-3.5 py-2.5 text-left text-sm text-zinc-400 shadow-sm backdrop-blur transition-colors hover:border-zinc-700 hover:bg-zinc-900 hover:text-zinc-200 focus:outline-none focus:ring-2 focus:ring-emerald-500/40"
      >
        <div className="flex min-w-0 items-center gap-3">
          <kbd className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md border border-zinc-700 bg-zinc-800 font-mono text-xs font-semibold text-emerald-400 transition-colors group-hover:border-emerald-500/40">
            /
          </kbd>
          <span className="truncate text-zinc-400 group-hover:text-zinc-300">
            Type / for commands: /skills, /new, /edit, /toggle, /import, /export...
          </span>
        </div>
        <div className="hidden shrink-0 items-center gap-1.5 sm:flex">
          <kbd className="rounded-md border border-zinc-700/80 bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[11px] font-medium text-zinc-400">
            ⌘K
          </kbd>
          <span className="text-xs text-zinc-600">/</span>
          <kbd className="rounded-md border border-zinc-700/80 bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[11px] font-medium text-zinc-400">
            /
          </kbd>
        </div>
      </button>

      {open && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Relic Command Bar"
          className="fixed inset-0 z-50 flex items-start justify-center bg-black/70 px-4 pt-[12vh] backdrop-blur-sm"
          onClick={closePalette}
        >
          <div
            className="w-full max-w-2xl overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-950 shadow-2xl shadow-black/60"
            onClick={(e) => e.stopPropagation()}
          >
            <Command
              label="Relic Command Palette"
              shouldFilter={false}
              loop
              value={selectedValue}
              onValueChange={handleValueChange}
              className="flex flex-col text-zinc-100"
            >
              <div className="flex items-center gap-3 border-b border-zinc-800/90 px-4 py-3">
                <Terminal className="h-4 w-4 shrink-0 text-emerald-400" />
                <Command.Input
                  ref={inputRef}
                  value={search}
                  onValueChange={setSearch}
                  placeholder="Type a / command or search skills..."
                  className="w-full bg-transparent text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
                />
                <kbd className="shrink-0 rounded border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-500">
                  ESC
                </kbd>
              </div>

              <Command.List className="max-h-[380px] overflow-y-auto p-2">
                {parsed.kind === "new" && newSkillValidation && (
                  <div className="mb-1">
                    {newSkillValidation.status === "empty" && (
                      <div className="mx-1 rounded-lg border border-zinc-800 bg-zinc-900/60 px-3 py-2.5 text-xs text-zinc-400">
                        Type a skill name after{" "}
                        <code className="font-mono text-emerald-400">/new</code>{" "}
                        using lowercase letters, numbers, and hyphens (e.g.{" "}
                        <code className="font-mono text-zinc-200">/new my-skill</code>
                        ).
                      </div>
                    )}

                    {newSkillValidation.status === "invalid" && (
                      <div className="mx-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-xs text-amber-300">
                        <span className="font-medium">Invalid skill name:</span>{" "}
                        {newSkillValidation.message}
                      </div>
                    )}

                    {newSkillValidation.status === "valid" && (
                      <Command.Group
                        heading="Create Skill"
                        className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-zinc-500"
                      >
                        <Command.Item
                          value={`create-${newSkillValidation.name}`}
                          onSelect={() => void handleCreate(newSkillValidation.name)}
                          className="flex cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2.5 text-sm text-zinc-200 transition-colors data-[selected=true]:bg-emerald-500/15 data-[selected=true]:text-emerald-200"
                        >
                          <div className="flex items-center gap-2.5">
                            <Sparkles className="h-4 w-4 text-emerald-400" />
                            <span>
                              Create skill{" "}
                              <span className="font-mono font-semibold text-emerald-300">
                                &ldquo;{newSkillValidation.name}&rdquo;
                              </span>
                            </span>
                          </div>
                          <span className="rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[11px] text-emerald-300">
                            Enter ↵
                          </span>
                        </Command.Item>
                      </Command.Group>
                    )}
                  </div>
                )}

                {showCommandsGroup && (
                  <Command.Group
                    heading="Commands"
                    className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-zinc-500"
                  >
                    {matchingCommands.map((cmd) => (
                      <Command.Item
                        key={cmd.id}
                        value={`cmd-${cmd.id}`}
                        onSelect={() => handleSelectCommand(cmd.id)}
                        className="flex cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2 text-sm text-zinc-200 transition-colors data-[selected=true]:bg-zinc-800/90 data-[selected=true]:text-white"
                      >
                        <div className="flex min-w-0 items-center gap-3">
                          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-zinc-800 bg-zinc-900">
                            {getCommandIcon(cmd.id)}
                          </span>
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="font-mono text-xs font-semibold text-emerald-400">
                                {cmd.command}
                              </span>
                              <span className="truncate text-xs text-zinc-400">
                                {cmd.description}
                              </span>
                            </div>
                          </div>
                        </div>
                        <span className="hidden shrink-0 font-mono text-[11px] text-zinc-500 sm:inline">
                          {cmd.syntax}
                        </span>
                      </Command.Item>
                    ))}
                  </Command.Group>
                )}

                {showCommandsGroup && showSkillsJumpGroup && (
                  <Command.Separator
                    alwaysRender
                    className="my-1.5 h-px bg-zinc-800/80"
                  />
                )}

                {showSkillsJumpGroup && (
                  <Command.Group
                    heading={
                      parsed.kind === "skills"
                        ? "Jump to Skill"
                        : "Brain Skills"
                    }
                    className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-zinc-500"
                  >
                    {matchingSkills.map((skill) => {
                      const itemValue =
                        parsed.kind === "skills"
                          ? `skills-skill-${skill.id}`
                          : `jump-skill-${skill.id}`;
                      return (
                        <Command.Item
                          key={skill.id}
                          value={itemValue}
                          onSelect={() => {
                            onSelectSkill(skill.id);
                            closePalette();
                          }}
                          className="flex cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2 text-sm text-zinc-200 transition-colors data-[selected=true]:bg-zinc-800/90 data-[selected=true]:text-white"
                        >
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-2">
                              <span className="font-mono text-xs font-semibold text-zinc-100">
                                {skill.name}
                              </span>
                              <span
                                className={
                                  skill.enabled
                                    ? "rounded-full border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300"
                                    : "rounded-full border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[10px] font-medium text-zinc-400"
                                }
                              >
                                {skill.enabled ? "Enabled" : "Disabled"}
                              </span>
                            </div>
                            <p className="mt-0.5 truncate text-xs text-zinc-400">
                              {skill.description}
                            </p>
                          </div>
                          <span className="shrink-0 font-mono text-[11px] text-zinc-500">
                            Open
                          </span>
                        </Command.Item>
                      );
                    })}
                  </Command.Group>
                )}

                {showEditGroup && (
                  <Command.Group
                    heading="Edit Skill"
                    className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-zinc-500"
                  >
                    {matchingSkills.map((skill) => (
                      <Command.Item
                        key={skill.id}
                        value={`edit-skill-${skill.id}`}
                        onSelect={() => {
                          onSelectSkill(skill.id);
                          closePalette();
                        }}
                        className="flex cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2 text-sm text-zinc-200 transition-colors data-[selected=true]:bg-zinc-800/90 data-[selected=true]:text-white"
                      >
                        <div className="flex min-w-0 flex-1 items-center gap-2.5">
                          <Pencil className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="font-mono text-xs font-semibold text-zinc-100">
                                {skill.name}
                              </span>
                              <span
                                className={
                                  skill.enabled
                                    ? "rounded-full border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300"
                                    : "rounded-full border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[10px] font-medium text-zinc-400"
                                }
                              >
                                {skill.enabled ? "Enabled" : "Disabled"}
                              </span>
                            </div>
                            <p className="mt-0.5 truncate text-xs text-zinc-400">
                              {skill.description}
                            </p>
                          </div>
                        </div>
                        <span className="shrink-0 font-mono text-[11px] text-sky-400">
                          Edit ↵
                        </span>
                      </Command.Item>
                    ))}
                  </Command.Group>
                )}

                {showToggleGroup && (
                  <Command.Group
                    heading="Toggle Skill"
                    className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-zinc-500"
                  >
                    {matchingSkills.map((skill) => (
                      <Command.Item
                        key={skill.id}
                        value={`toggle-skill-${skill.id}`}
                        onSelect={() => {
                          closePalette();
                          void onToggleSkill(skill.id);
                        }}
                        className="flex cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2 text-sm text-zinc-200 transition-colors data-[selected=true]:bg-zinc-800/90 data-[selected=true]:text-white"
                      >
                        <div className="flex min-w-0 flex-1 items-center gap-2.5">
                          {skill.enabled ? (
                            <ToggleRight className="h-4 w-4 shrink-0 text-emerald-400" />
                          ) : (
                            <ToggleLeft className="h-4 w-4 shrink-0 text-zinc-500" />
                          )}
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="font-mono text-xs font-semibold text-zinc-100">
                                {skill.name}
                              </span>
                              <span
                                className={
                                  skill.enabled
                                    ? "rounded-full border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-300"
                                    : "rounded-full border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[10px] font-medium text-zinc-400"
                                }
                              >
                                {skill.enabled ? "Enabled" : "Disabled"}
                              </span>
                            </div>
                            <p className="mt-0.5 truncate text-xs text-zinc-400">
                              {skill.description}
                            </p>
                          </div>
                        </div>
                        <span className="shrink-0 font-mono text-[11px] text-amber-300">
                          {skill.enabled ? "Disable" : "Enable"}
                        </span>
                      </Command.Item>
                    ))}
                  </Command.Group>
                )}

                {parsed.kind !== "new" && (
                  <Command.Empty className="px-3 py-8 text-center text-xs text-zinc-500">
                    No matching commands or skills found.
                  </Command.Empty>
                )}
              </Command.List>

              <div className="flex items-center justify-between border-t border-zinc-800/80 bg-zinc-900/50 px-4 py-2 text-[11px] text-zinc-500">
                <div className="flex items-center gap-3">
                  <span>
                    <kbd className="rounded border border-zinc-800 bg-zinc-900 px-1 py-0.5 font-mono text-zinc-400">
                      ↑↓
                    </kbd>{" "}
                    navigate
                  </span>
                  <span>
                    <kbd className="rounded border border-zinc-800 bg-zinc-900 px-1 py-0.5 font-mono text-zinc-400">
                      ↵
                    </kbd>{" "}
                    select
                  </span>
                </div>
                <span>
                  <kbd className="rounded border border-zinc-800 bg-zinc-900 px-1 py-0.5 font-mono text-zinc-400">
                    esc
                  </kbd>{" "}
                  close
                </span>
              </div>
            </Command>
          </div>
        </div>
      )}

      {localToast && (
        <div
          role="status"
          aria-live="polite"
          className="fixed bottom-5 right-5 z-50 flex items-center gap-2 rounded-xl border border-emerald-500/30 bg-zinc-900 px-4 py-2.5 text-xs font-medium text-emerald-200 shadow-lg shadow-black/50"
        >
          <Check className="h-4 w-4 shrink-0 text-emerald-400" />
          <span className="max-w-sm truncate">{localToast}</span>
        </div>
      )}
    </>
  );
}
