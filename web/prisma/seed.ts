import fs from "node:fs/promises";
import path from "node:path";
import { PrismaClient } from "@prisma/client";
import { parseSkillMd } from "../src/lib/skill-parser";

const prisma = new PrismaClient();

async function resolveStarterBrainDir(): Promise<string> {
  const candidates = [
    path.resolve(process.cwd(), "../starter-brain"),
    path.resolve(process.cwd(), "starter-brain"),
  ];

  for (const candidate of candidates) {
    try {
      const stat = await fs.stat(candidate);
      if (stat.isDirectory()) {
        return candidate;
      }
    } catch {
      continue;
    }
  }

  throw new Error(
    `Could not locate starter-brain directory. Checked: ${candidates.join(", ")}`
  );
}

async function main() {
  const starterBrainDir = await resolveStarterBrainDir();
  const agentsMdPath = path.join(starterBrainDir, "AGENTS.md");
  const skillsRootDir = path.join(starterBrainDir, "skills");

  const agentsMd = await fs.readFile(agentsMdPath, "utf-8");

  const entries = await fs.readdir(skillsRootDir, { withFileTypes: true });
  const skillDirs = entries.filter((entry) => entry.isDirectory());

  const parsedSkills = [];
  for (const dir of skillDirs) {
    const skillMdPath = path.join(skillsRootDir, dir.name, "SKILL.md");
    const rawSkillMd = await fs.readFile(skillMdPath, "utf-8");
    const parsed = parseSkillMd(rawSkillMd, { expectedFolderName: dir.name });
    parsedSkills.push(parsed);
  }

  const user = await prisma.user.upsert({
    where: { username: "ncg77" },
    update: { name: "NCG77" },
    create: {
      username: "ncg77",
      name: "NCG77",
    },
  });

  const brain = await prisma.brain.upsert({
    where: { userId: user.id },
    update: { agentsMd },
    create: {
      userId: user.id,
      agentsMd,
    },
  });

  for (const skill of parsedSkills) {
    await prisma.skill.upsert({
      where: {
        brainId_name: {
          brainId: brain.id,
          name: skill.name,
        },
      },
      update: {
        description: skill.description,
        content: skill.body,
        profilesJson: JSON.stringify(skill.profiles),
        enabled: true,
      },
      create: {
        brainId: brain.id,
        name: skill.name,
        description: skill.description,
        content: skill.body,
        profilesJson: JSON.stringify(skill.profiles),
        enabled: true,
        sourceUrl: null,
      },
    });
  }

  console.log(
    `Seeded user "${user.username}" (${user.name}), brain ${brain.id}, and ${parsedSkills.length} skills: ${parsedSkills
      .map((s) => s.name)
      .join(", ")}`
  );
}

main()
  .catch((error) => {
    console.error("Error seeding database:", error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });
