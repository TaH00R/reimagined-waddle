// The browser's only way to the API. Reads are limited to the routes the pages
// use. Writes must come from this site, and gain the API token here so that it
// never reaches the browser. There are no user accounts: put authentication in
// front of this before exposing it beyond a trusted network.
import { API } from "@/lib/api";

const id = "[A-Za-z0-9_:.-]+";
const READ = [/^queue$/, /^cutouts\/\d+\.webp$/, new RegExp(`^jobs/${id}(/events)?$`), new RegExp(`^assets/${id}(/model\\.glb)?$`)];
const CREATE = new RegExp(`^species/${id}/reconstructions$`);
const CANCEL = new RegExp(`^jobs/${id}$`);
const PASS = ["content-type", "content-length", "content-range", "accept-ranges", "etag", "cache-control", "retry-after"];

type Ctx = { params: Promise<{ path: string[] }> };

const error = (status: number, code: string, message: string) =>
  Response.json({ error: { code, message } }, { status });

async function forward(path: string, init: RequestInit) {
  let res: Response;
  try {
    res = await fetch(`${API}/v1/${path}`, { ...init, cache: "no-store", redirect: "error" });
  } catch {
    return error(502, "api_unavailable", "The atlas API is not responding.");
  }
  const headers = new Headers();
  for (const h of PASS) {
    const v = res.headers.get(h);
    if (v) headers.set(h, v);
  }
  // Compression would hold back live events.
  if (headers.get("content-type")?.startsWith("text/event-stream")) headers.set("cache-control", "no-store, no-transform");
  return new Response(res.body, { status: res.status, headers });
}

const join = async (ctx: Ctx) => (await ctx.params).path.map(decodeURIComponent).join("/");

export async function GET(req: Request, ctx: Ctx) {
  const path = await join(ctx);
  if (!READ.some((r) => r.test(path))) return error(404, "not_found", "No such route.");
  const headers = new Headers();
  for (const h of ["range", "if-none-match"]) {
    const v = req.headers.get(h);
    if (v) headers.set(h, v);
  }
  return forward(path, { headers, signal: req.signal });
}

function sameSite(req: Request) {
  const origin = req.headers.get("origin");
  return origin !== null && URL.canParse(origin) && new URL(origin).host === req.headers.get("host");
}

async function write(req: Request, ctx: Ctx, allowed: RegExp) {
  const path = await join(ctx);
  if (!allowed.test(path)) return error(404, "not_found", "No such route.");
  if (!sameSite(req)) return error(403, "wrong_origin", "Requests must come from the atlas.");
  const body = await req.text();
  if (body.length > 4096) return error(413, "too_large", "The request is too large.");
  return forward(path, {
    method: req.method,
    body: body || undefined,
    headers: {
      authorization: `Bearer ${process.env.GENERATION_TOKEN ?? ""}`,
      "content-type": "application/json",
      "idempotency-key": req.headers.get("idempotency-key") ?? "",
    },
  });
}

export const POST = (req: Request, ctx: Ctx) => write(req, ctx, CREATE);
export const DELETE = (req: Request, ctx: Ctx) => write(req, ctx, CANCEL);
