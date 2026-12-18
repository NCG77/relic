/** Brain fields consumed by the web Markdown bundle compilers. */
export interface CompilerBrain {
  agentsMd: string;
}

/** Skill fields consumed by {@link compileFullBrain}, {@link compileProfile}, and {@link compileLlmsTxt}. */
export interface CompilerSkill {
  name: string;
  description: string;
  content: string;
  profiles?: string[];
  profilesJson?: string;
  enabled?: boolean;
}

const MAX_LLMS_DESCRIPTION_LENGTH = 240;

function normalizeProfiles(skill: CompilerSkill): string[] {
  let raw: unknown[] = [];

  if (Array.isArray(skill.profiles)) {
    raw = skill.profiles;
  } else if (typeof skill.profilesJson === "string" && skill.profilesJson.trim().length > 0) {
    try {
      const parsed: unknown = JSON.parse(skill.profilesJson);
      if (Array.isArray(parsed)) {
        raw = parsed;
      }
    } catch {
      raw = [];
    }
  }

  const seen = new Set<string>();
  const normalized: string[] = [];

  for (const item of raw) {
    if (typeof item !== "string") continue;
    const trimmed = item.trim();
    if (trimmed.length === 0 || seen.has(trimmed)) continue;
    seen.add(trimmed);
    normalized.push(trimmed);
  }

  return normalized;
}

function filterEnabledSkills(skills: readonly CompilerSkill[]): CompilerSkill[] {
  return skills.filter((skill) => skill.enabled !== false);
}

function normalizeSingleLine(text: string): string {
  return text.trim().replace(/\s+/g, " ");
}

function truncateDescription(text: string): string {
  const compact = normalizeSingleLine(text);
  if (compact.length <= MAX_LLMS_DESCRIPTION_LENGTH) {
    return compact;
  }
  return `${compact.slice(0, MAX_LLMS_DESCRIPTION_LENGTH - 3).trimEnd()}...`;
}

function formatSkillSection(skill: CompilerSkill): string {
  const profiles = normalizeProfiles(skill);
  const description = normalizeSingleLine(skill.description);
  const content = skill.content.trim();

  const lines = [
    "---",
    "",
    `## Skill: \`${skill.name}\``,
    "",
    `> **Description:** ${description}`,
  ];

  if (profiles.length > 0) {
    lines.push(`> **Profiles:** ${profiles.join(", ")}`);
  }

  if (content.length > 0) {
    lines.push("", content);
  }

  return lines.join("\n");
}

function compileBundle(brain: CompilerBrain, skills: readonly CompilerSkill[]): string {
  const sections: string[] = [];
  const agentsMd = brain.agentsMd.trim();

  if (agentsMd.length > 0) {
    sections.push(agentsMd);
  }

  for (const skill of skills) {
    sections.push(formatSkillSection(skill));
  }

  if (sections.length === 0) {
    return "";
  }

  return `${sections.join("\n\n")}\n`;
}

/**
 * Compiles `AGENTS.md` and all enabled skills (`enabled !== false`) into a single Markdown document.
 */
export function compileFullBrain(
  brain: CompilerBrain,
  skills: readonly CompilerSkill[]
): string {
  return compileBundle(brain, filterEnabledSkills(skills));
}

/**
 * Compiles `AGENTS.md` and enabled skills matching `profile` into Markdown.
 * Returns `null` when `profile` is blank or no enabled skill includes it.
 */
export function compileProfile(
  brain: CompilerBrain,
  skills: readonly CompilerSkill[],
  profile: string
): string | null {
  const target = profile.trim();
  if (target.length === 0) {
    return null;
  }

  const matchingSkills = filterEnabledSkills(skills).filter((skill) =>
    normalizeProfiles(skill).includes(target)
  );

  if (matchingSkills.length === 0) {
    return null;
  }

  return compileBundle(brain, matchingSkills);
}

/**
 * Generates an `llms.txt` index linking `/u/<username>/full`, enabled skills, and sorted profile endpoints.
 */
export function compileLlmsTxt(
  username: string,
  baseUrl: string,
  skills: readonly CompilerSkill[]
): string {
  const origin = baseUrl.replace(/\/+$/, "");
  const encodedUser = encodeURIComponent(username);
  const fullUrl = `${origin}/u/${encodedUser}/full`;
  const enabledSkills = filterEnabledSkills(skills);

  const distinctProfiles = new Set<string>();
  const skillLines: string[] = [];

  for (const skill of enabledSkills) {
    const profiles = normalizeProfiles(skill);
    for (const profile of profiles) {
      distinctProfiles.add(profile);
    }

    const description = truncateDescription(skill.description);
    const profileSuffix = profiles.length > 0 ? ` (profiles: ${profiles.join(", ")})` : "";
    const skillUrl = `${fullUrl}#skill-${encodeURIComponent(skill.name)}`;
    skillLines.push(`- [${skill.name}](${skillUrl}): ${description}${profileSuffix}`);
  }

  const sortedProfiles = Array.from(distinctProfiles).sort((a, b) => a.localeCompare(b));
  const profileLines = sortedProfiles.map(
    (profile) =>
      `- [${profile}](${origin}/u/${encodedUser}/${encodeURIComponent(profile)}): Compiled instructions for the ${profile} profile`
  );

  const output: string[] = [
    `# ${username} — Relic Brain`,
    "",
    "> Portable AI engineering instructions and modular skills.",
    "",
    "## Brain",
    "",
    `- [full](${fullUrl}): Complete AGENTS.md and all enabled skills`,
    "",
    "## Skills",
    "",
    ...(skillLines.length > 0 ? skillLines : ["- No enabled skills."]),
    "",
    "## Profiles",
    "",
    ...(profileLines.length > 0 ? profileLines : ["- No profiles defined."]),
    "",
  ];

  return output.join("\n");
}
