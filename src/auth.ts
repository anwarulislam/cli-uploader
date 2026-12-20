import { OAuth2Client, CodeChallengeMethod } from "google-auth-library";
import { z } from "zod";
import { Failure, jsonFile } from "./plan";
import type { Account, State } from "./state";
import { channel, type Requester } from "./providers/youtube";

const credentials = z.object({
  client_id: z.string().min(1),
  client_secret: z.string().min(1),
});
const stored = credentials.extend({ refresh_token: z.string().min(1) });
const service = "cli-uploader.youtube";
const secretKey = (name: string) => ({ service, name });
const scopeBase = "https://www.googleapis.com/auth/youtube.";
export function redirectCode(url: URL, state: string) {
  if (url.pathname !== "/callback" || url.searchParams.get("state") !== state)
    return null;
  return url.searchParams.get("code") || "";
}
function oauthClient(keys: z.infer<typeof credentials>, redirectUri?: string) {
  return new OAuth2Client({
    clientId: keys.client_id,
    clientSecret: keys.client_secret,
    redirectUri,
  });
}
function transport(client: OAuth2Client): Requester {
  return async (url, init = {}) => {
    let token;
    try {
      token = (await client.getAccessToken()).token;
    } catch {
      throw new Failure(
        "AUTH",
        "Unable to refresh Google access. Check your connection and sign in again if necessary.",
      );
    }
    if (!token) throw new Failure("AUTH", "Missing Google access token");
    const headers = new Headers(init.headers);
    headers.set("Authorization", "Bearer " + token);
    return fetch(url, {
      ...init,
      headers,
      signal: AbortSignal.timeout(120000),
      redirect: "manual",
    });
  };
}
function openBrowser(url: string) {
  const open =
    process.platform === "darwin"
      ? "open"
      : process.platform === "win32"
        ? "explorer.exe"
        : "xdg-open";
  const launcher = Bun.which(open);
  console.error("Complete Google sign-in in your browser within 3 minutes.");
  if (launcher)
    Bun.spawn([launcher, url], {
      stdout: "ignore",
      stderr: "ignore",
    }).unref();
  else console.error(url);
}
export async function login(
  db: State,
  name: string,
  path: string,
  captions: boolean,
  launch: (url: string) => void = openBrowser,
) {
  const keys = z
    .object({ installed: credentials })
    .parse(await jsonFile(path)).installed;
  const state = crypto.randomUUID();
  const pending = Promise.withResolvers<string>();
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch(req) {
      const code = redirectCode(new URL(req.url), state);
      if (code === null || req.method !== "GET")
        return new Response("Invalid callback", { status: 400 });
      pending.resolve(code);
      return new Response(
        "Return to cli-uploader to check the result. You can close this tab.",
        { headers: { "Cache-Control": "no-store" } },
      );
    },
  });
  const timer = setTimeout(
    () => pending.reject(new Failure("TIMEOUT", "Google sign-in timed out")),
    180000,
  );
  try {
    const client = oauthClient(
      keys,
      "http://127.0.0.1:" + server.port + "/callback",
    );
    const { codeVerifier, codeChallenge } =
      await client.generateCodeVerifierAsync();
    const scope = [
      "upload",
      "readonly",
      ...(captions ? ["force-ssl"] : []),
    ].map((x) => scopeBase + x);
    const url = client.generateAuthUrl({
      access_type: "offline",
      prompt: "consent",
      scope,
      state,
      code_challenge: codeChallenge,
      code_challenge_method: CodeChallengeMethod.S256,
    });
    launch(url);
    const code = await pending.promise;
    if (!code)
      throw new Failure("DENIED", "Google authorization was cancelled");
    const { tokens } = await client
      .getToken({ code, codeVerifier })
      .catch(() => {
        throw new Failure(
          "AUTH",
          "Google rejected the code. Check your Desktop OAuth client and try again.",
        );
      });
    if (
      !tokens.refresh_token ||
      !scope.every((s) => tokens.scope?.split(" ").includes(s))
    )
      throw new Failure(
        "SCOPE",
        "Google did not grant offline access and all requested scopes",
      );
    client.setCredentials(tokens);
    const info = await channel(transport(client));
    const prior = db.get(name);
    if (prior && prior.channelId !== info.channelId)
      throw new Failure(
        "ACCOUNT",
        "This alias belongs to another channel. Use a new --account alias.",
      );
    await Bun.secrets.set({
      ...secretKey(name),
      value: JSON.stringify({ ...keys, refresh_token: tokens.refresh_token }),
    });
    const account = { name, ...info, captions: Number(captions) };
    db.save(account);
    return account;
  } finally {
    clearTimeout(timer);
    await server.stop();
  }
}
export async function logout(db: State, name: string) {
  if (!db.get(name)) throw new Failure("ACCOUNT", "Unknown account");
  await Bun.secrets.delete(secretKey(name));
  db.remove(name);
}
export async function connect(account?: Account) {
  if (!account)
    throw new Failure(
      "ACCOUNT",
      "No matching account. Run cli-uploader auth youtube --client-secrets <desktop.json> first.",
    );
  const entry = await Bun.secrets.get(secretKey(account.name));
  if (!entry)
    throw new Failure(
      "AUTH",
      "No saved credential for this account. Run auth again.",
    );
  const keys = stored.parse(JSON.parse(entry));
  const client = oauthClient(keys);
  client.setCredentials({ refresh_token: keys.refresh_token });
  const request = transport(client);
  const info = await channel(request);
  if (info.channelId !== account.channelId)
    throw new Failure(
      "ACCOUNT",
      "Signed-in channel differs from the saved account",
    );
  return request;
}
