// Run with the same Chrome and playwright-core setup as render_cards.cjs.
const assert = require("node:assert/strict");
const { join } = require("node:path");
const { pathToFileURL } = require("node:url");
const { chromium } = require("playwright-core");

const platforms = {
  youtube: ["youtube", "YouTube Data API v3", "--client-secrets"],
  facebook: ["facebook-pages", "pages_manage_posts", "--token-file"],
  instagram: ["instagram-reels", "instagram_content_publish", "--facebook-account"],
  tiktok: ["tiktok", "video.upload", "http://127.0.0.1:*/callback/"],
};

async function test() {
  const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e));
    // Keep the user's clipboard intact. Exercise both browser permission outcomes.
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: { async writeText(text) {
          if (window.denyCopy) throw new Error("Clipboard disabled");
          window.copied = text;
        } },
      });
    });
    const open = (slug) => page.goto(pathToFileURL(join(__dirname, "../website", slug, "index.html")).href);
    const button = page.locator("#copy-setup");
    const preview = page.locator("#setup-text");
    async function copy() {
      await button.click();
      const text = await preview.textContent();
      assert.equal(await page.evaluate(() => window.copied), text);
      assert.match(text, /cli-uploader doctor --account ALIAS --online --json/);
      assert.match(text, /Do not upload, schedule or publish/);
      assert.match(text, /Never ask me to paste credentials into chat/);
      return text;
    }

    await open("");
    const prompts = {};
    for (const platform of [...Object.keys(platforms), "all"]) {
      await page.selectOption("#setup-platform", platform);
      assert.equal(await button.innerText(), "Copy setup prompt");
      const text = await copy();
      for (const [name, [slug, ...terms]] of Object.entries(platforms)) {
        const included = platform === name || platform === "all";
        for (const term of [`cli-uploader auth ${name} `, `https://anwar.bd/cli-uploader/${slug}/`]) {
          assert.equal(text.includes(term), included, platform + " " + term);
        }
        if (included) for (const term of terms) assert(text.includes(term), term);
      }
      prompts[platform] = text;
    }

    await page.setViewportSize({ width: 320, height: 700 });
    for (const [platform, [slug]] of Object.entries(platforms)) {
      await open(slug);
      assert.equal(await copy(), prompts[platform]);
      await page.evaluate(() => { window.denyCopy = true; });
      await button.click();
      assert(await preview.isVisible());
      assert.equal(await page.evaluate(() => getSelection().toString()), prompts[platform]);
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    assert.deepEqual(errors, []);
    console.log("Verified the platform selector, all four guides, prompt text and manual copy fallback.");
  } finally {
    await browser.close();
  }
}

test();
