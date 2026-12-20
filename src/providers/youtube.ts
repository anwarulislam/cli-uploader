import { readFile } from "node:fs/promises";
import { Failure, unchanged, type Plan } from "../plan";
import type { Job } from "../state";
export type Requester = (url: string, init?: RequestInit) => Promise<Response>;
const base = "https://www.googleapis.com/youtube/v3/";
const upload = "https://www.googleapis.com/upload/youtube/v3/";
const chunk = 8 * 1024 * 1024;
export const videoIdPattern = /^[A-Za-z0-9_-]{11}$/;
async function checked(res: Response) {
  if (!res.ok) {
    const body: any = await res.json().catch(() => null);
    const reason = String(body?.error?.errors?.[0]?.reason ?? "")
      .replace(/[^A-Za-z0-9_-]/g, "")
      .slice(0, 80);
    throw new Failure(
      "YOUTUBE",
      "YouTube returned HTTP " +
        res.status +
        (reason ? " (" + reason + ")" : ""),
    );
  }
  return res;
}
export async function channel(request: Requester) {
  const res = await checked(
    await request(base + "channels?part=snippet&mine=true"),
  );
  const data: any = await res.json();
  const item = data.items?.[0];
  if (!item?.id || data.items.length !== 1)
    throw new Failure(
      "CHANNEL",
      "Select one YouTube channel in Google sign-in",
    );
  return { channelId: String(item.id), title: String(item.snippet.title) };
}
export async function status(id: string, request: Requester) {
  const res = await checked(
    await request(
      base +
        "videos?part=status,processingDetails&id=" +
        encodeURIComponent(id),
    ),
  );
  const data: any = await res.json();
  const video = data.items?.[0];
  if (!video)
    throw new Failure("NOT_FOUND", "No video visible to this account");
  return {
    videoId: id,
    status: video.status,
    processing: video.processingDetails?.processingStatus,
  };
}
export function youtubeBody(p: Plan) {
  const m = p.metadata;
  return {
    snippet: {
      title: m.title,
      description: m.description,
      tags: m.tags,
      categoryId: m.category,
    },
    status: {
      privacyStatus: m.visibility,
      publishAt: m.schedule,
      selfDeclaredMadeForKids: m.madeForKids,
      containsSyntheticMedia: m.syntheticMedia,
    },
  };
}
function trustedSession(session: string) {
  const u = new URL(session);
  if (
    !["https://www.googleapis.com", "https://youtube.googleapis.com"].includes(
      u.origin,
    ) ||
    u.pathname !== "/upload/youtube/v3/videos" ||
    u.username ||
    u.password
  )
    throw new Failure("SESSION", "Unrecognized YouTube upload session URL");
  return session;
}
async function start(p: Plan, request: Requester) {
  const res = await checked(
    await request(
      upload +
        "videos?uploadType=resumable&part=snippet,status&notifySubscribers=" +
        p.metadata.notifySubscribers,
      {
        method: "POST",
        headers: {
          "Content-Type": "application/json; charset=UTF-8",
          "X-Upload-Content-Length": String(p.video.bytes),
          "X-Upload-Content-Type": p.video.mime,
        },
        body: JSON.stringify(youtubeBody(p)),
      },
    ),
  );
  const url = res.headers.get("location");
  if (!url)
    throw new Failure("SESSION", "YouTube did not return an upload location");
  return trustedSession(url);
}
function ensureFuture(p: Plan) {
  if (p.metadata.schedule && Date.parse(p.metadata.schedule) <= Date.now())
    throw new Failure(
      "SCHEDULE",
      "The scheduled time passed. Check the session before trying again.",
    );
}
// Ask YouTube how much it accepted after any ambiguous result. Never open a
// second session in response to a timeout, including loss of the last reply.
export async function transfer(
  p: Plan,
  job: Job,
  request: Requester,
  sleep: (ms: number) => Promise<unknown> = (ms) => Bun.sleep(ms),
) {
  await unchanged(p);
  ensureFuture(p);
  const session = job.session
    ? trustedSession(job.session)
    : await start(p, request);
  if (!job.session) job.save(session);
  const file = Bun.file(p.video.path);
  const total = p.video.bytes;
  let offset = 0,
    probe = !!job.session,
    failures = 0;
  const backoff = async (res?: Response) => {
    if (++failures > 5)
      throw new Failure(
        "INTERRUPTED",
        "Transfer paused. Repeat the same command to resume.",
      );
    const wait = Number(res?.headers.get("retry-after"));
    if (wait > 60)
      throw new Failure("INTERRUPTED", "Resume after " + wait + " seconds");
    await sleep(Math.max(wait || 0, 2 ** (failures - 1)) * 1000);
  };
  while (true) {
    await unchanged(p);
    ensureFuture(p);
    const stop = Math.min(total, offset + chunk);
    const body = probe
      ? new Uint8Array()
      : new Uint8Array(await file.slice(offset, stop).arrayBuffer());
    if (!probe && body.length !== stop - offset)
      throw new Failure("CHANGED", "Video changed during upload");
    let res: Response;
    try {
      res = await request(session, {
        method: "PUT",
        headers: {
          "Content-Type": p.video.mime,
          "Content-Length": String(body.length),
          "Content-Range": probe
            ? "bytes */" + total
            : "bytes " + offset + "-" + (stop - 1) + "/" + total,
        },
        body,
      });
    } catch (e) {
      if (e instanceof Failure) throw e;
      probe = true;
      await backoff();
      continue;
    }
    if (res.status === 308) {
      const range = res.headers.get("range");
      const match = range?.match(/^bytes=0-(\d+)$/i);
      const next = match ? Number(match[1]) + 1 : 0;
      if (
        (range && !match) ||
        next < offset ||
        next > total ||
        (!probe && next > stop)
      )
        throw new Failure(
          "SESSION",
          "YouTube reported an inconsistent byte range",
        );
      if (next > offset) failures = 0;
      else if (!probe || next === total) await backoff(res);
      offset = next;
      probe = offset === total;
      continue;
    }
    if ([408, 429, 500, 502, 503, 504].includes(res.status)) {
      probe = true;
      await backoff(res);
      continue;
    }
    if ([404, 410].includes(res.status))
      throw new Failure(
        "EXPIRED",
        "Session expired. Check YouTube Studio for the upload before clearing this pending job.",
      );
    await checked(res);
    const result: any = await res.json().catch(() => null);
    if (typeof result?.id !== "string" || !videoIdPattern.test(result.id))
      throw new Failure(
        "SESSION",
        "Missing final video ID. Check YouTube Studio before retrying.",
      );
    job.complete(result.id);
    return {
      videoId: result.id as string,
      url: "https://youtu.be/" + result.id,
      visibility: result.status?.privacyStatus ?? p.metadata.visibility,
      publishAt: result.status?.publishAt ?? p.metadata.schedule,
      uploadStatus: result.status?.uploadStatus ?? "uploaded",
    };
  }
}
export async function addCaptions(
  id: string,
  path: string,
  language: string,
  request: Requester,
) {
  const boundary = "uploader_" + crypto.randomUUID();
  const part = "--" + boundary + "\r\nContent-Type: ";
  const meta = JSON.stringify({
    snippet: { videoId: id, language, name: "", isDraft: false },
  });
  const data = await readFile(path);
  const body = Buffer.concat([
    Buffer.from(
      part +
        "application/json; charset=UTF-8\r\n\r\n" +
        meta +
        "\r\n" +
        part +
        "application/octet-stream\r\n\r\n",
    ),
    data,
    Buffer.from("\r\n--" + boundary + "--\r\n"),
  ]);
  const res = await checked(
    await request(upload + "captions?part=snippet&uploadType=multipart", {
      method: "POST",
      headers: { "Content-Type": "multipart/related; boundary=" + boundary },
      body,
    }),
  );
  const track: any = await res.json();
  if (!track?.id)
    throw new Failure(
      "CAPTIONS",
      "No caption track ID returned. Inspect the video in Studio.",
    );
  return { captionId: String(track.id), videoId: id, language };
}
