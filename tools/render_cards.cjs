// Render the local site's header, example and call to action for link previews.
// Run with playwright-core on NODE_PATH and CHROME_PATH pointing to Chrome.
const { chromium } = require("playwright-core");
const { join } = require("node:path");
const { pathToFileURL } = require("node:url");
const { strict: assert } = require("node:assert");

const site = join(__dirname, "../website");
const examples = {
  "": 'clip.mp4 --title "Release notes" --dry-run',
  tiktok: "clip.mp4 --platform tiktok --dry-run",
  youtube: 'clip.mp4 --title "My first Short" --dry-run',
  "facebook-pages": 'clip.mp4 -p facebook --title "Demo" --dry-run',
  "instagram-reels": "reel.mp4 --platform instagram --dry-run",
};

async function render() {
  const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
  try {
    const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
    for (const [slug, args] of Object.entries(examples)) {
      await page.goto(pathToFileURL(join(site, "index.html")).href);
      if (slug) {
        const guide = await browser.newPage();
        await guide.goto(pathToFileURL(join(site, slug, "index.html")).href);
        const heading = await guide.locator("h1").innerText();
        await guide.close();
        await page.locator(".intro p").first().evaluate((p, title) => {
          p.textContent = title.replace(" from the command line", "\nfrom the command line");
        }, heading);
      }
      await page.evaluate(({ slug, args }) => {
        highlight(document.querySelector("#example"), "cli-uploader upload " + args);
        const actions = document.querySelector(".actions");
        document.querySelector(".hero").append(actions);
        actions.querySelector(".btn").textContent = slug ? "Get started →" : "Download now ↓";
        actions.querySelector(".secondary").textContent = "macOS · Linux · Windows";
      }, { slug, args });
      await page.addStyleTag({ content: `
        header, .intro .sub, .terminal-head, .console-foot, .output { display: none }
        .mast::before { background-size: 52px 52px }
        .hero { display: flex; flex-direction: column; align-items: start;
                height: 630px; padding: 0 28px; gap: 34px; justify-content: center }
        .intro { margin: 0 }
        h1 { font-size: 106px }
        .intro p { font-size: ${slug ? 44 : 39}px; line-height: 1.3; max-width: none; white-space: pre-line; text-wrap: balance }
        .terminal { width: 100%; border-radius: 12px }
        .command { font-size: 23px; padding: 24px; border: 0 }
        .command code { text-wrap: nowrap }
        .actions { margin: 0; gap: 32px }
        .btn { font-size: 30px; padding: 13px 30px; border-radius: 9px }
        .secondary { background: none; border: 0; color: var(--muted); font-size: 24px; padding: 0 }
      ` });
      await page.evaluate(() => document.fonts.ready);
      assert(await page.evaluate(() => {
        const command = document.querySelector(".command");
        const button = document.querySelector(".btn").getBoundingClientRect();
        return command.scrollWidth <= command.clientWidth && button.bottom <= 600;
      }), "Content exceeds card bounds for " + slug);
      await page.screenshot({ path: join(site, slug, "preview.png") });
    }
  } finally {
    await browser.close();
  }
}

render();
