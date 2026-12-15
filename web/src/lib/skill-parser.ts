import matter from "gray-matter";
import { z } from "zod";

export const SKILL_NAME_REGEX = /^[a-z0-9]+(-[a-z0-9]+)*$/;

export const skillFrontmatterSchema = z.object({
  name: z
    .string({ error: "Skill name must be a string" })
    .min(1, "Skill name must be at least 1 character")
    .max(64, "Skill name must be at most 64 characters")
    .regex(
      SKILL_NAME_REGEX,
      "Skill name must be lowercase alphanumeric with single hyphens only (no leading, trailing, or consecutive hyphens)"
    ),
  description: z
    .string({ error: "Skill description must be a string" })
    .refine((val) => val.trim().length > 0, {
      message: "Skill description must be non-empty",
    })
    .refine((val) => val.length <= 1024, {
      message: "Skill description must be at most 1024 characters",
    }),
  license: z.string().min(1, "License cannot be empty if provided").optional(),
  profiles: z
    .array(z.string().min(1, "Profile entries must be non-empty strings"))
    .optional(),
  "disable-model-invocation": z.boolean().optional(),
});

export type SkillFrontmatter = z.infer<typeof skillFrontmatterSchema>;

export interface ParsedSkill {
  name: string;
  description: string;
  license?: string;
  profiles: string[];
  disableModelInvocation: boolean;
  body: string;
  frontmatter: SkillFrontmatter;
}

export interface ParseSkillOptions {
  expectedFolderName?: string;
}

export type SafeParseSkillResult =
  | { success: true; data: ParsedSkill }
  | { success: false; error: string; issues?: z.ZodIssue[] };

export class SkillParseError extends Error {
  public readonly issues?: z.ZodIssue[];

  constructor(message: string, issues?: z.ZodIssue[]) {
    super(message);
    this.name = "SkillParseError";
    this.issues = issues;
  }
}

/**
 * Parses and validates a raw `SKILL.md` string against the Agent Skills Spec
 * without throwing on validation failures.
 */
export function safeParseSkillMd(
  rawMarkdown: string,
  options: ParseSkillOptions = {}
): SafeParseSkillResult {
  if (typeof rawMarkdown !== "string" || rawMarkdown.trim().length === 0) {
    return { success: false, error: "SKILL.md content must be a non-empty string" };
  }

  let parsedMatter: matter.GrayMatterFile<string>;
  try {
    parsedMatter = matter(rawMarkdown);
  } catch (err) {
    const message = err instanceof Error ? err.message : "Invalid YAML frontmatter";
    return { success: false, error: `Failed to parse SKILL.md frontmatter: ${message}` };
  }

  if (
    !parsedMatter.data ||
    typeof parsedMatter.data !== "object" ||
    Object.keys(parsedMatter.data).length === 0
  ) {
    return {
      success: false,
      error: "SKILL.md must include YAML frontmatter delimited by ---",
    };
  }

  const frontmatterResult = skillFrontmatterSchema.safeParse(parsedMatter.data);
  if (!frontmatterResult.success) {
    const formatted = frontmatterResult.error.issues
      .map((issue) => `${issue.path.join(".") || "frontmatter"}: ${issue.message}`)
      .join("; ");
    return {
      success: false,
      error: `Invalid skill frontmatter: ${formatted}`,
      issues: frontmatterResult.error.issues,
    };
  }

  const fm = frontmatterResult.data;

  if (options.expectedFolderName !== undefined && fm.name !== options.expectedFolderName) {
    return {
      success: false,
      error: `Skill name "${fm.name}" does not match parent folder name "${options.expectedFolderName}"`,
    };
  }

  const body = parsedMatter.content.trim();
  if (body.length === 0) {
    return {
      success: false,
      error: "SKILL.md must contain a non-empty markdown body after frontmatter",
    };
  }

  return {
    success: true,
    data: {
      name: fm.name,
      description: fm.description.trim(),
      license: fm.license,
      profiles: fm.profiles ?? [],
      disableModelInvocation: fm["disable-model-invocation"] ?? false,
      body,
      frontmatter: fm,
    },
  };
}

/**
 * Parses and validates a raw `SKILL.md` string against the Agent Skills Spec.
 * Throws {@link SkillParseError} if frontmatter, folder-name matching, or body validation fails.
 */
export function parseSkillMd(
  rawMarkdown: string,
  options: ParseSkillOptions = {}
): ParsedSkill {
  const result = safeParseSkillMd(rawMarkdown, options);
  if (!result.success) {
    throw new SkillParseError(result.error, result.issues);
  }
  return result.data;
}
