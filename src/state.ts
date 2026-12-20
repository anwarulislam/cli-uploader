import { Database } from "bun:sqlite";
import { mkdirSync, chmodSync } from "node:fs";
import { join } from "node:path";
import { homedir } from "node:os";
import { Failure, type Plan } from "./plan";

export type Account = {
  name: string;
  channelId: string;
  title: string;
  captions: number;
};
type Entry = {
  session: string | null;
  videoId: string | null;
  params: string;
  pid: number | null;
};
function assertIdle(pid?: number | null) {
  if (!pid) return;
  try {
    process.kill(pid, 0);
  } catch (e: any) {
    if (e.code === "ESRCH") return;
    throw e;
  }
  throw new Failure("BUSY", "An upload of this file is already running.");
}
export class State {
  db: Database;
  constructor(
    dir = process.env.CLI_UPLOADER_HOME ||
      join(homedir(), ".local", "share", "cli-uploader"),
  ) {
    mkdirSync(dir, { mode: 0o700, recursive: true });
    const path = join(dir, "state.sqlite");
    this.db = new Database(path, { create: true });
    chmodSync(path, 0o600);
    this.db.exec(`
 PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS accounts(name TEXT PRIMARY KEY,channelId TEXT,title TEXT,captions INTEGER);
 CREATE TABLE IF NOT EXISTS jobs(
   key TEXT PRIMARY KEY, account TEXT, title TEXT, params TEXT, session TEXT,
   videoId TEXT, pid INTEGER, updated TEXT DEFAULT CURRENT_TIMESTAMP
 );`);
  }
  save(a: Account) {
    this.db.run("INSERT OR REPLACE INTO accounts VALUES(?,?,?,?)", [
      a.name,
      a.channelId,
      a.title,
      a.captions,
    ]);
  }
  remove(name: string) {
    this.db.run("DELETE FROM accounts WHERE name=?", [name]);
  }
  list() {
    return this.db
      .query<Account, []>("SELECT * FROM accounts ORDER BY name")
      .all();
  }
  get(name: string) {
    return this.list().find((a) => a.name === name);
  }
  history() {
    return this.db
      .query(
        "SELECT account,title,key AS fingerprint,videoId,updated,CASE WHEN videoId IS NOT NULL THEN 'uploaded' WHEN session IS NOT NULL THEN 'pending' ELSE 'not_started' END AS state FROM jobs ORDER BY updated DESC LIMIT 100",
      )
      .all();
  }
  acquire(p: Plan, channelId: string): Job {
    const key = [p.platform, channelId, p.video.sha256].join("/");
    const { captions, language, ...params } = p.metadata;
    const config = JSON.stringify(params);
    const session = this.db
      .transaction(() => {
        const prior = this.db
          .query<Entry, [string]>("SELECT * FROM jobs WHERE key=?")
          .get(key);
        if (prior?.videoId)
          throw new Failure(
            "DUPLICATE",
            "This file was already uploaded to this channel.",
            {
              videoId: prior.videoId,
              url: "https://youtu.be/" + prior.videoId,
            },
          );
        assertIdle(prior?.pid);
        if (prior?.session && prior.params !== config)
          throw new Failure(
            "CONFLICT",
            "An unfinished upload has different metadata. Resume with the original settings or inspect YouTube Studio before clearing the pending session.",
          );
        this.db.run(
          "INSERT OR REPLACE INTO jobs(key,account,title,params,session,pid) VALUES(?,?,?,?,?,?)",
          [
            key,
            p.account,
            p.metadata.title,
            config,
            prior?.session ?? null,
            process.pid,
          ],
        );
        return prior?.session ?? null;
      })
      .immediate();
    return {
      session,
      save: (url: string) =>
        this.db.run(
          "UPDATE jobs SET session=?,updated=CURRENT_TIMESTAMP WHERE key=?",
          [url, key],
        ),
      complete: (id: string) =>
        this.db.run(
          "UPDATE jobs SET videoId=?,session=NULL,updated=CURRENT_TIMESTAMP WHERE key=?",
          [id, key],
        ),
      release: () => this.db.run("UPDATE jobs SET pid=NULL WHERE key=?", [key]),
    };
  }
  clear(key: string) {
    this.db
      .transaction(() => {
        const job = this.db
          .query<Entry, [string]>(
            "SELECT * FROM jobs WHERE key=? AND videoId IS NULL",
          )
          .get(key);
        if (!job)
          throw new Failure(
            "NOT_PENDING",
            "No unfinished upload matches that fingerprint",
          );
        assertIdle(job.pid);
        this.db.run("DELETE FROM jobs WHERE key=? AND videoId IS NULL", [key]);
      })
      .immediate();
  }
}
export interface Job {
  session: string | null;
  save(url: string): void;
  complete(id: string): void;
  release(): void;
}
