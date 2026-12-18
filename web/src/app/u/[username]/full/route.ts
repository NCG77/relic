import { NextResponse } from "next/server";
import { compileFullBrain } from "@/lib/compiler";
import { prisma } from "@/lib/db";

interface RouteContext {
  params: Promise<{ username: string }>;
}

const CACHE_CONTROL_HEADER = "public, s-maxage=60, stale-while-revalidate=300";

export async function GET(_request: Request, context: RouteContext) {
  const { username } = await context.params;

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
    return new NextResponse("Not Found", {
      status: 404,
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    });
  }

  const markdown = compileFullBrain(user.brain, user.brain.skills);

  return new NextResponse(markdown, {
    status: 200,
    headers: {
      "Content-Type": "text/markdown; charset=utf-8",
      "Cache-Control": CACHE_CONTROL_HEADER,
    },
  });
}
