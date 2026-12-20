import { Failure, type Plan } from "./plan";
import type { Account, State } from "./state";
import { transfer, addCaptions, type Requester } from "./providers/youtube";

export async function publish(
  p: Plan,
  account: Account,
  state: State,
  request: Requester,
) {
  if (p.metadata.captions && !account.captions)
    throw new Failure(
      "SCOPE",
      "Sign in with auth youtube --captions before uploading subtitles",
    );
  const job = state.acquire(p, account.channelId);
  try {
    const video = await transfer(p, job, request);
    if (!p.metadata.captions) return video;
    try {
      const caption = await addCaptions(
        video.videoId,
        p.metadata.captions,
        p.metadata.language!,
        request,
      );
      return { ...video, ...caption };
    } catch (e) {
      throw new Failure(
        "PARTIAL",
        "Video uploaded. Check subtitle tracks in Studio, then use the captions command only if missing.",
        {
          ...video,
          reason: e instanceof Failure ? e.message : "Unknown caption status",
        },
      );
    }
  } finally {
    job.release();
  }
}
