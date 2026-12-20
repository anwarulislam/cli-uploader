import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { mkdtempSync, rmSync, existsSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { plan, type Plan } from "../src/plan";
import { State } from "../src/state";
import {
  transfer,
  type Requester,
  youtubeBody,
  channel,
} from "../src/providers/youtube";
import { publish } from "../src/publish";
import { redirectCode, login } from "../src/auth";
const dir = mkdtempSync(join(tmpdir(), "uploader-"));
const path = join(dir, "animation.mp4");
const captions = join(dir, "english.srt");
const meta = join(dir, "upload.json");
const id = "aBcd12345-_";
const session =
  "https://www.googleapis.com/upload/youtube/v3/videos?upload_id=mock";
const account = {
  name: "default",
  channelId: "UClocal",
  title: "Test",
  captions: 1,
};
const started = () => new Response(null, { headers: { Location: session } });
const done = () => Response.json({ id, status: { privacyStatus: "private" } });
const range = (end?: number) =>
  new Response(null, {
    status: 308,
    headers: end == null ? {} : { Range: "bytes=0-" + end },
  });
let p: Plan;
const job = () => ({
  session: null,
  save: (_: string) => {},
  complete: (_: string) => {},
  release: () => {},
});
const database = () => new State(join(dir, crypto.randomUUID()));
beforeAll(async () => {
  const ff = Bun.spawnSync([
    "ffmpeg",
    "-hide_banner",
    "-loglevel",
    "error",
    "-f",
    "lavfi",
    "-i",
    "color=c=blue:s=90x160:r=10",
    "-t",
    "0.2",
    "-c:v",
    "mpeg4",
    path,
  ]);
  if (ff.exitCode !== 0) throw Error(ff.stderr.toString());
  await Bun.write(captions, "1\n00:00:00,000 --> 00:00:00,100\nHello\n");
  await Bun.write(
    meta,
    JSON.stringify({
      title: "Meta",
      captions: "english.srt",
      language: "en",
      tags: ["one", "two words"],
    }),
  );
  p = await plan(path, { title: "Example" });
});
afterAll(() => rmSync(dir, { recursive: true, force: true }));
function cli(...args: string[]) {
  const state = join(dir, "dry");
  const res = Bun.spawnSync(
    [process.execPath, resolve("src/cli.ts"), ...args, "--json"],
    { env: { ...process.env, CLI_UPLOADER_HOME: state } },
  );
  expect(res.stderr.toString()).toBe("");
  return {
    code: res.exitCode,
    output: JSON.parse(res.stdout.toString()),
    state,
  };
}
describe("offline planning", () => {
  test("dry run reads relative caption paths and overrides metadata without writing state", () => {
    const { code, output, state } = cli(
      "upload",
      path,
      "--metadata",
      meta,
      "--title",
      "Override",
      "--made-for-kids",
      "false",
      "--dry-run",
    );
    expect(code).toBe(0);
    expect(existsSync(state)).toBe(false);
    expect(output.data.video).toMatchObject({ width: 90, height: 160 });
    expect(output.data.metadata).toMatchObject({
      title: "Override",
      visibility: "private",
      madeForKids: false,
      language: "en",
    });
    expect(output.data.metadata.captions).toEndWith("/english.srt");
  });
  test("agent receives one JSON error for unsupported destination", () => {
    const { code, output } = cli("upload", path, "--platform", "facebook");
    expect(code).toBe(1);
    expect(output.error.code).toBe("USAGE");
  });
  test("pins exact file before any state or upload", async () => {
    await expect(
      plan(path, { title: "ok", expectSha256: "x" }),
    ).rejects.toMatchObject({ code: "CHANGED" });
  });
  test("invalid media, unknown metadata fields and unsafe titles rejected", async () => {
    const bad = join(dir, "bad.mp4");
    await Bun.write(bad, "bad");
    await expect(plan(bad, { title: "a" })).rejects.toMatchObject({
      code: "VIDEO",
    });
    const metadata = join(dir, "bad.json");
    await Bun.write(metadata, '{"titel":"foo"}');
    await expect(plan(path, { title: "a", metadata })).rejects.toThrow();
    await expect(plan(path, { title: "<unsafe>" })).rejects.toThrow();
  });
  test("invalid schedules fail and a valid schedule is private until its UTC timestamp", async () => {
    const schedule = "2099-02-02T20:00:00+06:00";
    for (const opts of [
      { schedule: "2024-01-01T00:00:00Z" },
      { schedule: "2099-01-01T00:00:00" },
      { schedule, visibility: "public" },
    ])
      await expect(plan(path, { title: "t", ...opts })).rejects.toThrow();
    const ok = await plan(path, {
      title: "t",
      schedule,
      madeForKids: false,
      syntheticMedia: true,
    });
    expect(youtubeBody(ok).status).toEqual({
      privacyStatus: "private",
      publishAt: "2099-02-02T14:00:00.000Z",
      selfDeclaredMadeForKids: false,
      containsSyntheticMedia: true,
    });
  });
});
describe("authorization", () => {
  test("only accepts the expected OAuth path and matching state", () => {
    const u = new URL("http://127.0.0.1/callback?state=abc&code=ok");
    expect(redirectCode(u, "wrong")).toBeNull();
    expect(redirectCode(u, "abc")).toBe("ok");
    u.pathname = "/other";
    expect(redirectCode(u, "abc")).toBeNull();
  });
  test("refuses ambiguous channel identity", async () => {
    await expect(
      channel(async () => Response.json({ items: [{ id: "x" }, { id: "y" }] })),
    ).rejects.toMatchObject({ code: "CHANNEL" });
  });
});
describe("upload protocol", () => {
  test("init, interrupted transfer, probe, resume from first missing byte", async () => {
    const calls: string[] = [];
    const request: Requester = async (url, o) => {
      if (o?.method === "POST") {
        expect(JSON.parse(String(o.body)).status.privacyStatus).toBe("private");
        expect(url).toContain("notifySubscribers=false");
        return started();
      }
      expect(url).toBe(session);
      calls.push(new Headers(o?.headers).get("Content-Range")!);
      if (calls.length === 1) throw new TypeError("disconnected");
      if (calls.length === 2) return range(29);
      expect(Buffer.from(o?.body as Uint8Array)).toEqual(
        Buffer.from(await Bun.file(path).slice(30).arrayBuffer()),
      );
      return done();
    };
    const n = p.video.bytes;
    expect((await transfer(p, job(), request, async () => {})).videoId).toBe(
      id,
    );
    expect(calls).toEqual([
      "bytes 0-" + (n - 1) + "/" + n,
      "bytes */" + n,
      "bytes 30-" + (n - 1) + "/" + n,
    ]);
  });
  test("lost acknowledgement on final PUT never creates a second video", async () => {
    let i = 0;
    const req: Requester = async () =>
      [started(), new Response(null, { status: 503 }), done()][i++];
    expect((await transfer(p, job(), req, async () => {})).videoId).toBe(id);
    expect(i).toBe(3);
  });
  test("persist session across processes and refuse changed upload parameters", async () => {
    const db = database(),
      first = db.acquire(p, "test");
    first.save(session);
    first.release();
    expect(() =>
      db.acquire(
        { ...p, metadata: { ...p.metadata, title: "different" } },
        "test",
      ),
    ).toThrow();
    const resume = db.acquire(p, "test");
    const result = await transfer(p, resume, async (url, o) => {
      expect(url).toEqual(session);
      expect(new Headers(o?.headers).get("Content-Range")).toStartWith(
        "bytes */",
      );
      return done();
    });
    resume.release();
    expect(result.videoId).toEqual(id);
    expect(JSON.stringify(db.history())).not.toContain("upload_id");
    expect(() => db.acquire(p, "test")).toThrow();
  });
  test("retry limit stops stalled jobs", async () => {
    let attempts = 0;
    await expect(
      transfer(
        p,
        job(),
        async () =>
          ++attempts === 1 ? started() : new Response(null, { status: 500 }),
        async () => {},
      ),
    ).rejects.toMatchObject({ code: "INTERRUPTED" });
    expect(attempts).toBe(7);
  });
  test("fails closed on an untrusted upload endpoint or an invalid offset", async () => {
    await expect(
      transfer(
        p,
        job(),
        async () =>
          new Response(null, {
            headers: { Location: "https://example.com/other" },
          }),
      ),
    ).rejects.toMatchObject({ code: "SESSION" });
    await expect(
      transfer(p, { ...job(), session }, async () => range(99_999_999)),
    ).rejects.toMatchObject({ code: "SESSION" });
  });
  test("job ownership is exclusive per channel and database is private", () => {
    const db = database();
    const a = db.acquire(p, "one");
    expect(() => db.acquire(p, "one")).toThrow();
    const b = db.acquire(p, "two");
    a.release();
    b.release();
    expect(statSync(db.db.filename).mode & 0o777).toBe(0o600);
  });
  test("caption failure persists the video ID and blocks reupload", async () => {
    const db = database();
    const withSubs = await plan(path, { metadata: meta });
    const request: Requester = async (url, o) => {
      if (url.includes("captions?")) {
        expect(new Headers(o?.headers).get("Content-Type")).toStartWith(
          "multipart/related",
        );
        expect(String(o?.body)).toContain("Hello");
        return new Response(null, { status: 403 });
      }
      return o?.method === "POST" ? started() : done();
    };
    await expect(publish(withSubs, account, db, request)).rejects.toMatchObject(
      { code: "PARTIAL", details: { videoId: id } },
    );
    await expect(publish(withSubs, account, db, request)).rejects.toMatchObject(
      { code: "DUPLICATE" },
    );
  });
  test("missing caption permission stops before transfer", async () => {
    const withSubs = await plan(path, { metadata: meta });
    const db = database();
    await expect(
      publish(withSubs, { ...account, captions: 0 }, db, async () => done()),
    ).rejects.toMatchObject({ code: "SCOPE" });
    expect(db.history()).toEqual([]);
  });
});

test("loopback transport sends correct chunk bytes and a zero-byte probe after HTTP 503", async () => {
  const big = join(dir, "multi.mp4");
  const chunk = 8 * 1024 * 1024;
  const bytes = Buffer.alloc(chunk + 177, 42);
  bytes[chunk] = 7;
  await Bun.write(big, bytes);
  const media = {
    ...p,
    video: {
      ...p.video,
      path: big,
      bytes: bytes.length,
      mtime: statSync(big).mtimeMs,
    },
  };
  const received: Array<[string | null, number, number | undefined]> = [];
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    async fetch(req) {
      if (req.method === "POST") return started();
      const data = new Uint8Array(await req.arrayBuffer());
      received.push([req.headers.get("Content-Range"), data.length, data[0]]);
      if (received.length === 1) return new Response(null, { status: 503 });
      if (received.length === 2) return range(chunk - 1);
      return done();
    },
  });
  try {
    const result = await transfer(
      media,
      job(),
      async (_url, o) => fetch(server.url, { ...o, redirect: "manual" }),
      async () => {},
    );
    expect(result.videoId).toBe(id);
    expect(received).toEqual([
      ["bytes 0-8388607/8388785", chunk, 42],
      ["bytes */8388785", 0, undefined],
      ["bytes 8388608-8388784/8388785", 177, 7],
    ]);
  } finally {
    await server.stop(true);
  }
});

test("real loopback OAuth redirect handles denial without storing credentials", async () => {
  const client = join(dir, "client.json");
  await Bun.write(
    client,
    JSON.stringify({
      installed: { client_id: "dummy", client_secret: "fake" },
    }),
  );
  const db = database();
  let redirected: Promise<Response> | undefined;
  await expect(
    login(db, "demo", client, true, (url) => {
      const query = new URL(url).searchParams;
      expect(query.get("code_challenge_method")).toBe("S256");
      expect(query.get("access_type")).toBe("offline");
      expect(query.get("scope")).toContain("youtube.force-ssl");
      const redirect = new URL(query.get("redirect_uri")!);
      expect(redirect.hostname).toBe("127.0.0.1");
      redirect.searchParams.set("state", query.get("state")!);
      redirect.searchParams.set("error", "access_denied");
      redirected = fetch(redirect);
    }),
  ).rejects.toMatchObject({ code: "DENIED" });
  expect((await redirected)?.status).toBe(200);
  expect(db.list()).toHaveLength(0);
});
test("clearing pending state refuses live and finished jobs", () => {
  const db = database();
  const entry = db.acquire(p, "foo");
  const key = "youtube/foo/" + p.video.sha256;
  expect(() => db.clear(key)).toThrow();
  entry.release();
  db.clear(key);
  const finished = db.acquire(p, "foo");
  finished.complete(id);
  finished.release();
  expect(() => db.clear(key)).toThrow();
});
