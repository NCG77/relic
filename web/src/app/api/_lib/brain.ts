import type { Brain, Skill } from "@prisma/client";
import matter from "gray-matter";
import { NextResponse } from "next/server";
import { prisma } from "@/lib/db";

/** Default username resolved by single-tenant Day 2 API routes. */
export const DEFAULT_USERNAME = "ncg77";

/** Serialized skill payload returned by `/api/skills` and `/api/import`. */
export interface SkillDTO {
  id: string;
  brainId: string;
  name: string;
  description: string;
  content: string;
  profiles: string[];
  profilesJson: string;
  enabled: boolean;
  sourceUrl: string | null;
  updatedAt: string;
}

/** Serialized brain payload returned by `/api/skills`. */
export interface BrainDTO {
  id: string;
  username: string;
  agentsMd: string;
  updatedAt: string;
}

/** Parses a JSON-encoded `profilesJson` column into a string array, returning `[]` on invalid input. */
export function parseProfilesJson(profilesJson: string): string[] {
  try {
    const parsed: unknown = JSON.parse(profilesJson);
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed.filter((item): item is string => typeof item === "string");
  } catch {
    return [];
  }
}

/** Maps a Prisma `Skill` record to its API {@link SkillDTO} representation. */
export function toSkillDTO(skill: Skill): SkillDTO {
  return {
    id: skill.id,
    brainId: skill.brainId,
    name: skill.name,
    description: skill.description,
    content: skill.content,
    profiles: parseProfilesJson(skill.profilesJson),
    profilesJson: skill.profilesJson,
    enabled: skill.enabled,
    sourceUrl: skill.sourceUrl,
    updatedAt: skill.updatedAt.toISOString(),
  };
}

/** Maps a Prisma `Brain` record to its API {@link BrainDTO} representation. */
export function toBrainDTO(brain: Brain): BrainDTO {
  return {
    id: brain.id,
    username: DEFAULT_USERNAME,
    agentsMd: brain.agentsMd,
    updatedAt: brain.updatedAt.toISOString(),
  };
}

/**
 * Fetches the active `Brain` for {@link DEFAULT_USERNAME}, creating an empty brain if the user exists without one.
 * Returns a `404` JSON response when the default user has not been seeded.
 */
export async function getActiveBrain(): Promise<
  | { ok: true; brain: Brain }
  | { ok: false; response: NextResponse<{ error: string }> }
> {
  const user = await prisma.user.findUnique({
    where: { username: DEFAULT_USERNAME },
    include: { brain: true },
  });

  if (!user) {
    return {
      ok: false,
      response: NextResponse.json(
        { error: "Default user ncg77 not found. Run prisma db seed." },
        { status: 404 }
      ),
    };
  }

  if (user.brain) {
    return { ok: true, brain: user.brain };
  }

  const createdBrain = await prisma.brain.create({
    data: {
      userId: user.id,
      agentsMd: "",
    },
  });

  return { ok: true, brain: createdBrain };
}

/** Parses an HTTP request body as a non-array JSON object, returning a `400` response on failure. */
export async function readJsonBody(
  request: Request
): Promise<
  | { ok: true; data: Record<string, unknown> }
  | { ok: false; response: NextResponse<{ error: string }> }
> {
  let raw: unknown;
  try {
    raw = await request.json();
  } catch {
    return {
      ok: false,
      response: NextResponse.json({ error: "Invalid JSON request body" }, { status: 400 }),
    };
  }

  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return {
      ok: false,
      response: NextResponse.json({ error: "Request body must be a JSON object" }, { status: 400 }),
    };
  }

  return { ok: true, data: raw as Record<string, unknown> };
}

/** Serializes structured skill fields into YAML-frontmatter `SKILL.md` markdown via `gray-matter`. */
export function buildRawSkillMarkdown(fields: {
  name?: unknown;
  description?: unknown;
  content?: unknown;
  profiles?: unknown;
}): { ok: true; rawMarkdown: string } | { ok: false; error: string } {
  const frontmatter: Record<string, unknown> = {};
  if (fields.name !== undefined) {
    frontmatter.name = fields.name;
  }
  if (fields.description !== undefined) {
    frontmatter.description = fields.description;
  }
  if (Array.isArray(fields.profiles)) {
    if (fields.profiles.length > 0) {
      frontmatter.profiles = fields.profiles;
    }
  } else if (fields.profiles !== undefined) {
    frontmatter.profiles = fields.profiles;
  }

  const content = typeof fields.content === "string" ? fields.content : "";

  try {
    return { ok: true, rawMarkdown: matter.stringify(content, frontmatter) };
  } catch (err) {
    const message = err instanceof Error ? err.message : "Failed to serialize skill frontmatter";
    return { ok: false, error: message };
  }
}
