"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import Link from "next/link";
import {
  AlertCircle,
  ArrowRight,
  ArrowUpRight,
  Check,
  CheckCircle2,
  Copy,
  Download,
  FileText,
  Globe,
  Layers,
  Loader2,
  Terminal,
} from "lucide-react";

/** Props for {@link CopyLinksBar}. */
export interface CopyLinksBarProps {
  username: string;
  profiles: string[];
}

/** Public skill payload imported into the active user's brain by {@link CloneBrainButton}. */
export interface CloneableSkill {
  name: string;
  description: string;
  content: string;
  profiles: string[];
  sourceUrl: string | null;
}

/** Props for {@link CloneBrainButton}. */
export interface CloneBrainButtonProps {
  username: string;
  skills: CloneableSkill[];
}

const emptySubscribe = () => () => {};

function useClientOrigin(): string {
  return useSyncExternalStore(
    emptySubscribe,
    () => window.location.origin,
    () => ""
  );
}

async function writeToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback below
    }
  }

  if (typeof document === "undefined") {
    return false;
  }

  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();

  let copied = false;
  try {
    copied = document.execCommand("copy");
  } catch {
    copied = false;
  }
  document.body.removeChild(textarea);
  return copied;
}

/**
 * Renders copyable `/u/<username>/{full,llms.txt,<profile>}` URLs and a Streamable HTTP
 * `mcpServers.relic` JSON snippet sourced from `NEXT_PUBLIC_RELIC_MCP_URL`.
 */
export function CopyLinksBar({ username, profiles }: CopyLinksBarProps) {
  const origin = useClientOrigin();
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) {
        clearTimeout(timerRef.current);
      }
    };
  }, []);

  const safeUsername = encodeURIComponent(username);

  const profileSlugs = useMemo(() => {
    const normalized = profiles.map((p) => p.trim()).filter(Boolean);
    return Array.from(new Set(["coding", "review", ...normalized]));
  }, [profiles]);

  const configuredMcpUrl = process.env.NEXT_PUBLIC_RELIC_MCP_URL?.trim();
  const mcpUrl = configuredMcpUrl || "http://localhost:8080/mcp";
  const usingDefaultMcpUrl = !configuredMcpUrl;

  const mcpConfigJson = useMemo(
    () =>
      JSON.stringify(
        {
          mcpServers: {
            relic: {
              url: mcpUrl,
            },
          },
        },
        null,
        2
      ),
    [mcpUrl]
  );

  const formatUrl = useCallback(
    (path: string) => (origin ? `${origin}${path}` : path),
    [origin]
  );

  const copyValue = useCallback(async (key: string, value: string) => {
    const ok = await writeToClipboard(value);
    if (!ok) {
      return;
    }
    if (timerRef.current) {
      clearTimeout(timerRef.current);
    }
    setCopiedKey(key);
    timerRef.current = setTimeout(() => {
      setCopiedKey((current) => (current === key ? null : current));
    }, 2000);
  }, []);

  const handleCopyPath = useCallback(
    (key: string, path: string) => {
      const fullUrl =
        typeof window !== "undefined" ? `${window.location.origin}${path}` : path;
      void copyValue(key, fullUrl);
    },
    [copyValue]
  );

  const fullPath = `/u/${safeUsername}/full`;
  const llmsPath = `/u/${safeUsername}/llms.txt`;

  return (
    <section
      aria-label="Brain endpoints and MCP setup"
      className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800/80 pb-4">
        <div>
          <h2 className="text-sm font-semibold text-zinc-100">
            Connect &amp; Copy Brain Endpoints
          </h2>
          <p className="mt-1 text-xs text-zinc-400">
            Paste clean URLs into web chats or wire the Streamable HTTP MCP server into
            Antigravity, Cursor, or Claude Desktop.
          </p>
        </div>
        <span className="rounded border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-1 font-mono text-[11px] text-emerald-300">
          /u/{username}
        </span>
      </div>

      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <div className="space-y-3">
          <div className="rounded-lg border border-zinc-800 bg-zinc-950/70 p-3.5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Globe className="h-3.5 w-3.5 text-cyan-400" />
                <span className="text-xs font-medium text-zinc-200">Web Chat URL</span>
              </div>
              <div className="flex items-center gap-1.5">
                <a
                  href={fullPath}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-[11px] text-zinc-300 transition-colors hover:border-zinc-700 hover:text-cyan-300"
                >
                  <span>Open</span>
                  <ArrowUpRight className="h-3 w-3" />
                </a>
                <button
                  type="button"
                  onClick={() => handleCopyPath("full", fullPath)}
                  className="inline-flex items-center gap-1 rounded border border-cyan-500/30 bg-cyan-500/10 px-2.5 py-1 font-mono text-[11px] text-cyan-300 transition-colors hover:bg-cyan-500/20"
                >
                  {copiedKey === "full" ? (
                    <>
                      <Check className="h-3 w-3 text-emerald-400" />
                      <span className="text-emerald-300">Copied</span>
                    </>
                  ) : (
                    <>
                      <Copy className="h-3 w-3" />
                      <span>Copy</span>
                    </>
                  )}
                </button>
              </div>
            </div>
            <p className="mt-2 truncate font-mono text-xs text-cyan-300/90">
              {formatUrl(fullPath)}
            </p>
          </div>

          <div className="rounded-lg border border-zinc-800 bg-zinc-950/70 p-3.5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <FileText className="h-3.5 w-3.5 text-emerald-400" />
                <span className="text-xs font-medium text-zinc-200">llms.txt Index</span>
              </div>
              <div className="flex items-center gap-1.5">
                <a
                  href={llmsPath}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-[11px] text-zinc-300 transition-colors hover:border-zinc-700 hover:text-emerald-300"
                >
                  <span>Open</span>
                  <ArrowUpRight className="h-3 w-3" />
                </a>
                <button
                  type="button"
                  onClick={() => handleCopyPath("llms", llmsPath)}
                  className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 font-mono text-[11px] text-emerald-300 transition-colors hover:bg-emerald-500/20"
                >
                  {copiedKey === "llms" ? (
                    <>
                      <Check className="h-3 w-3" />
                      <span>Copied</span>
                    </>
                  ) : (
                    <>
                      <Copy className="h-3 w-3" />
                      <span>Copy</span>
                    </>
                  )}
                </button>
              </div>
            </div>
            <p className="mt-2 truncate font-mono text-xs text-emerald-300/90">
              {formatUrl(llmsPath)}
            </p>
          </div>

          <div className="rounded-lg border border-zinc-800 bg-zinc-950/70 p-3.5">
            <div className="flex items-center gap-2">
              <Layers className="h-3.5 w-3.5 text-zinc-400" />
              <span className="text-xs font-medium text-zinc-200">Profile URLs</span>
            </div>
            <div className="mt-2.5 space-y-2">
              {profileSlugs.map((slug) => {
                const path = `/u/${safeUsername}/${encodeURIComponent(slug)}`;
                const key = `profile:${slug}`;
                const isCopied = copiedKey === key;

                return (
                  <div
                    key={slug}
                    className="flex items-center justify-between gap-2 rounded-md border border-zinc-800/80 bg-zinc-900/50 px-2.5 py-1.5"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="shrink-0 rounded border border-zinc-700/80 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                        {slug}
                      </span>
                      <a
                        href={path}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="truncate font-mono text-[11px] text-zinc-400 hover:text-zinc-200"
                      >
                        {formatUrl(path)}
                      </a>
                    </div>
                    <button
                      type="button"
                      onClick={() => handleCopyPath(key, path)}
                      className="inline-flex shrink-0 items-center gap-1 rounded border border-zinc-700 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-300 transition-colors hover:border-emerald-500/40 hover:text-emerald-300"
                    >
                      {isCopied ? (
                        <>
                          <Check className="h-3 w-3 text-emerald-400" />
                          <span className="text-emerald-300">Copied</span>
                        </>
                      ) : (
                        <>
                          <Copy className="h-3 w-3" />
                          <span>Copy</span>
                        </>
                      )}
                    </button>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div className="flex flex-col justify-between rounded-lg border border-zinc-800 bg-zinc-950/70 p-3.5">
          <div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Terminal className="h-3.5 w-3.5 text-emerald-400" />
                <span className="text-xs font-medium text-zinc-200">
                  MCP Server Config
                </span>
              </div>
              <button
                type="button"
                onClick={() => void copyValue("mcp", mcpConfigJson)}
                className="inline-flex items-center gap-1.5 rounded border border-emerald-500/35 bg-emerald-500/15 px-2.5 py-1 font-mono text-[11px] font-medium text-emerald-300 transition-colors hover:bg-emerald-500/25"
              >
                {copiedKey === "mcp" ? (
                  <>
                    <Check className="h-3 w-3" />
                    <span>Copied</span>
                  </>
                ) : (
                  <>
                    <Copy className="h-3 w-3" />
                    <span>Copy MCP Config</span>
                  </>
                )}
              </button>
            </div>

            <p className="mt-1.5 text-[11px] text-zinc-400">
              {usingDefaultMcpUrl
                ? "Using local default endpoint. Set NEXT_PUBLIC_RELIC_MCP_URL for a hosted relic-mcp server."
                : "Configured from NEXT_PUBLIC_RELIC_MCP_URL for Antigravity, Cursor, and Claude Desktop."}
            </p>

            <pre className="mt-3 overflow-x-auto rounded-lg border border-zinc-800 bg-zinc-900/70 p-3.5 font-mono text-xs leading-6 text-zinc-200">
              {mcpConfigJson}
            </pre>
          </div>

          <div className="mt-3 flex items-center justify-between border-t border-zinc-800/80 pt-3 font-mono text-[11px] text-zinc-500">
            <span>Tools: list_skills · load_skill · load_profile</span>
            <span className="text-zinc-400">Streamable HTTP</span>
          </div>
        </div>
      </div>
    </section>
  );
}

/**
 * Imports a public profile's enabled skills into the active user's brain via `POST /api/skills`.
 */
export function CloneBrainButton({ username, skills }: CloneBrainButtonProps) {
  const [isImporting, setIsImporting] = useState(false);
  const [status, setStatus] = useState<{
    kind: "success" | "error";
    message: string;
    hasDashboardLink: boolean;
  } | null>(null);

  const handleClone = useCallback(async () => {
    if (isImporting || skills.length === 0) {
      return;
    }

    setIsImporting(true);
    setStatus(null);

    let imported = 0;
    let alreadyExists = 0;
    let failed = 0;
    let firstError = "";

    for (const skill of skills) {
      try {
        const res = await fetch("/api/skills", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            name: skill.name,
            description: skill.description,
            content: skill.content,
            profiles: skill.profiles,
            sourceUrl: skill.sourceUrl,
          }),
        });

        if (res.status === 201 || res.ok) {
          imported += 1;
        } else if (res.status === 409) {
          alreadyExists += 1;
        } else {
          failed += 1;
          if (!firstError) {
            const payload = (await res.json().catch(() => ({}))) as { error?: string };
            firstError = payload.error || `HTTP ${res.status}`;
          }
        }
      } catch (err) {
        failed += 1;
        if (!firstError) {
          firstError = err instanceof Error ? err.message : "Network error";
        }
      }
    }

    setIsImporting(false);

    if (failed > 0 && imported === 0 && alreadyExists === 0) {
      setStatus({
        kind: "error",
        message: `Failed to import skills from @${username}: ${firstError}`,
        hasDashboardLink: false,
      });
      return;
    }

    const summary = `Imported ${imported} ${imported === 1 ? "skill" : "skills"} (${alreadyExists} already in your Relic)`;
    setStatus({
      kind: failed > 0 ? "error" : "success",
      message: failed > 0 ? `${summary} · ${failed} failed (${firstError})` : summary,
      hasDashboardLink: true,
    });
  }, [isImporting, skills, username]);

  return (
    <div className="flex flex-col items-start gap-2.5 sm:items-end">
      <button
        type="button"
        onClick={() => void handleClone()}
        disabled={isImporting || skills.length === 0}
        aria-label={`Clone @${username}'s skills to my Relic`}
        className="inline-flex items-center gap-2 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-zinc-950 transition-colors hover:bg-emerald-400 disabled:cursor-not-allowed disabled:opacity-50"
      >
        {isImporting ? (
          <Loader2 className="h-3.5 w-3.5 animate-spin" />
        ) : (
          <Download className="h-3.5 w-3.5" />
        )}
        <span>{isImporting ? "Importing..." : "Clone / Import to My Relic"}</span>
      </button>

      {status && (
        <div
          role="status"
          className={`flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-xs ${
            status.kind === "success"
              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-200"
              : "border-red-500/30 bg-red-500/10 text-red-200"
          }`}
        >
          {status.kind === "success" ? (
            <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
          ) : (
            <AlertCircle className="h-3.5 w-3.5 shrink-0 text-red-400" />
          )}
          <span>{status.message}</span>
          {status.hasDashboardLink && (
            <Link
              href="/dashboard"
              className="inline-flex items-center gap-1 font-mono text-[11px] font-medium text-emerald-300 underline decoration-emerald-500/40 underline-offset-2 hover:text-emerald-200"
            >
              <span>Dashboard</span>
              <ArrowRight className="h-3 w-3" />
            </Link>
          )}
        </div>
      )}
    </div>
  );
}
