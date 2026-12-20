#!/usr/bin/env bun
import { Command, CommanderError, InvalidArgumentError } from "commander";
import { z } from "zod";
import { version } from "../package.json";
import { plan, alias, subtitle, Failure } from "./plan";
import { State } from "./state";
import { login, logout, connect } from "./auth";
import * as youtube from "./providers/youtube";
import { publish } from "./publish";

process.umask(0o077);
const json = process.argv.slice(2).includes("--json");
const cli = new Command()
  .name("cli-uploader")
  .description("Upload and schedule local video files on YouTube")
  .version(version)
  .option("--json", "return one JSON result on stdout")
  .exitOverride()
  .configureOutput({
    writeErr: (s) => {
      if (!json) process.stderr.write(s);
    },
  });
function out(value: unknown) {
  if (json) console.log(JSON.stringify({ ok: true, data: value }));
  else console.log(JSON.stringify(value, null, 2));
}
function account(c: Command) {
  return c.option("-a, --account <alias>", "local channel alias", "default");
}
function videoId(id: string) {
  return z
    .string()
    .regex(youtube.videoIdPattern, "Use the 11-character video ID")
    .parse(id);
}
function flag(s: string) {
  if (s !== "true" && s !== "false")
    throw new InvalidArgumentError("Use true or false");
  return s === "true";
}
function youtubeOnly(s: string) {
  if (s !== "youtube")
    throw new InvalidArgumentError("Supported platform: youtube");
  return s;
}
account(
  cli
    .command("auth <platform>")
    .description("Sign in with a Google Desktop OAuth client"),
)
  .requiredOption(
    "--client-secrets <path>",
    "downloaded Desktop OAuth client JSON",
  )
  .option("--captions", "request additional access for subtitle tracks")
  .action(async (platform, o) => {
    youtubeOnly(platform);
    out(
      await login(
        new State(),
        alias.parse(o.account),
        o.clientSecrets,
        !!o.captions,
      ),
    );
  });
const accounts = cli
  .command("accounts")
  .description("Manage local YouTube account aliases");
accounts
  .command("list")
  .description("List accounts without contacting YouTube")
  .action(() => out(new State().list()));
accounts
  .command("remove <alias>")
  .description("Forget the local credential and alias, keeping upload history")
  .action(async (name) => {
    await logout(new State(), alias.parse(name));
    out({ removed: name });
  });
account(
  cli
    .command("doctor")
    .description("Inspect local dependencies and account setup"),
)
  .option("--online", "refresh token and verify channel with Google")
  .action(async (o) => {
    const saved = new State().get(alias.parse(o.account));
    if (o.online) await connect(saved);
    out({
      version,
      bun: Bun.version,
      ffprobe: Bun.which("ffprobe"),
      account: saved ?? null,
      verified: !!o.online,
      ready: !!saved && !!Bun.which("ffprobe"),
    });
  });
account(
  cli
    .command("upload <file>")
    .description("Validate or upload a video. Repeat unchanged to resume."),
)
  .option(
    "-p, --platform <name>",
    "publishing destination",
    youtubeOnly,
    "youtube",
  )
  .option("--metadata <path>", "JSON metadata, overridden by specific flags")
  .option("-t, --title <text>", "video title, required here or in metadata")
  .option("--description <text>", "video description")
  .option("--tags <list>", "comma-separated tags", (s) =>
    s.split(",").map((t) => t.trim()),
  )
  .option("--category <id>", "numeric category ID (default 22)")
  .option("--visibility <value>", "private (default), unlisted or public")
  .option(
    "--schedule <iso>",
    "publish a private upload later, including timezone",
  )
  .option("--made-for-kids <boolean>", "explicit audience designation", flag)
  .option(
    "--synthetic-media <boolean>",
    "altered or synthetic content disclosure",
    flag,
  )
  .option(
    "--notify-subscribers <boolean>",
    "send notifications (default false)",
    flag,
  )
  .option("--captions <path>", "SRT or VTT file")
  .option("--language <code>", "caption language such as en")
  .option("--expect-sha256 <hash>", "require the same video as the dry run")
  .option(
    "--dry-run",
    "validate offline without account, database or network access",
  )
  .action(async (file, o) => {
    const p = await plan(file, o);
    if (o.dryRun) {
      out({ dryRun: true, ...p });
      return;
    }
    const db = new State();
    const saved = db.get(p.account);
    if (!saved)
      throw new Failure(
        "ACCOUNT",
        "Run cli-uploader auth youtube for this alias first",
      );
    const request = await connect(saved);
    out(await publish(p, saved, db, request));
  });
account(
  cli
    .command("status <video-id>")
    .description("Check YouTube processing and visibility"),
).action(async (id, o) =>
  out(
    await youtube.status(
      videoId(id),
      await connect(new State().get(alias.parse(o.account))),
    ),
  ),
);
account(
  cli
    .command("captions <video-id> <file>")
    .description("Add a subtitle track to an existing video"),
)
  .requiredOption("--language <code>", "caption language such as en")
  .action(async (id, file, o) => {
    const saved = new State().get(alias.parse(o.account));
    if (!saved?.captions)
      throw new Failure("SCOPE", "Sign in with auth youtube --captions");
    const lang = z
      .string()
      .regex(/^[a-z]{2,3}(-[a-zA-Z0-9]{2,8})*$/)
      .parse(o.language);
    out(
      await youtube.addCaptions(
        videoId(id),
        await subtitle(file),
        lang,
        await connect(saved),
      ),
    );
  });
cli
  .command("history")
  .description("Last 100 local jobs and fingerprints")
  .action(() => out(new State().history()));
cli
  .command("clear-pending <fingerprint>")
  .description(
    "Discard an idle pending session after verifying the upload is absent in YouTube Studio",
  )
  .requiredOption(
    "--checked-studio",
    "confirm the upload is absent from YouTube Studio",
  )
  .action((key) => {
    new State().clear(key);
    out({ cleared: key });
  });
try {
  await cli.parseAsync();
} catch (e: any) {
  if (e instanceof CommanderError && e.exitCode === 0) process.exit(0);
  const error =
    e instanceof Failure
      ? { code: e.code, message: e.message, details: e.details }
      : e instanceof z.ZodError
        ? {
            code: "VALIDATION",
            message: e.issues
              .map((i) => i.path.join(".") + " " + i.message)
              .join(", "),
          }
        : e instanceof CommanderError || e instanceof InvalidArgumentError
          ? { code: "USAGE", message: e.message }
          : ["ENOENT", "EACCES", "EISDIR"].includes(e?.code)
            ? {
                code: "FILE",
                message: "Cannot read or write " + (e.path ?? "file"),
              }
            : {
                code: "RUNTIME",
                message:
                  "Check network, keychain, permissions and local database. Run doctor --online to verify access.",
              };
  if (json) console.log(JSON.stringify({ ok: false, error }));
  else if (!(e instanceof CommanderError))
    console.error(error.code, error.message, error.details ?? "");
  process.exitCode = 1;
}
