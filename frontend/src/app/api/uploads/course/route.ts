import { request as httpRequest } from "node:http";
import { request as httpsRequest } from "node:https";
import { Readable } from "node:stream";

export const runtime = "nodejs";

// Pipe the incoming body directly to the backend. Keeping this as a Node stream
// avoids buffering the multipart upload in Next's fetch implementation.
export async function POST(request: Request) {
  const backend = process.env.BACKEND_INTERNAL_URL || "http://127.0.0.1:8000";
  if (!request.body) return Response.json({ detail: "Missing upload body." }, { status: 400 });

  try {
    const target = new URL("/api/uploads/course", backend);
    const send = target.protocol === "https:" ? httpsRequest : httpRequest;
    const response = await new Promise<import("node:http").IncomingMessage>((resolve, reject) => {
      const upstream = send(target, {
        method: "POST",
        headers: {
          "content-type": request.headers.get("content-type") || "",
          ...(request.headers.get("content-length") ? { "content-length": request.headers.get("content-length")! } : {}),
        },
      }, resolve);

      const abort = () => upstream.destroy(new Error("Upload cancelled."));
      request.signal.addEventListener("abort", abort, { once: true });
      upstream.on("error", reject);
      upstream.on("close", () => request.signal.removeEventListener("abort", abort));
      Readable.fromWeb(request.body as import("node:stream/web").ReadableStream<Uint8Array>).pipe(upstream);
    });
    return new Response(Readable.toWeb(response) as ReadableStream<Uint8Array>, {
      status: response.statusCode || 502,
      headers: { "content-type": response.headers["content-type"] || "application/json" },
    });
  } catch {
    return Response.json({ detail: "Could not reach the upload server." }, { status: 502 });
  }
}
