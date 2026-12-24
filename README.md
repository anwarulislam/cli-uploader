# cli-uploader

A standalone Go CLI for publishing videos to YouTube, Facebook Pages and Instagram Reels, and sending drafts to TikTok. Scheduling is available on YouTube and Facebook Pages. It can resume transfers, prepare personal Facebook profile posts for manual sharing, and return structured results for an AI agent. YouTube also supports thumbnail updates and separate caption tracks. The renderer can be Hyperframes or any tool that exports a supported video file.

[Website](https://anwar.bd/cli-uploader/) · [Downloads](https://github.com/anwarulislam/cli-uploader/releases/latest) · [YouTube setup](https://anwar.bd/cli-uploader/youtube/) · [Instagram setup](https://anwar.bd/cli-uploader/instagram-reels/) · [Facebook setup](https://anwar.bd/cli-uploader/facebook-pages/) · [TikTok setup](https://anwar.bd/cli-uploader/tiktok/) · [Agent skill](https://anwar.bd/cli-uploader/#agents)

## Install

For help connecting an account, [copy a setup prompt](https://anwar.bd/cli-uploader/#agent-setup) for one platform or all four. Paste it into an agent with browser and terminal access on this computer. Complete sign-in and approvals in the provider's own interface. Keep credentials out of chat.

### Homebrew on macOS and Linux

```sh
brew install anwarulislam/tap/cli-uploader
```

If Homebrew requires approval, [review the formula](https://github.com/anwarulislam/homebrew-tap/blob/main/Formula/cli-uploader.rb) and run `brew trust --formula anwarulislam/tap/cli-uploader` before installing. Upgrade with `brew update` and `brew upgrade cli-uploader`.

### Scoop on Windows

```powershell
scoop bucket add anwarulislam https://github.com/anwarulislam/homebrew-tap
scoop install anwarulislam/cli-uploader
```

Add the bucket once. Upgrade with `scoop update cli-uploader`.

### Go 1.26.12 or newer

```sh
go install github.com/anwarulislam/cli-uploader@latest
```

Add your Go binary directory to PATH. Run `go env GOBIN` to find it. If empty, use the `bin` directory under `go env GOPATH`.

### [Direct download](https://anwar.bd/cli-uploader/#install)

Choose `.tar.gz` for macOS (`darwin`) or Linux and `.zip` for Windows. Select `arm64` for Apple silicon or other ARM64 processors and `amd64` for Intel or AMD x64. Check the archive against `SHA256SUMS.txt` from the same release.

On macOS or Linux, set `package` to the downloaded filename without `.tar.gz`. This example uses Apple silicon.

```sh
package=cli-uploader-darwin-arm64
tar -xzf "$package.tar.gz"
mkdir -p "$HOME/.local/bin"
install -m 755 "$package/cli-uploader" "$HOME/.local/bin/cli-uploader"
export PATH="$HOME/.local/bin:$PATH"
cli-uploader --version
```

On Windows, extract the ZIP and add the extracted directory to your user Path or run `./cli-uploader.exe` from that directory. The downloadable builds are unsigned. If your OS requires a signed app, build locally from reviewed source.

## Preview a video

```sh
cli-uploader upload ./video.mp4 --title "Office comedy" --dry-run --json
```

Replace `video.mp4` with your local video. The preview reads container metadata and hashes the file offline. It never opens the account database or sends media. Built-in readers inspect common track headers without decoding every frame. Duration can be zero for streams without a duration header.

## Agent skill

Install the CLI and connect a [YouTube channel](#connect-a-youtube-channel), [Facebook Page](#facebook-pages), [Instagram account](#instagram-reels) or [TikTok account](#tiktok-drafts). Choose one installer below. Both use the embedded files and work offline.

```sh
cli-uploader skill install                  # Codex
cli-uploader skill install --agent claude   # Claude Code
```

Start a new session and try `$cli-uploader Preview clip.mp4 and suggest a title and tags. Wait for approval before uploading privately.` In Claude Code, use `/cli-uploader` instead of `$cli-uploader`.

For manual setup, [download the standalone skill](https://anwar.bd/cli-uploader/downloads/cli-uploader-skill.zip) and extract its `cli-uploader` directory into `~/.agents/skills/` for Codex or `~/.claude/skills/` for Claude Code. The installer reuses an existing Codex installation under `$CODEX_HOME/skills` or `~/.codex/skills`. After upgrading the CLI, rerun the installer with `--force` to replace changed bundled files. Review local edits first. The skill does not include credentials.

## Connect a YouTube channel

1. Choose a Google Cloud project and [enable YouTube Data API v3](https://console.cloud.google.com/apis/library/youtube.googleapis.com).
2. Configure Google Auth Platform branding and audience. For an external project in Testing, add your own Google account under Test users. Google limits [refresh tokens in Testing](https://developers.google.com/identity/protocols/oauth2#expiration) to seven days for these scopes. Plan for this before unattended use.
3. Create a **Desktop app** client in [Google Auth Platform → Clients](https://console.cloud.google.com/auth/clients). Download its JSON to a private location outside the repository. Keep the file and credentials out of chat.
4. Run the sign-in command and select the intended channel in your browser. Add `--captions` if you want separate subtitle tracks.

```sh
cli-uploader auth youtube --client-secrets "$HOME/Downloads/client_secret.json" --account cartoons --captions
cli-uploader accounts list --json
cli-uploader doctor --account cartoons --online --json
```

The default alias is `default`. Each account has a fixed channel ID. Choose a different alias for another channel. The CLI uses [desktop OAuth with PKCE](https://developers.google.com/identity/protocols/oauth2/native-app) and a short-lived callback on 127.0.0.1. It requests `youtube.upload` and `youtube.readonly`. Optional [caption uploads](https://developers.google.com/youtube/v3/docs/captions/insert) also require `youtube.force-ssl`, a broader permission. Reauthorize with `--captions` to add that capability.

The desktop client credentials and refresh token are saved with the OS credential store. Sign-in needs a local browser and macOS Keychain, Windows Credential Manager or an unlocked Linux Secret Service session. Headless systems without a credential store can still preview offline. The original JSON stays where you downloaded it. `accounts remove cartoons` forgets the local credentials and alias and keeps upload history. To revoke the Google grant, use your Google Account's connected apps settings.

## TikTok drafts

Send a local video to your TikTok inbox and finish posting on your phone. See the [TikTok setup guide](https://anwar.bd/cli-uploader/tiktok/). Direct publishing and scheduling are unavailable.

1. In [TikTok for Developers](https://developers.tiktok.com/apps/), configure your own Desktop app with Login Kit and the Content Posting API. Register `http://127.0.0.1:*/callback/` including the final slash. Request `user.info.basic` and `video.upload`. Production use requires TikTok approval.
2. Save `{"client_key":"YOUR_CLIENT_KEY","client_secret":"YOUR_CLIENT_SECRET"}` in a private file named `tiktok-client.json` in your home directory, substituting your own values. Keep this file outside repositories and chat. Only use this with your own app on a trusted computer.
3. Complete sign-in in your browser. The CLI uses PKCE, verifies TikTok's app-specific account ID and stores the credentials and rotating tokens in the OS credential store. Check the alias and display name before sending a file.

```sh
cli-uploader auth tiktok -a clips --client-secrets "$HOME/tiktok-client.json"
cli-uploader doctor -a clips --online --json
cli-uploader upload clip.mp4 -p tiktok -a clips --dry-run --json
```

Preview works offline without signing in. Use MP4, MOV or WebM with H.264, HEVC, VP8 or VP9, 360–4096 pixels per side, up to 4 GB and 10 minutes. Check the [frame rate and other TikTok requirements](https://developers.tiktok.com/docs/en/content-posting-api-media-requirements) separately. To send a draft, replace `HASH` with `data.video.sha256`. Use the returned `data.publishId` for `PUBLISH_ID`.

```sh
cli-uploader upload clip.mp4 -p tiktok -a clips --expect-sha256 HASH --json
cli-uploader status PUBLISH_ID -a clips --json
```

Omit `--json` for progress on stderr. The CLI transfers the video only. Omit metadata, title, description and schedule flags. `UPLOADED` confirms transfer. `SEND_TO_USER_INBOX` means you can open the notification in TikTok, add a caption and choose an audience. Only `PUBLISH_COMPLETE` confirms posting. Check `failReason` for `FAILED`. Use `history` to recover a publish ID after interruption. Upload URLs are never persisted and interrupted TikTok transfers cannot resume. Check the inbox and status before clearing a failed job.

## Instagram Reels

The [Instagram setup guide](https://anwar.bd/cli-uploader/instagram-reels/) explains how to link an Instagram Business or Creator account to a Facebook Page. This CLI uses [Meta’s local file upload flow](https://github.com/fbsamples/reels_publishing_apis/tree/main/insta_reels_publishing_api_sample) with Facebook Login. Personal accounts, photos, carousels, Stories, drafts and scheduling are outside this Reel command.

Use Graph API Explorer to generate a Facebook user token with `pages_show_list`, `pages_read_engagement`, `instagram_basic` and `instagram_content_publish`. Grant access to the Page and Instagram account. Query `me/accounts?fields=id,name,instagram_business_account{id,username}`. For the matching username, replace `123456789` below with the outer Page ID. Save the user token alone in a private text file or pipe it from a secret manager with `--token-file -`.

```sh
cli-uploader auth instagram --account my-reels --page-id 123456789 --token-file "$HOME/instagram-token.txt"
cli-uploader doctor --account my-reels --online --json
```

Alternatively, use `cli-uploader auth instagram --account my-reels --facebook-account my-page` to copy a saved Page token that has Instagram permissions. Each alias keeps an independent credential in the OS credential store. Check the Instagram username and ID in the doctor result. Delete the temporary token file after verification. When a token expires, reconnect the Instagram alias.

Use an MP4 or MOV file with H.264 or HEVC video, 3–900 seconds long, at most 1 GB and up to 1920 pixels wide. Preview offline first. The description is the caption, including hashtags. An optional title appears above it. Add `--share-to-feed` to include the Reel in the feed. JSON fields are `title`, `description`, `visibility` and `shareToFeed`.

```sh
cli-uploader upload clip.mp4 -p instagram -a my-reels --description "Behind the scenes #studio" --visibility public --dry-run --json
```

**Publishing is immediate and public.** After review replace `--dry-run` with `--expect-sha256 HASH` from `data.video.sha256`. Keep `--visibility public` and the same settings. Use `cli-uploader status MEDIA_ID -a my-reels --json` with the returned `videoId` to retrieve the permalink.

For an interrupted processing wait, repeat the identical command to continue with the saved container. If the binary transfer itself fails, another attempt starts a new transfer. To inspect without publishing, run `cli-uploader status CONTAINER_ID --container -a my-reels --json`. A container marked `FINISHED` is ready for publication. A container marked `PUBLISHED` has already been posted. On an uncertain outcome, check Instagram before any retry.

## Facebook Pages

Use a Meta app with `pages_show_list`, `pages_read_engagement` and `pages_manage_posts`. The person granting access needs the `CREATE_CONTENT` task on the Page. Follow the [step-by-step setup guide](https://anwar.bd/cli-uploader/facebook-pages/) to obtain the numeric Page ID and its **Page access token**. For example, use `GET /me/accounts?fields=id,name,access_token,tasks` with a user token in Graph API Explorer and select the matching Page. Keep tokens out of Git, logs and chat.

Save just the Page token in a private text file or pipe it from a secret manager with `--token-file -`. Replace `123456789` with your Page ID and choose an unused alias.

```sh
cli-uploader auth facebook --account studio --page-id 123456789 --token-file "$HOME/.facebook-page-token"
cli-uploader doctor --account studio --online --json
cli-uploader upload clip.mp4 --platform facebook --account studio --title "Office comedy" --dry-run --json
```

The CLI verifies the Page identity and stores the token in the OS credential store. The input file stays in place. Delete a temporary token file after verification. In `accounts list`, `platform` identifies the provider and `channelId` holds the Page ID. Repeat sign-in for the same Page to replace an expired token. Use `accounts remove studio` to forget the local connection.

Remove `--dry-run` to send a **draft** to Facebook. Drafts are unpublished Page content. To post immediately, add `--visibility public`. To publish later, omit visibility and use `--schedule` with a timezone. Allow [10 minutes to 6 months](https://developers.facebook.com/docs/graph-api/reference/page/videos/) from upload completion. Preview the exact settings first. For example, after previewing a public post, replace `HASH` with `data.video.sha256`.

```sh
cli-uploader upload clip.mp4 -p facebook -a studio --title "Office comedy" --visibility public --dry-run --json
cli-uploader upload clip.mp4 -p facebook -a studio --title "Office comedy" --visibility public --expect-sha256 HASH
cli-uploader status VIDEO_ID --account studio --json
```

Page metadata JSON accepts `title`, `description`, `visibility` and `schedule`. A title is required. Uploads use the Page videos endpoint. Check processing and publication separately with `status`. Duplicate protection applies to drafts too. Publish an existing draft in Meta Business Suite.

## Facebook profiles

Meta [removed direct publishing to personal profiles](https://developers.facebook.com/docs/facebook-login/changelog/). Prepare the post locally without a Page token or account alias.

```sh
cli-uploader upload clip.mp4 -p facebook-profile --title "Office comedy" --description "Behind the scenes" --dry-run --json
```

Remove `--dry-run` to open Facebook in your default browser. Confirm your profile, attach the file from `video.path`, paste `postText`, choose the audience and publish there. The CLI sends no media, records no upload and returns `uploaded: false`. Omit `--json` for copyable text with line breaks. Only title and description are accepted as metadata.

## YouTube uploads

A fresh upload defaults to **private**, with subscriber notifications off. Use a title or a metadata JSON file. Explicit CLI flags override individual fields. Review the resolved account, schedule and visibility because a metadata file can request publication. A future schedule starts private and becomes **public** at the specified time through YouTube's [publishAt field](https://developers.google.com/youtube/v3/docs/videos#status.publishAt). Use an ISO timestamp with `Z` or an explicit offset.

```sh
cli-uploader upload ./video.mp4 --account cartoons --title "Office comedy" --dry-run --json
cli-uploader upload ./video.mp4 --account cartoons --title "Office comedy" --visibility private
cli-uploader status VIDEO_ID_HERE --account cartoons --json
cli-uploader history --json
```

For a different video scheduled in Dhaka time, preview the plan first. Remove `--dry-run` only when ready to send it. Use a future date.

```sh
cli-uploader upload ./next.mp4 --account cartoons --metadata examples/cartoon.json \
  --schedule "2030-01-15T20:00:00+06:00" --captions ./english.srt --language en --dry-run --json
```

- MP4, M4V, MOV, AVI, MKV and WebM are accepted locally. Shorts use YouTube's standard video upload endpoint.
- Metadata accepts `title`, `description`, `tags` (array), `category` (numeric string), `visibility`, `schedule`, `madeForKids`, `syntheticMedia`, `notifySubscribers`, `captions` and `language`. Unknown keys fail validation. Audience and synthetic-content declarations are omitted unless supplied. Use `upload --help` for flags.
- A caption path in metadata resolves relative to that file. A flag path resolves from the current directory. The CLI accepts one SRT or WebVTT track and checks for timed cues. YouTube processes it separately after upload.
- Use `--expect-sha256 HASH` to bind the transfer to the video reviewed in the preview. Review metadata separately. A successful upload returns a video ID and URL. Check processing and privacy with `status`.

## Video and Shorts thumbnails

With the channel connected, omit the image to read the current thumbnail URLs. Pass a PNG or JPEG with `--dry-run` to inspect it offline.

```sh
cli-uploader thumbnail VIDEO_ID_HERE --account cartoons --json
cli-uploader thumbnail VIDEO_ID_HERE cover.png --account cartoons --dry-run --json
```

After reviewing the video and image, replace `HASH` with `data.image.sha256` from the preview and run the update.

```sh
cli-uploader thumbnail VIDEO_ID_HERE cover.png --account cartoons --expect-sha256 HASH --json
```

The command checks channel ownership and successful processing before sending the image. Use 9:16 for Shorts. [YouTube accepts](https://developers.google.com/youtube/data/reference/rest/v3/thumbnails/set) files up to 50 MiB, or 2 MiB for Movies. A thumbnail change leaves visibility, metadata and the original video intact. If the upload result is uncertain, inspect the current thumbnail before trying again.

## Agent contract and recovery

For commands with `--json`, stdout carries one object. Success has `ok: true` and `data`. Failure exits nonzero and returns `ok: false` with `error.code`, `error.message` and optional `error.details`. Browser prompts go to stderr. Help and version are plain text.

The platform, destination account ID and file hash identify a job. Local SQLite state lives in `~/.local/share/cli-uploader/state.sqlite` by default. Keep it private because it includes metadata and unfinished [resumable upload URLs](https://developers.google.com/youtube/v3/guides/using_resumable_upload_protocol). `CLI_UPLOADER_HOME` changes the database directory only. Account aliases in the OS credential store are shared. Duplicate protection depends on using the same database.

| Result | Action |
| --- | --- |
| INTERRUPTED | Repeat the same command. YouTube reports the accepted byte range. Facebook resumes from the last saved chunk boundary. |
| DUPLICATE | Read the existing video ID and URL or TikTok publish ID. Renaming a file does not create a new upload. |
| BUSY | Let the active process finish. A subsequent invocation can recover after a crashed process. |
| PARTIAL | Check the returned ID before retrying. For YouTube, check Studio for the caption track. If missing, use `cli-uploader captions VIDEO_ID_HERE english.srt --language en --account cartoons`. |
| EXPIRED or CONFLICT | Check YouTube Studio, Meta Business Suite, Instagram or the TikTok inbox first. Only if the video is absent, use `history` and `clear-pending FINGERPRINT --checked-studio` before starting again. Completed jobs cannot be cleared by this command. |

## Development

The CLI uses Cobra. `plan.go` and `internal/media` validate inputs. `auth.go` manages Google OAuth and the credential store. `state.go` owns SQLite history and OS file locks. `youtube.go` implements YouTube publication. `facebook.go` handles Page tokens, uploads and manual profile sharing. `instagram.go` handles linked accounts and Reels. `tiktok_auth.go` and `tiktok.go` handle desktop OAuth and TikTok draft delivery. Keep future providers' authentication and media rules separate.

Run `go test ./...` and `go vet ./...`. Tests use tiny video fixtures, temporary databases, mock credentials and local HTTP servers. They require no live account.

## Distribution

To publish, update the version in `main.go`, `website/index.html` and `website/site.js`, commit, and push the matching `vX.Y.Z` tag. GitHub Actions tests all three systems before publishing the six platform archives, standalone skill ZIP and checksums to GitHub Releases. GitHub supplies source archives for the tag. The [package repository](https://github.com/anwarulislam/homebrew-tap) checks stable releases every six hours or on manual dispatch.

For a local build, from a clean checkout run `python3 tools/release.py` with Python 3 and Go installed. The script runs tests, then cross-compiles the six OS and CPU targets with CGO disabled. It puts four tarballs, two Windows ZIPs, a standalone skill ZIP and SHA-256 checksums in `website/downloads/`. Each platform archive includes the executable, setup guide, sample metadata, agent skill and dependency notices.

Serve the contents of `website/` under `/cli-uploader/` after generating the downloads. The page uses relative URLs. Keep that trailing slash or redirect to it. Download artifacts are generated locally and excluded from Git. There is no automatic deployment.

### Test setup prompts and refresh social previews

After changing the homepage or guide headings, regenerate the five 1200 × 630 cards from the local pages. Set `CHROME_PATH` to your Chrome executable and run these commands from the repository root with Node.js and npm installed.

```sh
npm install --prefix dist/cards playwright-core@1.66.1
NODE_PATH="$PWD/dist/cards/node_modules" node tools/test_setup_prompts.cjs
NODE_PATH="$PWD/dist/cards/node_modules" node tools/render_cards.cjs
python3 tools/check_site.py
```

Review the generated PNGs and commit them with the metadata changes. When replacing a cached image, update the version query in both `og:image` and `twitter:image`.

### Publish to anwar.bd

With Wrangler authenticated for the anwar.bd zone, stage the reviewed website commit and fetch the current release's exact downloads. Check that the versions match. Keep `_redirects` at the root of the Worker assets so Cloudflare applies the permanent redirects. Move any previous `dist/site` aside first. Run from the repository root.

```sh
set -e
tag=$(gh release view --json tagName --jq .tagName)
git fetch origin "refs/tags/$tag:refs/tags/$tag"
mkdir -p dist
mkdir dist/site
python3 tools/check_site.py
git archive --prefix=cli-uploader/ HEAD:website | tar -xf - -C dist/site
grep -Fq "<span class=\"version\">$tag</span>" dist/site/cli-uploader/index.html
mv dist/site/cli-uploader/_redirects dist/site/_redirects
gh release download "$tag" --dir dist/site/cli-uploader/downloads
(cd dist/site/cli-uploader/downloads && shasum -a 256 -c SHA256SUMS.txt)
wrangler deploy --dry-run
wrangler deploy
```

Only the two HTTPS routes for `/cli-uploader` and its subtree belong to this static Worker.
