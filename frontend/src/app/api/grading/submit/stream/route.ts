import { request as httpRequest } from "node:http";
import { request as httpsRequest } from "node:https";
import { Readable } from "node:stream";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export async function POST(request: Request) {
  const backend = process.env.BACKEND_INTERNAL_URL || "http://127.0.0.1:8000";
  const body = await request.text();

  try {
    const target = new URL("/api/grading/submit/stream", backend);
    const send = target.protocol === "https:" ? httpsRequest : httpRequest;
    const response = await new Promise<import("node:http").IncomingMessage>((resolve, reject) => {
      const upstream = send(
        target,
        {
          method: "POST",
          headers: {
            "content-type": "application/json",
            "content-length": String(Buffer.byteLength(body)),
          },
        },
        resolve,
      );
      const abort = () => upstream.destroy(new Error("Request aborted."));
      request.signal.addEventListener("abort", abort, { once: true });
      upstream.on("error", reject);
      upstream.on("close", () => request.signal.removeEventListener("abort", abort));
      upstream.end(body);
    });

    return new Response(Readable.toWeb(response) as ReadableStream<Uint8Array>, {
      status: response.statusCode || 502,
      headers: {
        "content-type": response.headers["content-type"] || "text/event-stream",
        "cache-control": "no-cache, no-transform",
        "x-accel-buffering": "no",
      },
    });
  } catch {
    return Response.json({ detail: "Could not reach grading server." }, { status: 502 });
  }
}
