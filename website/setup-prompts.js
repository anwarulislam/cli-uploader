// These prompts are plain text. Only the selected instructions go to the clipboard.
const setupGuides = {
  youtube: {
    name: "YouTube",
    path: "youtube",
    steps: `In Google Cloud, select the intended project or create a dedicated project. Enable YouTube Data API v3. Configure Google Auth Platform consent and add my account as a test user if the external app is in Testing. Create or reuse a Desktop app OAuth client. Download its JSON privately. Run cli-uploader auth youtube --account ALIAS --client-secrets "FILE" and let me authorize the intended channel. Omit --captions unless I requested subtitle management. Verify the channel name and ID.`,
  },
  facebook: {
    name: "Facebook Pages",
    path: "facebook-pages",
    steps: `Use a Facebook Page I manage. Personal profiles need no API setup and require manual sharing. In Meta for Developers, configure the Page management use case. In Graph API Explorer select that app and generate a user token with pages_show_list, pages_read_engagement and pages_manage_posts for the intended Page. Check that I have content creation access. Privately run GET me/accounts?fields=id,name,access_token,tasks. Match the Page by name and take its numeric ID and Page access token from the same entry. Save only that Page token, without quotes, to a private temporary file. Run cli-uploader auth facebook --account ALIAS --page-id PAGE_ID --token-file "FILE". Verify the Page name and ID.`,
  },
  instagram: {
    name: "Instagram Reels",
    path: "instagram-reels",
    steps: `Verify that the intended Instagram Business or Creator account is linked to a Facebook Page I manage. Ask before changing account type or linking accounts. If the matching saved Page already has Instagram publishing permissions, use cli-uploader auth instagram --account ALIAS --facebook-account PAGE_ALIAS. Otherwise configure Instagram API with Facebook Login in Meta for Developers. In Graph API Explorer select that app and generate a user token with instagram_basic, instagram_content_publish, pages_show_list and pages_read_engagement. Query me/accounts?fields=id,name,instagram_business_account{id,username} and match my username. Save only the Facebook user token from Explorer to a private temporary file. Run cli-uploader auth instagram --account ALIAS --page-id PAGE_ID --token-file "FILE" with the outer Facebook Page ID. Verify the Instagram username and nested Instagram ID.`,
  },
  tiktok: {
    name: "TikTok drafts",
    path: "tiktok",
    steps: `Configure my Desktop app in TikTok for Developers with Login Kit and the Content Posting API for inbox drafts. Register the exact redirect URI http://127.0.0.1:*/callback/ including the final slash. Request user.info.basic and video.upload only. Use a private JSON file containing my app's client_key and client_secret. Run cli-uploader auth tiktok --account ALIAS --client-secrets "FILE" and let me authorize the intended account. Verify the display name and app-specific account ID. Report any required app review. I will finish posting in TikTok myself.`,
  },
};

function setupPrompt(platform) {
  const guides = platform === "all" ? Object.values(setupGuides) : [setupGuides[platform]];
  const tasks = guides.map(({ name, path, steps }) =>
    `${name} setup guide — https://anwar.bd/cli-uploader/${path}/\n${steps}`
  );
  return [
    `Use your computer-use tools to set up cli-uploader on this machine for ${guides.map(g => g.name).join(", ")}. Do the browser and terminal work for me. This is setup only. Do not upload, schedule or publish anything, even as a test.`,
    `Run cli-uploader --version. If missing or outdated, install or upgrade it for my OS using https://anwar.bd/cli-uploader/#install and verify the version. Run cli-uploader accounts list --json. Reuse a working connection for the intended destination. Otherwise choose an unused alias per account. Replace all placeholders in the commands yourself. Never overwrite an unrelated connection.`,
    `Use the setup guides below and the official provider consoles they link to. Reuse suitable developer apps or create dedicated ones if needed. Ask me only for an ambiguous account choice or a step that requires me, such as sign-in, two-factor verification, consent or app review. Let me complete those steps directly in the provider's UI, then continue. Don't invent business details, enable billing or submit applications on my behalf.`,
    `Keep secrets out of chat, screenshots, logs, command arguments, shell history and repositories. Use private local files accessible only to my user or secure credential handoff. Pass file paths, never secret values, to the CLI. If your tools would expose a secret, let me handle just that step locally. Never ask me to paste credentials into chat. Clean up temporary secret files you created when finished. Preserve any files I provided.`,
    ...tasks,
    `For each account, run cli-uploader doctor --account ALIAS --online --json. Confirm data.verified is true and data.account matches the intended platform, name and ID. Report the alias and verified destination, or the specific blocker and next step. Continue with any other requested accounts. Do not claim publishing permissions were tested.`,
  ].join("\n\n");
}
