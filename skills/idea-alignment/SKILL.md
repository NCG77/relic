---
name: idea-alignment
description: Mirror back a rough idea or brain-dump in plain English, surface assumptions and open questions, and get explicit confirmation before planning or writing code. Use whenever the user shares an unstructured idea, new feature thought, or project concept.
profiles:
  - core
  - planning
  - docs
---

# Idea Alignment

Stop before planning or writing code. Make sure you and the user picture the exact same thing before building anything.

## When to Trigger

- The user dumps a rough idea, half-formed feature request, or brainstorm.
- Goals, scope, constraints, or user flow feel ambiguous or open to interpretation.
- You catch yourself making assumptions about what the user actually wants.

## Alignment Loop

1. **Read & Distill (Do Not Code Yet)**: Pull out the core problem, intended user, desired outcome, and any constraints the user already mentioned.
2. **Play It Back in Plain English**: Respond concisely using the structure below — no jargon, no bloated feature lists.
3. **Surface Assumptions & Gaps**: Explicitly call out anything you had to guess (storage, UI, auth, CLI vs web, scope boundaries) and ask at most 3 focused questions to resolve the biggest unknowns.
4. **Wait for Confirmation**: Do not create files, scaffold repos, or write code until the user confirms ("yes", "looks right", or gives corrections).
5. **Re-confirm After Changes**: If the user corrects or pivots a major point, briefly play back the updated understanding once before moving to planning or implementation.

## Playback Format

```markdown
## Here's what I understand
- **Goal**: <one plain-English sentence on what problem this solves>
- **How it works**: <2–4 short steps from the user's perspective>
- **In scope**: <what we're building first>
- **Out of scope (for now)**: <what we're intentionally skipping>

## Assumptions I'm making
- <assumption 1>
- <assumption 2>

## Quick questions before we start
1. <highest-impact question + recommended default>
2. <next question if needed>

Does this match what you have in mind?
```

## Rules

- Keep it short and easy to scan — the user should be able to verify or correct it in under 30 seconds.
- Never silently invent product requirements, pricing tiers, backends, or extra layers the user didn't ask for.
- Favor the simplest version that satisfies the user's actual goal.
