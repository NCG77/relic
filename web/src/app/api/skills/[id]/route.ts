import type { Prisma } from "@prisma/client";
import { NextResponse } from "next/server";
import { prisma } from "@/lib/db";
import { safeParseSkillMd } from "@/lib/skill-parser";
import {
  buildRawSkillMarkdown,
  getActiveBrain,
  parseProfilesJson,
  readJsonBody,
  toSkillDTO,
} from "../../_lib/brain";

interface RouteContext {
  params: Promise<{ id: string }>;
}

/**
 * Updates a skill's markdown/frontmatter fields, `enabled` state, or `sourceUrl` within the active brain.
 */
export async function PATCH(request: Request, { params }: RouteContext) {
  const { id } = await params;

  const brainResult = await getActiveBrain();
  if (!brainResult.ok) {
    return brainResult.response;
  }

  const existing = await prisma.skill.findFirst({
    where: { id, brainId: brainResult.brain.id },
  });
  if (!existing) {
    return NextResponse.json({ error: "Skill not found" }, { status: 404 });
  }

  const bodyResult = await readJsonBody(request);
  if (!bodyResult.ok) {
    return bodyResult.response;
  }
  const body = bodyResult.data;

  const updateData: Prisma.SkillUpdateInput = {};

  const hasSkillPayload =
    body.rawMarkdown !== undefined ||
    body.name !== undefined ||
    body.description !== undefined ||
    body.content !== undefined ||
    body.profiles !== undefined;

  if (hasSkillPayload) {
    let rawMarkdown: string;
    if (body.rawMarkdown !== undefined) {
      if (typeof body.rawMarkdown !== "string") {
        return NextResponse.json({ error: "rawMarkdown must be a string" }, { status: 400 });
      }
      rawMarkdown = body.rawMarkdown;
    } else {
      const built = buildRawSkillMarkdown({
        name: body.name !== undefined ? body.name : existing.name,
        description: body.description !== undefined ? body.description : existing.description,
        content: body.content !== undefined ? body.content : existing.content,
        profiles:
          body.profiles !== undefined
            ? body.profiles
            : parseProfilesJson(existing.profilesJson),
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

    if (parsed.data.name !== existing.name) {
      const conflict = await prisma.skill.findUnique({
        where: {
          brainId_name: {
            brainId: brainResult.brain.id,
            name: parsed.data.name,
          },
        },
      });
      if (conflict) {
        return NextResponse.json(
          { error: "A skill with this name already exists" },
          { status: 409 }
        );
      }
    }

    updateData.name = parsed.data.name;
    updateData.description = parsed.data.description;
    updateData.content = parsed.data.body;
    updateData.profilesJson = JSON.stringify(parsed.data.profiles);
  }

  if (body.enabled !== undefined) {
    if (typeof body.enabled !== "boolean") {
      return NextResponse.json({ error: "enabled must be a boolean" }, { status: 400 });
    }
    updateData.enabled = body.enabled;
  }

  if (body.sourceUrl !== undefined) {
    if (body.sourceUrl !== null && typeof body.sourceUrl !== "string") {
      return NextResponse.json({ error: "sourceUrl must be a string or null" }, { status: 400 });
    }
    updateData.sourceUrl = body.sourceUrl;
  }

  if (Object.keys(updateData).length === 0) {
    return NextResponse.json(
      { error: "No valid fields provided for update" },
      { status: 400 }
    );
  }

  const updated = await prisma.skill.update({
    where: { id: existing.id },
    data: updateData,
  });

  return NextResponse.json({ skill: toSkillDTO(updated) });
}

/**
 * Deletes a skill by `id` from the active brain and returns `{ deletedId }`.
 */
export async function DELETE(_request: Request, { params }: RouteContext) {
  const { id } = await params;

  const brainResult = await getActiveBrain();
  if (!brainResult.ok) {
    return brainResult.response;
  }

  const existing = await prisma.skill.findFirst({
    where: { id, brainId: brainResult.brain.id },
  });
  if (!existing) {
    return NextResponse.json({ error: "Skill not found" }, { status: 404 });
  }

  await prisma.skill.delete({ where: { id: existing.id } });

  return NextResponse.json({ deletedId: id });
}
