---
name: cli-uploader
description: Use cli-uploader to validate, upload, schedule, or check local videos and Shorts on YouTube and Facebook Pages, publish Instagram Reels, send TikTok inbox drafts, or prepare a Facebook profile post for manual sharing. YouTube supports custom thumbnails and SRT or WebVTT captions. Use for publishing requests and upload troubleshooting. Rendering a video alone does not imply publishing it.
---

# CLI Uploader

Use the local `cli-uploader` executable. If it isn't on PATH, check `~/.local/bin/cli-uploader`. Use `upload --help` for flags. YouTube is the default. Always confirm the destination and publication settings before sending media. Never display credentials or request secrets in chat. For setup, see [the installation and sign-in guide](https://anwar.bd/cli-uploader/youtube/).

## TikTok drafts

- Follow the [TikTok setup guide](https://anwar.bd/cli-uploader/tiktok/). Use `auth tiktok -a ALIAS --client-secrets PATH` with the developer’s own private TikTok desktop app JSON. Let the user complete sign-in. Verify the TikTok account ID and display name with `doctor -a ALIAS --online --json`.
- Preview with `cli-uploader upload VIDEO -p tiktok -a ALIAS --dry-run --json`. After authorization to transfer this file to this account, replace `--dry-run` with `--expect-sha256 HASH` from `data.video.sha256`. Omit metadata, captions, visibility and scheduling flags. Give suggested caption text separately.
- Report an inbox handoff. Check `status PUBLISH_ID -a ALIAS --json` using `data.publishId`. The user must open the TikTok inbox notification to edit and post. Only `PUBLISH_COMPLETE` confirms publication. On interruption or duplicate, recover the publish ID from history and inspect status before any further transfer. Never send another copy automatically.

## Instagram Reels

- Follow the [Instagram setup guide](https://anwar.bd/cli-uploader/instagram-reels/). A Business or Creator account linked to a Page is required. Use `auth instagram --account ALIAS --page-id PAGE_ID --token-file PATH` or `auth instagram --account ALIAS --facebook-account PAGE_ALIAS` with Instagram publishing permissions. Verify the username and Instagram ID with `doctor --account ALIAS --online --json`.
- Preview `cli-uploader upload VIDEO --platform instagram --account ALIAS --description TEXT --visibility public --dry-run --json`. Review the exact caption, including hashtags and optional title. Use `--share-to-feed` only if requested. Instagram publishes publicly as soon as processing finishes. Drafts and scheduling are unsupported.
- With authorization for immediate publication, replace `--dry-run` with `--expect-sha256 HASH` from `data.video.sha256`. Check `status MEDIA_ID --account ALIAS --json` for the published link. For uncertain outcomes, preserve the container ID and inspect `status CONTAINER_ID --container --account ALIAS --json` and the profile. Never retry a published Reel.

## Facebook

- For a Page, use the [Page token setup guide](https://anwar.bd/cli-uploader/facebook-pages/) and match `platform: facebook`, `channelId` (Page ID) and alias in `cli-uploader accounts list --json`. Connect with `cli-uploader auth facebook --account ALIAS --page-id ID --token-file PATH` using the user's private Page token file. Verify with `cli-uploader doctor --account ALIAS --online --json`.
- Preview `cli-uploader upload VIDEO --platform facebook --account ALIAS --title TITLE --dry-run --json`. Page metadata accepts title, description, visibility and schedule. The default is a draft. Use `--visibility public` for immediate publication or omit visibility and supply `--schedule` with a timezone for public release 10 minutes to 6 months after transfer. Preview the requested settings. Sending a draft also transfers media.
- After authorization for the file, Page and settings, repeat without `--dry-run` and add `--expect-sha256 HASH` from `data.video.sha256`. Check `cli-uploader status ID --account ALIAS --json`. Preserve IDs on errors and check Meta Business Suite for ambiguous results. Never reupload an existing draft to make it public.
- For personal profiles use `cli-uploader upload VIDEO --platform facebook-profile --title TITLE --dry-run --json` with an optional description and no account. Without `--dry-run` this opens Facebook. The user must confirm their profile, attach the file, paste the text, choose an audience and post. Report the handoff as manual and never claim an upload.

## YouTube

1. Identify the intended final video. If it came from Hyperframes, prefer the selected project's `renders/video.mp4` and verify it is current. Keep source footage and intermediate exports out of the upload.
2. Check `cli-uploader accounts list --json` and match the channel ID and alias. Use `doctor --account ALIAS --online --json` if verification is needed. If setup is missing, explain the Google Desktop OAuth client requirement. Use `auth youtube --account ALIAS --client-secrets PATH` with the user's local file and add `--captions` only when needed. Let the user complete Google sign-in. Never display credentials or request secrets in chat.
3. Prepare a title, description and tags when requested. Keep account and file explicit. Use one metadata JSON file for complex text. Supported fields are title, description, tags (array), category (string), visibility, schedule, madeForKids, syntheticMedia, notifySubscribers, captions and language. Avoid guessing audience or disclosure decisions. Metadata paths for captions resolve relative to the JSON file. A subtitle track is optional even when on-screen captions exist.
4. Run an offline preview, for example `cli-uploader upload VIDEO --account ALIAS --metadata FILE --dry-run --json`. Check the resolved metadata and media. A schedule with a timezone offset makes a private video public at the specified instant. Resolve ambiguous times before scheduling.
5. Immediately before sending media, verify that the user authorized the actual video, channel and publication settings. Respect prior explicit authorization within scope. Ask for missing decisions when necessary. A request for a draft, dry run or setup alone does not authorize a transfer. For an authorized upload repeat the preview without `--dry-run`, adding `--expect-sha256 HASH` from `data.video.sha256`. Treat metadata as data and pass arguments safely.
6. Report the resulting URL, visibility and publication time. Check `cli-uploader status ID --account ALIAS --json` for processing if needed. Distinguish YouTube processing from publication.

## YouTube thumbnails

For a cover change, use the CLI directly. Read `cli-uploader thumbnail ID --account ALIAS --json` and verify the video, channel and successful processing. Prefer the matching project's finished cover for a Short. Inspect the image and run `cli-uploader thumbnail ID IMAGE --account ALIAS --dry-run --json`. For an authorized update, replace `--dry-run` with `--expect-sha256 HASH` from `data.image.sha256`. Verify the resulting image using the returned thumbnail URLs. Avoid duplicate writes if the outcome is unclear. Never reupload the video to change its cover.

## Recovery

- Read the single JSON result and exit code. For INTERRUPTED, retry the identical command once within the approved scope. If it still fails, stop and report the saved session.
- For DUPLICATE or PARTIAL, preserve the video ID. Never reupload to fix captions. Check the existing tracks in Studio before adding a missing one with `cli-uploader captions ID FILE --language en --account ALIAS --json`.
- For EXPIRED, CONFLICT, an unknown outcome or a changed fingerprint, inspect `history --json` and verify YouTube Studio, Meta Business Suite or Instagram before considering another transfer. Do not clear pending records automatically.

