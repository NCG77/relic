"use client";

import React, { useMemo, useState } from "react";
import Link from "next/link";
import {
  ArrowRight,
  ArrowUpRight,
  Brain,
  CheckCircle2,
  Command,
  FileCode2,
  Globe,
  ShieldCheck,
  Terminal,
} from "lucide-react";

interface DemoCommand {
  command: string;
  usage: string;
  summary: string;
  method: string;
  target: string;
  outputLabel: string;
  outputLines: string[];
}

const DEMO_COMMANDS: DemoCommand[] = [
  {
    command: "/skills",
    usage: "/skills",
    summary: "List all active and disabled SKILL.md modules in your brain.",
    method: "GET",
    target: "/api/skills",
    outputLabel: "Brain Inventory · ncg77",
    outputLines: [
      "AGENTS.md        always-on   23 lines",
      "no-comments      enabled     [core, coding, review]",
      "docs-over-comments enabled   [core, docs]",
      "change-summary   enabled     [review]",
    ],
  },
  {
    command: "/new",
    usage: "/new <slug>",
    summary: "Scaffold a valid SKILL.md with YAML frontmatter and open it in the split editor.",
    method: "POST",
    target: "/api/skills",
    outputLabel: "Scaffolded SKILL.md",
    outputLines: [
      "---",
      "name: code-review",
      "description: Describe when and how the agent should trigger this skill.",
      "profiles: [core]",
      "---",
      "# code-review",
    ],
  },
  {
    command: "/edit",
    usage: "/edit <skill>",
    summary: "Jump straight into the split-pane editor with live Zod spec validation.",
    method: "PATCH",
    target: "/api/skills/[id]",
    outputLabel: "Live Spec Check",
    outputLines: [
      "safeParseSkillMd(draft) -> Valid Spec",
      "name: /^[a-z0-9]+(-[a-z0-9]+)*$/  OK",
      "description: <= 1024 chars          OK",
      "body: non-empty markdown            OK",
    ],
  },
  {
    command: "/toggle",
    usage: "/toggle <skill>",
    summary: "Enable or disable a skill in compiled brain exports without deleting it.",
    method: "PATCH",
    target: "/api/skills/[id]",
    outputLabel: "Toggle State",
    outputLines: [
      '{ "id": "sk_no_comments", "enabled": false }',
      "Excluded from /u/ncg77/full",
      "Excluded from /u/ncg77/llms.txt",
    ],
  },
  {
    command: "/import",
    usage: "/import",
    summary: "Pull external SKILL.md files from GitHub URLs or paste raw markdown specs.",
    method: "POST",
    target: "/api/import",
    outputLabel: "Import Pipeline",
    outputLines: [
      "GET https://raw.githubusercontent.com/.../SKILL.md",
      "Validate frontmatter via Zod + Agent Skills Spec",
      "Persist sourceUrl + profiles -> Ready in dashboard",
    ],
  },
  {
    command: "/export",
    usage: "/export",
    summary: "Copy the clean compiled brain URLs for Claude, Cursor, Codex, or curl.",
    method: "COPY",
    target: "/u/ncg77/llms.txt",
    outputLabel: "Clean Brain URLs",
    outputLines: [
      "https://relic.dev/u/ncg77",
      "https://relic.dev/u/ncg77/full",
      "https://relic.dev/u/ncg77/llms.txt",
    ],
  },
];

export default function HomePage() {
  const [query, setQuery] = useState("/");
  const [activeCommand, setActiveCommand] = useState<string>("/skills");

  const filteredCommands = useMemo(() => {
    const normalized = query.trim().toLowerCase();
    if (!normalized || normalized === "/") {
      return DEMO_COMMANDS;
    }
    const term = normalized.startsWith("/") ? normalized : `/${normalized}`;
    return DEMO_COMMANDS.filter(
      (item) =>
        item.command.toLowerCase().includes(term) ||
        item.summary.toLowerCase().includes(normalized.replace(/^\//, ""))
    );
  }, [query]);

  const resolvedCommand = useMemo(() => {
    return (
      DEMO_COMMANDS.find((item) => item.command === activeCommand) ??
      filteredCommands[0] ??
      DEMO_COMMANDS[0]
    );
  }, [activeCommand, filteredCommands]);

  const selectCommand = (cmd: DemoCommand) => {
    setActiveCommand(cmd.command);
    setQuery(cmd.command);
  };

  return (
    <div className="relative min-h-screen overflow-hidden bg-zinc-950 text-zinc-100 font-sans">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-0 h-[420px] bg-[radial-gradient(ellipse_at_top,rgba(16,185,129,0.12),rgba(6,182,212,0.05)_45%,transparent_75%)]"
      />

      <header className="relative z-10 border-b border-zinc-800/80 bg-zinc-950/80 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-6">
          <Link href="/" className="inline-flex items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-md border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              <Brain className="h-4 w-4" />
            </span>
            <span className="text-sm font-semibold tracking-tight text-zinc-50">
              Relic
            </span>
            <span className="hidden rounded border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400 sm:inline-block">
              v0.1
            </span>
          </Link>

          <nav className="flex items-center gap-3">
            <Link
              href="/u/ncg77"
              className="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900/70 px-3 py-1.5 font-mono text-xs text-zinc-300 transition-colors hover:border-zinc-700 hover:text-emerald-300"
            >
              <span>/u/ncg77</span>
              <ArrowUpRight className="h-3.5 w-3.5 text-zinc-500" />
            </Link>
            <Link
              href="/dashboard"
              className="inline-flex items-center gap-1.5 rounded-md bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 transition-colors hover:bg-emerald-400"
            >
              <span>Dashboard</span>
              <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </nav>
        </div>
      </header>

      <main className="relative z-10 mx-auto max-w-6xl px-6 pt-16 pb-24">
        <section className="max-w-3xl">
          <div className="inline-flex items-center gap-2 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-3 py-1 font-mono text-[11px] text-emerald-300">
            <Terminal className="h-3.5 w-3.5" />
            <span>AGENTS.md + SKILL.md · Compiled for every agent</span>
          </div>

          <h1 className="mt-5 text-4xl font-semibold tracking-tight text-zinc-50 sm:text-5xl">
            A web-hosted LLM Brain with clean URLs,{" "}
            <span className="font-mono text-emerald-400">/</span> commands, and a Go
            compiler.
          </h1>

          <p className="mt-5 max-w-2xl text-base leading-7 text-zinc-400">
            Author portable <code className="font-mono text-zinc-200">AGENTS.md</code>{" "}
            identity rules and validated{" "}
            <code className="font-mono text-zinc-200">SKILL.md</code> modules in one
            place. Serve them instantly at clean endpoints for coding agents, CLI tools,
            and custom prompts.
          </p>

          <div className="mt-8 flex flex-wrap items-center gap-3">
            <Link
              href="/dashboard"
              className="inline-flex items-center gap-2 rounded-lg bg-emerald-500 px-5 py-2.5 text-sm font-semibold text-zinc-950 transition-colors hover:bg-emerald-400"
            >
              <span>Open Dashboard</span>
              <ArrowRight className="h-4 w-4" />
            </Link>
            <Link
              href="/u/ncg77"
              className="inline-flex items-center gap-2 rounded-lg border border-zinc-800 bg-zinc-900/70 px-5 py-2.5 font-mono text-sm text-zinc-200 transition-colors hover:border-zinc-700 hover:bg-zinc-900"
            >
              <span>View Brain (/u/ncg77)</span>
              <ArrowUpRight className="h-4 w-4 text-zinc-400" />
            </Link>
          </div>
        </section>

        <section className="mt-14 grid gap-4 md:grid-cols-3">
          <div className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-cyan-500/30 bg-cyan-500/10 text-cyan-400">
              <Globe className="h-4 w-4" />
            </div>
            <h2 className="mt-4 text-sm font-semibold text-zinc-100">
              Clean Brain URLs
            </h2>
            <p className="mt-1.5 text-xs leading-5 text-zinc-400">
              Every brain publishes deterministic endpoints ready for browsers, curl, and
              agent context loaders.
            </p>
            <div className="mt-4 space-y-1.5 font-mono text-[11px]">
              <Link
                href="/u/ncg77/full"
                className="flex items-center justify-between rounded border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-cyan-300 hover:border-cyan-500/40"
              >
                <span>/u/ncg77/full</span>
                <ArrowUpRight className="h-3 w-3 text-zinc-500" />
              </Link>
              <Link
                href="/u/ncg77/llms.txt"
                className="flex items-center justify-between rounded border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-emerald-300 hover:border-emerald-500/40"
              >
                <span>/u/ncg77/llms.txt</span>
                <ArrowUpRight className="h-3 w-3 text-zinc-500" />
              </Link>
            </div>
          </div>

          <div className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              <Command className="h-4 w-4" />
            </div>
            <h2 className="mt-4 text-sm font-semibold text-zinc-100">
              / Command-Driven Editing
            </h2>
            <p className="mt-1.5 text-xs leading-5 text-zinc-400">
              Create, switch, toggle, import, and export skills from a persistent
              command bar without leaving the keyboard.
            </p>
            <div className="mt-4 flex flex-wrap gap-1.5 font-mono text-[11px] text-zinc-300">
              {["/skills", "/new", "/edit", "/toggle", "/import", "/export"].map(
                (cmd) => (
                  <span
                    key={cmd}
                    className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1"
                  >
                    {cmd}
                  </span>
                )
              )}
            </div>
          </div>

          <div className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400">
              <ShieldCheck className="h-4 w-4" />
            </div>
            <h2 className="mt-4 text-sm font-semibold text-zinc-100">
              Agent Skills Spec Validation
            </h2>
            <p className="mt-1.5 text-xs leading-5 text-zinc-400">
              Every <code className="font-mono text-zinc-200">SKILL.md</code> is
              checked live against YAML frontmatter and body invariants by both the{" "}
              <code className="font-mono text-zinc-200">engine</code> Go CLI and Zod.
            </p>
            <div className="mt-4 flex items-center gap-2 rounded border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-1.5 font-mono text-[11px] text-emerald-300">
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
              <span>engine + safeParseSkillMd()</span>
            </div>
          </div>
        </section>

        <section className="mt-14">
          <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-lg font-semibold text-zinc-100">
                Interactive <span className="font-mono text-emerald-400">/</span>{" "}
                Command Bar Preview
              </h2>
              <p className="mt-0.5 text-xs text-zinc-400">
                Type a slash command or click an action below to inspect how Relic
                resolves it.
              </p>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {DEMO_COMMANDS.map((item) => {
                const selected = resolvedCommand.command === item.command;
                return (
                  <button
                    key={item.command}
                    type="button"
                    onClick={() => selectCommand(item)}
                    className={`rounded-md border px-2.5 py-1 font-mono text-xs transition-colors ${
                      selected
                        ? "border-emerald-500/50 bg-emerald-500/15 text-emerald-300"
                        : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:border-zinc-700 hover:text-zinc-200"
                    }`}
                  >
                    {item.command}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/50 shadow-2xl">
            <div className="flex items-center gap-3 border-b border-zinc-800 bg-zinc-950 px-4 py-3">
              <span className="flex h-6 w-6 items-center justify-center rounded border border-emerald-500/30 bg-emerald-500/10 font-mono text-xs font-semibold text-emerald-400">
                /
              </span>
              <input
                type="text"
                value={query}
                onChange={(event) => {
                  const next = event.target.value;
                  setQuery(next);
                  const firstMatch = DEMO_COMMANDS.find((item) =>
                    item.command
                      .toLowerCase()
                      .includes(next.trim().toLowerCase() || "/")
                  );
                  if (firstMatch) {
                    setActiveCommand(firstMatch.command);
                  }
                }}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && filteredCommands[0]) {
                    selectCommand(filteredCommands[0]);
                  }
                }}
                aria-label="Preview slash command bar"
                placeholder="Type /skills, /new, /edit, /toggle, /import, or /export..."
                className="flex-1 bg-transparent font-mono text-sm text-zinc-100 placeholder-zinc-600 focus:outline-none"
              />
              <span className="hidden rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-500 sm:inline-block">
                Enter to resolve
              </span>
            </div>

            <div className="grid divide-y divide-zinc-800 md:grid-cols-2 md:divide-x md:divide-y-0">
              <div className="divide-y divide-zinc-800/70 bg-zinc-950/60">
                {filteredCommands.length === 0 ? (
                  <div className="p-6 text-center font-mono text-xs text-zinc-500">
                    No matching slash command. Try /skills or /new.
                  </div>
                ) : (
                  filteredCommands.map((item) => {
                    const isActive = resolvedCommand.command === item.command;
                    return (
                      <button
                        key={item.command}
                        type="button"
                        onClick={() => selectCommand(item)}
                        className={`flex w-full items-start justify-between gap-3 px-4 py-3 text-left transition-colors ${
                          isActive
                            ? "bg-emerald-500/10"
                            : "hover:bg-zinc-900/60"
                        }`}
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="font-mono text-xs font-semibold text-emerald-400">
                              {item.usage}
                            </span>
                          </div>
                          <p className="mt-1 text-xs text-zinc-400">
                            {item.summary}
                          </p>
                        </div>
                        <span className="shrink-0 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[10px] text-zinc-400">
                          {item.method}
                        </span>
                      </button>
                    );
                  })
                )}
              </div>

              <div className="flex flex-col justify-between bg-zinc-950 p-5">
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 font-mono text-[11px] uppercase tracking-wider text-zinc-500">
                      <FileCode2 className="h-3.5 w-3.5 text-cyan-400" />
                      <span>{resolvedCommand.outputLabel}</span>
                    </span>
                    <span className="rounded border border-cyan-500/30 bg-cyan-500/10 px-2 py-0.5 font-mono text-[11px] text-cyan-300">
                      {resolvedCommand.method} {resolvedCommand.target}
                    </span>
                  </div>

                  <pre className="mt-4 overflow-x-auto rounded-lg border border-zinc-800 bg-zinc-900/60 p-4 font-mono text-xs leading-6 text-zinc-200">
                    {resolvedCommand.outputLines.join("\n")}
                  </pre>
                </div>

                <div className="mt-5 flex items-center justify-between border-t border-zinc-800/80 pt-4">
                  <span className="text-xs text-zinc-500">
                    Run commands live against your SQLite-backed brain
                  </span>
                  <Link
                    href="/dashboard"
                    className="inline-flex items-center gap-1 font-mono text-xs font-medium text-emerald-400 hover:text-emerald-300"
                  >
                    <span>Try in /dashboard</span>
                    <ArrowRight className="h-3.5 w-3.5" />
                  </Link>
                </div>
              </div>
            </div>
          </div>
        </section>
      </main>
    </div>
  );
}
