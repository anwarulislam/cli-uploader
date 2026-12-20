import { stat, readFile, realpath } from "node:fs/promises";
import { resolve, dirname, extname } from "node:path";
import { z } from "zod";

export class Failure extends Error {
  constructor(
    public code: string,
    message: string,
    public details?: unknown,
  ) {
    super(message);
  }
}
export const alias = z
  .string()
  .regex(
    /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/,
    "Use a short account alias with letters, numbers, hyphens or underscores",
  );
const text = z
  .string()
  .refine((v) => !/[<>\x00]/.test(v), "Remove angle brackets or null bytes");
const fields = z.strictObject({
  title: text.pipe(z.string().trim().min(1).max(100)),
  description: text
    .refine((v) => Buffer.byteLength(v) <= 5000, "Maximum 5000 UTF-8 bytes")
    .default(""),
  tags: z
    .array(z.string().trim().min(1).max(500))
    .refine(
      (t) =>
        t.map((s) => (s.includes(" ") ? '"' + s + '"' : s)).join(",").length <=
        500,
      "Combined tags exceed 500 characters",
    )
    .default([]),
  category: z.string().regex(/^\d+$/).default("22"),
  visibility: z.enum(["private", "unlisted", "public"]).default("private"),
  schedule: z.iso.datetime({ offset: true }).optional(),
  madeForKids: z.boolean().optional(),
  syntheticMedia: z.boolean().optional(),
  captions: z.string().min(1).optional(),
  language: z
    .string()
    .regex(/^[a-z]{2,3}(-[a-zA-Z0-9]{2,8})*$/)
    .optional(),
  notifySubscribers: z.boolean().default(false),
});
const media: Record<string, string> = {
  ".mp4": "video/mp4",
  ".mov": "video/quicktime",
  ".m4v": "video/mp4",
  ".webm": "video/webm",
  ".mkv": "video/x-matroska",
  ".avi": "video/x-msvideo",
};
export async function jsonFile(path: string) {
  try {
    return JSON.parse(await readFile(path, "utf8")) as unknown;
  } catch {
    throw new Failure("INVALID_FILE", "Cannot read JSON from " + path);
  }
}
export async function digest(path: string) {
  const hash = new Bun.CryptoHasher("sha256");
  for await (const chunk of Bun.file(path).stream()) hash.update(chunk);
  return hash.digest("hex");
}
export async function subtitle(path: string) {
  const file = await realpath(path);
  const info = await stat(file);
  if (
    !info.isFile() ||
    info.size === 0 ||
    info.size > 10_000_000 ||
    ![".srt", ".vtt"].includes(extname(file).toLowerCase())
  )
    throw new Failure(
      "CAPTIONS",
      "Expected a nonempty SRT or WebVTT file up to 10 MB",
    );
  const content = await readFile(file, "utf8");
  if (!/\d\d:\d\d[.,]\d{3}\s+-->\s+\d\d:\d\d/.test(content))
    throw new Failure("CAPTIONS", "No timed subtitle cues found");
  return file;
}
export async function plan(file: string, opts: Record<string, any>) {
  const meta = opts.metadata
    ? z.record(z.string(), z.unknown()).parse(await jsonFile(opts.metadata))
    : {};
  if (typeof meta.captions === "string" && meta.captions)
    meta.captions = resolve(dirname(opts.metadata), meta.captions);
  for (const name of Object.keys(fields.shape))
    if (opts[name] !== undefined) meta[name] = opts[name];
  const data = fields.parse(meta);
  if (data.schedule) {
    if (data.visibility !== "private")
      throw new Failure(
        "SCHEDULE",
        "YouTube schedules start private. Omit --visibility or choose private.",
      );
    if (Date.parse(data.schedule) <= Date.now())
      throw new Failure("SCHEDULE", "Schedule must be in the future");
    data.schedule = new Date(data.schedule).toISOString();
  }
  if (data.captions) {
    if (!data.language)
      throw new Failure(
        "CAPTIONS",
        "Provide --language with --captions, e.g. en",
      );
    data.captions = await subtitle(data.captions);
  } else if (data.language)
    throw new Failure("CAPTIONS", "--language requires --captions");
  const path = await realpath(file);
  const info = await stat(path);
  const mime = media[extname(path).toLowerCase()];
  if (!mime || !info.isFile() || !info.size || info.size > 256 * 1024 ** 3)
    throw new Failure(
      "VIDEO",
      "Expected a nonempty MP4, MOV, M4V, WebM, MKV or AVI up to 256 GiB",
    );
  if (!Bun.which("ffprobe"))
    throw new Failure(
      "FFPROBE",
      "Install FFmpeg with ffprobe to validate media",
    );
  const proc = Bun.spawn(
    [
      "ffprobe",
      "-v",
      "error",
      "-protocol_whitelist",
      "file",
      "-select_streams",
      "V:0",
      "-show_entries",
      "stream=width,height,codec_name:format=duration",
      "-of",
      "json",
      path,
    ],
    { stdout: "pipe", stderr: "ignore" },
  );
  const raw = await new Response(proc.stdout).text();
  const probe = (await proc.exited) === 0 ? JSON.parse(raw) : {};
  const stream = probe.streams?.[0];
  if (!stream?.width || !stream.height)
    throw new Failure("VIDEO", "ffprobe found no playable video stream");
  const sha256 = await digest(path);
  if (opts.expectSha256 !== undefined && opts.expectSha256 !== sha256)
    throw new Failure(
      "CHANGED",
      "Video fingerprint differs from the approved dry run",
    );
  const result = {
    platform: z.literal("youtube").parse(opts.platform ?? "youtube"),
    account: alias.parse(opts.account ?? "default"),
    video: {
      path,
      bytes: info.size,
      mime,
      sha256,
      width: stream.width as number,
      height: stream.height as number,
      seconds: Number(probe.format?.duration) || null,
      codec: stream.codec_name as string,
      mtime: info.mtimeMs,
    },
    metadata: data,
  };
  await unchanged(result);
  return result;
}
export type Plan = Awaited<ReturnType<typeof plan>>;
export async function unchanged(p: Plan) {
  const s = await stat(p.video.path);
  if (s.size !== p.video.bytes || s.mtimeMs !== p.video.mtime)
    throw new Failure(
      "CHANGED",
      "File changed during preparation or transfer. Recheck the render.",
    );
}
