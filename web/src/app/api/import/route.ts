import matter from "gray-matter";
import { NextResponse } from "next/server";
import { prisma } from "@/lib/db";
import { safeParseSkillMd } from "@/lib/skill-parser";
import { getActiveBrain, readJsonBody, toSkillDTO } from "../_lib/brain";

/** Validation preview for a single `SKILL.md` discovered from GitHub. */
export interface ImportedSkillPreview {
  name: string;
  description: string;
  profiles: string[];
  body: string;
  rawMarkdown: string;
  path: string;
  sourceUrl: string;
  valid: boolean;
  error?: string;
  alreadyExists: boolean;
}

type GitHubTarget =
  | {
      kind: "repo";
      owner: string;
      repo: string;
      branch?: string;
      subpath?: string;
    }
  | {
      kind: "file";
      owner: string;
      repo: string;
      branch: string;
      path: string;
      rawUrl: string;
      sourceUrl: string;
    };

interface GitHubTreeEntry {
  path: string;
  type: string;
}

class GitHubFetchError extends Error {
  public readonly status: number;

  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

const OWNER_REPO_SHORTHAND = /^([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+)$/;
const SKILL_MD_PATH_REGEX = /(^|\/)SKILL\.md$/;
const MAX_FETCH_CONCURRENCY = 8;

function parseGitHubTarget(rawInput: string): GitHubTarget | null {
  const input = rawInput.trim().replace(/\/+$/, "");
  if (!input) {
    return null;
  }

  const shorthand = OWNER_REPO_SHORTHAND.exec(input);
  if (shorthand) {
    return {
      kind: "repo",
      owner: shorthand[1],
      repo: shorthand[2].replace(/\.git$/, ""),
    };
  }

  let parsed: URL;
  try {
    parsed = new URL(input);
  } catch {
    return null;
  }

  if (parsed.protocol !== "https:" && parsed.protocol !== "http:") {
    return null;
  }

  const host = parsed.hostname.toLowerCase();
  const segments = parsed.pathname.split("/").filter(Boolean);

  if (host === "raw.githubusercontent.com") {
    if (segments.length < 4) {
      return null;
    }
    const [owner, repo] = segments;
    let branch = segments[2];
    let pathStartIndex = 3;

    if (segments[2] === "refs" && segments[3] === "heads" && segments.length >= 6) {
      branch = segments[4];
      pathStartIndex = 5;
    }

    const filePath = segments.slice(pathStartIndex).join("/");
    if (!filePath) {
      return null;
    }

    return {
      kind: "file",
      owner,
      repo,
      branch,
      path: filePath,
      rawUrl: `https://raw.githubusercontent.com/${owner}/${repo}/${branch}/${filePath}`,
      sourceUrl: input,
    };
  }

  if (host === "github.com" || host === "www.github.com") {
    if (segments.length < 2) {
      return null;
    }
    const owner = segments[0];
    const repo = segments[1].replace(/\.git$/, "");

    if (segments.length === 2) {
      return { kind: "repo", owner, repo };
    }

    if (segments[2] === "tree" && segments.length >= 4) {
      const branch = segments[3];
      const subpath = segments.slice(4).join("/");
      return {
        kind: "repo",
        owner,
        repo,
        branch,
        subpath: subpath || undefined,
      };
    }

    if (segments[2] === "blob" && segments.length >= 5) {
      const branch = segments[3];
      const filePath = segments.slice(4).join("/");
      return {
        kind: "file",
        owner,
        repo,
        branch,
        path: filePath,
        rawUrl: `https://raw.githubusercontent.com/${owner}/${repo}/${branch}/${filePath}`,
        sourceUrl: `https://github.com/${owner}/${repo}/blob/${branch}/${filePath}`,
      };
    }
  }

  return null;
}

function buildGitHubHeaders(isApi: boolean): Record<string, string> {
  const headers: Record<string, string> = {
    "User-Agent": "Relic-Importer",
  };
  if (isApi) {
    headers.Accept = "application/vnd.github+json";
  }
  if (process.env.GITHUB_TOKEN) {
    headers.Authorization = `Bearer ${process.env.GITHUB_TOKEN}`;
  }
  return headers;
}

async function fetchGitHubJson<T>(url: string): Promise<T> {
  const response = await fetch(url, {
    headers: buildGitHubHeaders(true),
    cache: "no-store",
  });

  if (!response.ok) {
    let detail = response.statusText;
    try {
      const errBody = (await response.json()) as { message?: string };
      if (errBody?.message) {
        detail = errBody.message;
      }
    } catch {
      // Ignore JSON parse errors on non-JSON upstream responses.
    }

    if (response.status === 404) {
      throw new GitHubFetchError(`GitHub resource not found (${detail})`, 404);
    }
    if (response.status === 403 || response.status === 429) {
      throw new GitHubFetchError(`GitHub rate limit or access error: ${detail}`, 502);
    }
    throw new GitHubFetchError(`GitHub API error (${response.status}): ${detail}`, 502);
  }

  return (await response.json()) as T;
}

async function fetchRawText(url: string): Promise<string> {
  const response = await fetch(url, {
    headers: buildGitHubHeaders(false),
    cache: "no-store",
  });

  if (!response.ok) {
    if (response.status === 404) {
      throw new GitHubFetchError(`File not found at ${url}`, 404);
    }
    throw new GitHubFetchError(
      `Failed to fetch raw file (${response.status} ${response.statusText})`,
      502
    );
  }

  return response.text();
}

async function mapWithConcurrency<T, R>(
  items: T[],
  concurrency: number,
  mapper: (item: T) => Promise<R>
): Promise<R[]> {
  const results = new Array<R>(items.length);
  let nextIndex = 0;

  async function worker() {
    while (nextIndex < items.length) {
      const current = nextIndex++;
      results[current] = await mapper(items[current]);
    }
  }

  const workerCount = Math.min(concurrency, items.length);
  await Promise.all(Array.from({ length: workerCount }, () => worker()));
  return results;
}

function getParentFolderName(filePath: string): string | undefined {
  const segments = filePath.split("/").filter(Boolean);
  if (segments.length < 2) {
    return undefined;
  }
  return segments[segments.length - 2] || undefined;
}

function extractFallbackPreviewFields(
  rawMarkdown: string,
  filePath: string,
  parentFolder?: string
): { name: string; description: string; profiles: string[]; body: string } {
  try {
    const parsed = matter(rawMarkdown);
    const data = (parsed.data ?? {}) as Record<string, unknown>;
    return {
      name: typeof data.name === "string" && data.name.trim() ? data.name.trim() : parentFolder ?? filePath,
      description: typeof data.description === "string" ? data.description.trim() : "",
      profiles: Array.isArray(data.profiles)
        ? data.profiles.filter((p): p is string => typeof p === "string")
        : [],
      body: parsed.content.trim(),
    };
  } catch {
    return {
      name: parentFolder ?? filePath,
      description: "",
      profiles: [],
      body: "",
    };
  }
}

function buildPreview(
  rawMarkdown: string,
  filePath: string,
  sourceUrl: string,
  existingNames: Set<string>
): ImportedSkillPreview {
  const parentFolder = getParentFolderName(filePath);
  const parsed = safeParseSkillMd(
    rawMarkdown,
    parentFolder ? { expectedFolderName: parentFolder } : {}
  );

  if (parsed.success) {
    return {
      name: parsed.data.name,
      description: parsed.data.description,
      profiles: parsed.data.profiles,
      body: parsed.data.body,
      rawMarkdown,
      path: filePath,
      sourceUrl,
      valid: true,
      alreadyExists: existingNames.has(parsed.data.name),
    };
  }

  const fallback = extractFallbackPreviewFields(rawMarkdown, filePath, parentFolder);
  return {
    name: fallback.name,
    description: fallback.description,
    profiles: fallback.profiles,
    body: fallback.body,
    rawMarkdown,
    path: filePath,
    sourceUrl,
    valid: false,
    error: parsed.error,
    alreadyExists: existingNames.has(fallback.name),
  };
}

/**
 * Discovers and validates `SKILL.md` files from a GitHub repo or file URL,
 * optionally upserting selected valid skills when `commit=true` is passed.
 */
export async function POST(request: Request) {
  const brainResult = await getActiveBrain();
  if (!brainResult.ok) {
    return brainResult.response;
  }

  const bodyResult = await readJsonBody(request);
  if (!bodyResult.ok) {
    return bodyResult.response;
  }
  const body = bodyResult.data;

  if (typeof body.url !== "string" || body.url.trim().length === 0) {
    return NextResponse.json({ error: "url must be a non-empty string" }, { status: 400 });
  }

  const requestUrl = new URL(request.url);
  const commit = requestUrl.searchParams.get("commit") === "true" || body.commit === true;

  let selectedNames: string[] | undefined;
  if (body.selectedNames !== undefined) {
    if (
      !Array.isArray(body.selectedNames) ||
      !body.selectedNames.every((item) => typeof item === "string")
    ) {
      return NextResponse.json(
        { error: "selectedNames must be an array of strings" },
        { status: 400 }
      );
    }
    selectedNames = body.selectedNames;
    if (commit && selectedNames.length === 0) {
      return NextResponse.json(
        { error: "selectedNames cannot be empty when committing" },
        { status: 400 }
      );
    }
  }

  const target = parseGitHubTarget(body.url);
  if (!target) {
    return NextResponse.json(
      {
        error:
          "Unsupported GitHub URL. Provide owner/repo, a github.com repo/tree/blob URL, or a raw.githubusercontent.com URL.",
      },
      { status: 400 }
    );
  }

  const existingSkills = await prisma.skill.findMany({
    where: { brainId: brainResult.brain.id },
    select: { name: true },
  });
  const existingNames = new Set(existingSkills.map((s) => s.name));

  let previews: ImportedSkillPreview[];

  try {
    if (target.kind === "file") {
      const rawMarkdown = await fetchRawText(target.rawUrl);
      previews = [buildPreview(rawMarkdown, target.path, target.sourceUrl, existingNames)];
    } else {
      let branch = target.branch;
      if (!branch) {
        const repoMeta = await fetchGitHubJson<{ default_branch?: string }>(
          `https://api.github.com/repos/${target.owner}/${target.repo}`
        );
        branch = repoMeta.default_branch || "main";
      }

      const treeData = await fetchGitHubJson<{ tree?: GitHubTreeEntry[] }>(
        `https://api.github.com/repos/${target.owner}/${target.repo}/git/trees/${encodeURIComponent(
          branch
        )}?recursive=1`
      );

      const cleanSubpath = target.subpath ? target.subpath.replace(/^\/+|\/+$/g, "") : "";
      const subpathPrefix = cleanSubpath ? `${cleanSubpath}/` : "";

      const skillEntries = (treeData.tree ?? []).filter((entry) => {
        if (entry.type !== "blob" || !SKILL_MD_PATH_REGEX.test(entry.path)) {
          return false;
        }
        if (!cleanSubpath) {
          return true;
        }
        return entry.path === cleanSubpath || entry.path.startsWith(subpathPrefix);
      });

      previews = await mapWithConcurrency(
        skillEntries,
        MAX_FETCH_CONCURRENCY,
        async (entry) => {
          const encodedPath = entry.path
            .split("/")
            .map((segment) => encodeURIComponent(segment))
            .join("/");
          const rawUrl = `https://raw.githubusercontent.com/${target.owner}/${target.repo}/${encodeURIComponent(
            branch!
          )}/${encodedPath}`;
          const sourceUrl = `https://github.com/${target.owner}/${target.repo}/blob/${branch!}/${entry.path}`;
          const rawMarkdown = await fetchRawText(rawUrl);
          return buildPreview(rawMarkdown, entry.path, sourceUrl, existingNames);
        }
      );
    }
  } catch (err) {
    if (err instanceof GitHubFetchError) {
      return NextResponse.json({ error: err.message }, { status: err.status });
    }
    const message = err instanceof Error ? err.message : "Failed to import from GitHub";
    return NextResponse.json({ error: message }, { status: 502 });
  }

  if (!commit) {
    return NextResponse.json({
      url: body.url,
      skills: previews,
    });
  }

  const validSkills = previews.filter((skill) => skill.valid);
  const selectedSet = selectedNames ? new Set(selectedNames) : null;
  const toCommit = selectedSet
    ? validSkills.filter((skill) => selectedSet.has(skill.name))
    : validSkills;

  if (toCommit.length === 0) {
    return NextResponse.json(
      { error: "No valid skills matched for import" },
      { status: 400 }
    );
  }

  const uniqueByName = new Map<string, ImportedSkillPreview>();
  for (const skill of toCommit) {
    uniqueByName.set(skill.name, skill);
  }

  const upserted = await prisma.$transaction(
    Array.from(uniqueByName.values()).map((skill) =>
      prisma.skill.upsert({
        where: {
          brainId_name: {
            brainId: brainResult.brain.id,
            name: skill.name,
          },
        },
        update: {
          description: skill.description,
          content: skill.body,
          profilesJson: JSON.stringify(skill.profiles),
          enabled: true,
          sourceUrl: skill.sourceUrl,
        },
        create: {
          brainId: brainResult.brain.id,
          name: skill.name,
          description: skill.description,
          content: skill.body,
          profilesJson: JSON.stringify(skill.profiles),
          enabled: true,
          sourceUrl: skill.sourceUrl,
        },
      })
    )
  );

  return NextResponse.json({
    imported: upserted.map(toSkillDTO),
    count: upserted.length,
  });
}
