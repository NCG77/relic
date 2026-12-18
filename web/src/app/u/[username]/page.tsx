import React, { Suspense } from "react";
import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import {
  ArrowRight,
  ArrowUpRight,
  Brain,
  ChevronRight,
  Clock,
  ExternalLink,
  FileText,
  Sparkles,
} from "lucide-react";
import { parseProfilesJson } from "@/app/api/_lib/brain";
import { CloneBrainButton, CopyLinksBar } from "@/components/CopyLinksBar";
import { prisma } from "@/lib/db";

export const metadata: Metadata = {
  title: "Relic Brain Profile",
  description:
    "Public shareable AGENTS.md engineering rules, active SKILL.md modules, clean URLs, and MCP configuration.",
};

interface PageProps {
  params: Promise<{ username: string }>;
}

function isSafeHttpUrl(url: string | null): url is string {
  if (!url) {
    return false;
  }
  try {
    const parsed = new URL(url);
    return parsed.protocol === "http:" || parsed.protocol === "https:";
  } catch {
    return false;
  }
}

function formatUtcTimestamp(date: Date): string {
  return new Intl.DateTimeFormat("en-US", {
    dateStyle: "medium",
    timeZone: "UTC",
  }).format(date);
}

function ProfileSkeleton() {
  return (
    <div className="min-h-screen bg-zinc-950 text-zinc-100 font-sans">
      <header className="border-b border-zinc-800/80 bg-zinc-950/80">
        <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-6">
          <div className="h-5 w-28 animate-pulse rounded bg-zinc-900" />
          <div className="h-7 w-40 animate-pulse rounded bg-zinc-900" />
        </div>
      </header>
      <main className="mx-auto max-w-6xl space-y-6 px-6 py-12">
        <div className="h-36 animate-pulse rounded-xl border border-zinc-800 bg-zinc-900/40" />
        <div className="h-56 animate-pulse rounded-xl border border-zinc-800 bg-zinc-900/40" />
        <div className="h-48 animate-pulse rounded-xl border border-zinc-800 bg-zinc-900/40" />
      </main>
    </div>
  );
}

async function ProfileContent({ params }: PageProps) {
  const { username } = await params;

  const user = await prisma.user.findUnique({
    where: { username },
    include: {
      brain: {
        include: {
          skills: {
            where: { enabled: true },
            orderBy: { name: "asc" },
          },
        },
      },
    },
  });

  if (!user || !user.brain) {
    notFound();
  }

  const safeUsername = encodeURIComponent(user.username);
  const fullUrl = `/u/${safeUsername}/full`;

  const parsedSkills = user.brain.skills.map((skill) => ({
    id: skill.id,
    name: skill.name,
    description: skill.description,
    content: skill.content,
    profiles: parseProfilesJson(skill.profilesJson),
    sourceUrl: skill.sourceUrl,
    updatedAt: skill.updatedAt,
  }));

  const uniqueProfiles = Array.from(
    new Set(parsedSkills.flatMap((skill) => skill.profiles))
  ).sort((a, b) => a.localeCompare(b));

  const latestUpdatedAt = parsedSkills.reduce(
    (latest, skill) => (skill.updatedAt > latest ? skill.updatedAt : latest),
    user.brain.updatedAt
  );

  const cloneableSkills = parsedSkills.map((skill) => ({
    name: skill.name,
    description: skill.description,
    content: skill.content,
    profiles: skill.profiles,
    sourceUrl: skill.sourceUrl,
  }));

  return (
    <div className="relative min-h-screen overflow-hidden bg-zinc-950 text-zinc-100 font-sans">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-0 h-[380px] bg-[radial-gradient(ellipse_at_top,rgba(16,185,129,0.12),rgba(6,182,212,0.05)_45%,transparent_75%)]"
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

          <nav className="flex items-center gap-2.5">
            <Link
              href="/"
              className="hidden rounded-md border border-zinc-800 bg-zinc-900/60 px-3 py-1.5 text-xs text-zinc-300 transition-colors hover:border-zinc-700 hover:text-zinc-100 sm:inline-flex"
            >
              Home
            </Link>
            <a
              href={fullUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900/70 px-3 py-1.5 font-mono text-xs text-cyan-300 transition-colors hover:border-cyan-500/40"
            >
              <span>/u/{user.username}/full</span>
              <ArrowUpRight className="h-3.5 w-3.5 text-zinc-500" />
            </a>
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

      <main className="relative z-10 mx-auto max-w-6xl space-y-8 px-6 py-10 pb-20">
        <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-6">
          <div className="flex flex-col justify-between gap-6 lg:flex-row lg:items-start">
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-2.5">
                <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[11px] text-emerald-300">
                  <Sparkles className="h-3 w-3" />
                  <span>Public Brain</span>
                </span>
                <span className="inline-flex items-center gap-1.5 font-mono text-xs text-zinc-400">
                  <Clock className="h-3.5 w-3.5 text-zinc-500" />
                  <span>Updated {formatUtcTimestamp(latestUpdatedAt)}</span>
                </span>
              </div>

              <div>
                <h1 className="text-2xl font-semibold tracking-tight text-zinc-50 sm:text-3xl">
                  {user.name}
                </h1>
                <p className="mt-1 font-mono text-sm text-emerald-400">
                  @{user.username}
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2 pt-1">
                <span className="rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1 font-mono text-xs text-zinc-200">
                  {parsedSkills.length}{" "}
                  {parsedSkills.length === 1 ? "active skill" : "active skills"}
                </span>
                {uniqueProfiles.map((profile) => (
                  <a
                    key={profile}
                    href={`/u/${safeUsername}/${encodeURIComponent(profile)}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-flex items-center gap-1 rounded-md border border-cyan-500/25 bg-cyan-500/10 px-2.5 py-1 font-mono text-xs text-cyan-300 transition-colors hover:border-cyan-400/50"
                  >
                    <span>#{profile}</span>
                    <ArrowUpRight className="h-3 w-3 opacity-70" />
                  </a>
                ))}
              </div>
            </div>

            <CloneBrainButton username={user.username} skills={cloneableSkills} />
          </div>
        </section>

        <CopyLinksBar username={user.username} profiles={uniqueProfiles} />

        <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-6">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 pb-4">
            <div className="flex items-center gap-2">
              <FileText className="h-4 w-4 text-emerald-400" />
              <h2 className="font-mono text-sm font-semibold text-zinc-100">
                AGENTS.md
              </h2>
            </div>
            <span className="rounded border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
              Core engineering rules
            </span>
          </div>

          {user.brain.agentsMd.trim().length === 0 ? (
            <p className="mt-4 text-xs text-zinc-500">
              No AGENTS.md instructions defined yet.
            </p>
          ) : (
            <pre className="mt-4 max-h-96 overflow-auto whitespace-pre-wrap rounded-lg border border-zinc-800 bg-zinc-950 p-4 font-mono text-xs leading-6 text-zinc-200">
              {user.brain.agentsMd}
            </pre>
          )}
        </section>

        <section className="space-y-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <h2 className="text-lg font-semibold text-zinc-100">
                Active Skills
              </h2>
              <p className="mt-0.5 text-xs text-zinc-400">
                Enabled <code className="font-mono text-zinc-300">SKILL.md</code>{" "}
                modules compiled into this brain&apos;s public endpoints and MCP tools.
              </p>
            </div>
            <span className="rounded-full border border-zinc-800 bg-zinc-900 px-2.5 py-0.5 font-mono text-xs text-zinc-300">
              {parsedSkills.length}
            </span>
          </div>

          {parsedSkills.length === 0 ? (
            <div className="rounded-xl border border-dashed border-zinc-800 bg-zinc-900/20 p-8 text-center">
              <p className="text-sm text-zinc-400">
                No enabled skills in @{user.username}&apos;s brain yet.
              </p>
            </div>
          ) : (
            <div className="grid gap-4 md:grid-cols-2">
              {parsedSkills.map((skill) => {
                const safeSource = isSafeHttpUrl(skill.sourceUrl)
                  ? skill.sourceUrl
                  : null;

                return (
                  <article
                    key={skill.id}
                    className="flex flex-col justify-between rounded-xl border border-zinc-800 bg-zinc-900/40 p-5"
                  >
                    <div>
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <h3 className="truncate font-mono text-sm font-semibold text-emerald-300">
                            {skill.name}
                          </h3>
                          <p className="mt-1.5 text-xs leading-5 text-zinc-300">
                            {skill.description}
                          </p>
                        </div>

                        {safeSource && (
                          <a
                            href={safeSource}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex shrink-0 items-center gap-1 rounded border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-400 transition-colors hover:border-zinc-700 hover:text-cyan-300"
                          >
                            <span>Source</span>
                            <ExternalLink className="h-3 w-3" />
                          </a>
                        )}
                      </div>

                      {skill.profiles.length > 0 && (
                        <div className="mt-3 flex flex-wrap gap-1.5">
                          {skill.profiles.map((profile) => (
                            <span
                              key={profile}
                              className="rounded border border-zinc-800 bg-zinc-950 px-2 py-0.5 font-mono text-[10px] text-cyan-300"
                            >
                              {profile}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>

                    <details className="group mt-4 rounded-lg border border-zinc-800/80 bg-zinc-950/70">
                      <summary className="flex cursor-pointer list-none items-center justify-between px-3 py-2 font-mono text-[11px] text-zinc-400 transition-colors hover:text-zinc-200">
                        <span className="inline-flex items-center gap-1.5">
                          <ChevronRight className="h-3.5 w-3.5 transition-transform group-open:rotate-90" />
                          <span>View SKILL.md instructions</span>
                        </span>
                        <span className="text-zinc-600">
                          {skill.content.split(/\r?\n/).length} lines
                        </span>
                      </summary>
                      <pre className="max-h-72 overflow-auto whitespace-pre-wrap border-t border-zinc-800/80 p-3 font-mono text-xs leading-5 text-zinc-300">
                        {skill.content}
                      </pre>
                    </details>
                  </article>
                );
              })}
            </div>
          )}
        </section>
      </main>
    </div>
  );
}

export default function PublicProfilePage({ params }: PageProps) {
  return (
    <Suspense fallback={<ProfileSkeleton />}>
      <ProfileContent params={params} />
    </Suspense>
  );
}
