import { NextResponse } from "next/server";
import { prisma } from "@/lib/db";
import { safeParseSkillMd } from "@/lib/skill-parser";
import {
  buildRawSkillMarkdown,
  getActiveBrain,
  readJsonBody,
  toBrainDTO,
  toSkillDTO,
} from "../_lib/brain";

/**
 * Returns the active brain (`AGENTS.md`) and its skills sorted alphabetically by `name`.
 */
export async function GET() {
  const brainResult = await getActiveBrain();
  if (!brainResult.ok) {
    return brainResult.response;
  }

  const skills = await prisma.skill.findMany({
    where: { brainId: brainResult.brain.id },
    orderBy: { name: "asc" },
  });

  return NextResponse.json({
    brain: toBrainDTO(brainResult.brain),
    skills: skills.map(toSkillDTO),
  });
}

/**
 * Validates and creates a new skill in the active brain from `rawMarkdown` or structured fields.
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

  let rawMarkdown: string;
  if (body.rawMarkdown !== undefined) {
    if (typeof body.rawMarkdown !== "string") {
      return NextResponse.json({ error: "rawMarkdown must be a string" }, { status: 400 });
    }
    rawMarkdown = body.rawMarkdown;
  } else {
    const built = buildRawSkillMarkdown({
      name: body.name,
      description: body.description,
      content: body.content,
      profiles: body.profiles,
    });
    if (!built.ok) {
      return NextResponse.json({ error: built.error }, { status: 400 });
    }
    rawMarkdown = built.rawMarkdown;
  }

  const parsed = safeParseSkillMd(rawMarkdown);
  if (!parsed.success) {
    return NextResponse.json({ error: parsed.error }, { status: 400 });
  }

  if (body.enabled !== undefined && typeof body.enabled !== "boolean") {
    return NextResponse.json({ error: "enabled must be a boolean" }, { status: 400 });
  }
  if (
    body.sourceUrl !== undefined &&
    body.sourceUrl !== null &&
    typeof body.sourceUrl !== "string"
  ) {
    return NextResponse.json({ error: "sourceUrl must be a string or null" }, { status: 400 });
  }

  const existing = await prisma.skill.findUnique({
    where: {
      brainId_name: {
        brainId: brainResult.brain.id,
        name: parsed.data.name,
      },
    },
  });

  if (existing) {
    return NextResponse.json(
      { error: "A skill with this name already exists" },
      { status: 409 }
    );
  }

  const created = await prisma.skill.create({
    data: {
      brainId: brainResult.brain.id,
      name: parsed.data.name,
      description: parsed.data.description,
      content: parsed.data.body,
      profilesJson: JSON.stringify(parsed.data.profiles),
      enabled: body.enabled ?? true,
      sourceUrl: body.sourceUrl ?? null,
    },
  });

  return NextResponse.json({ skill: toSkillDTO(created) }, { status: 201 });
}

/**
 * Updates the active brain's `AGENTS.md` content.
 */
export async function PATCH(request: Request) {
  const brainResult = await getActiveBrain();
  if (!brainResult.ok) {
    return brainResult.response;
  }

  const bodyResult = await readJsonBody(request);
  if (!bodyResult.ok) {
    return bodyResult.response;
  }

  const { agentsMd } = bodyResult.data;
  if (typeof agentsMd !== "string") {
    return NextResponse.json({ error: "agentsMd must be a string" }, { status: 400 });
  }

  const updated = await prisma.brain.update({
    where: { id: brainResult.brain.id },
    data: { agentsMd },
  });

  return NextResponse.json({ brain: toBrainDTO(updated) });
}
