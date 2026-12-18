import { NextResponse } from "next/server";
import { compileLlmsTxt } from "@/lib/compiler";
import { prisma } from "@/lib/db";

interface RouteContext {
  params: Promise<{ username: string }>;
}

const CACHE_CONTROL_HEADER = "public, s-maxage=60, stale-while-revalidate=300";

function resolveBaseUrl(request: Request): string {
  const forwardedHost = request.headers.get("x-forwarded-host")?.split(",")[0]?.trim();
  const host = forwardedHost || request.headers.get("host")?.split(",")[0]?.trim();
  const forwardedProto = request.headers.get("x-forwarded-proto")?.split(",")[0]?.trim();

  if (host) {
    const isLocal = host.startsWith("localhost") || host.startsWith("127.0.0.1");
    const proto = forwardedProto || (isLocal ? "http" : "https");
    return `${proto}://${host}`;
  }

  try {
    return new URL(request.url).origin;
  } catch {
    return "http://localhost:3000";
  }
}

export async function GET(request: Request, context: RouteContext) {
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

  const baseUrl = resolveBaseUrl(request);
  const body = compileLlmsTxt(user.username, baseUrl, user.brain.skills);

  return new NextResponse(body, {
    status: 200,
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": CACHE_CONTROL_HEADER,
    },
  });
}
