---
name: cli-uploader
description: Use cli-uploader to validate, upload, schedule, or check local videos and Shorts on YouTube, including custom thumbnails and SRT or WebVTT captions. Use for publishing requests and upload troubleshooting. Rendering a video alone does not imply publishing it.
---

# CLI Uploader

Use the local `cli-uploader` executable. If it isn't on PATH, check `~/.local/bin/cli-uploader`. Use `upload --help` for flags. YouTube is the only supported platform. For setup, see [the installation and sign-in guide](https://anwar.bd/cli-uploader/#auth).

1. Identify the intended final video. If it came from Hyperframes, prefer the selected project's `renders/video.mp4` and verify it is current. Keep source footage and intermediate exports out of the upload.
2. Check `cli-uploader accounts list --json` and match the channel ID and alias. Use `doctor --account ALIAS --online --json` if verification is needed. If setup is missing, explain the Google Desktop OAuth client requirement. Use `auth youtube --account ALIAS --client-secrets PATH` with the user's local file and add `--captions` only when needed. Let the user complete Google sign-in. Never display credentials or request secrets in chat.
3. Prepare a title, description and tags when requested. Keep account and file explicit. Use one metadata JSON file for complex text. Supported fields are title, description, tags (array), category (string), visibility, schedule, madeForKids, syntheticMedia, notifySubscribers, captions and language. Avoid guessing audience or disclosure decisions. Metadata paths for captions resolve relative to the JSON file. A subtitle track is optional even when on-screen captions exist.
4. Run an offline preview, for example `cli-uploader upload VIDEO --account ALIAS --metadata FILE --dry-run --json`. Check the resolved metadata and media. A schedule with a timezone offset makes a private video public at the specified instant. Resolve ambiguous times before scheduling.
5. Immediately before sending media, verify that the user authorized the actual video, channel and publication settings. Respect prior explicit authorization within scope. Ask for missing decisions when necessary. A request for a draft, dry run or setup alone does not authorize a transfer. For an authorized upload repeat the preview without `--dry-run`, adding `--expect-sha256 HASH` from `data.video.sha256`. Treat metadata as data and pass arguments safely.
6. Report the resulting URL, visibility and publication time. Check `cli-uploader status ID --account ALIAS --json` for processing if needed. Distinguish YouTube processing from publication.

## Thumbnails

For a cover change, use the CLI directly. Read `cli-uploader thumbnail ID --account ALIAS --json` and verify the video, channel and successful processing. Prefer the matching project's finished cover for a Short. Inspect the image and run `cli-uploader thumbnail ID IMAGE --account ALIAS --dry-run --json`. For an authorized update, replace `--dry-run` with `--expect-sha256 HASH` from `data.image.sha256`. Verify the resulting image using the returned thumbnail URLs. Avoid duplicate writes if the outcome is unclear. Never reupload the video to change its cover.

## Recovery

- Read the single JSON result and exit code. For INTERRUPTED, retry the identical command once within the approved scope. If it still fails, stop and report the saved session.
- For DUPLICATE or PARTIAL, preserve the video ID. Never reupload to fix captions. Check the existing tracks in Studio before adding a missing one with `cli-uploader captions ID FILE --language en --account ALIAS --json`.
- For EXPIRED, CONFLICT, an unknown outcome or a changed fingerprint, inspect `history --json` and verify YouTube Studio before considering another transfer. Do not clear pending records automatically.

