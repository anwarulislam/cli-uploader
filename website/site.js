const $ = (s) => document.querySelector(s);
const all = (s) => document.querySelectorAll(s);

// Existing releases, skills and bookmarks point to the original single-page guide.
if ($("#install")) {
  const guides = {
    tiktok: ["tiktok"],
    youtube: ["auth", "upload", "metadata", "thumbnails"],
    "facebook-pages": ["facebook", "facebook-upload", "facebook-profile"],
    "instagram-reels": ["instagram", "instagram-existing", "reels"],
  };
  function followGuide() {
    for (const [slug, anchors] of Object.entries(guides)) {
      if (anchors.includes(location.hash.slice(1))) {
        location.replace(`./${slug}/${location.search}${location.hash}`);
        return;
      }
    }
  }
  followGuide();
  addEventListener("hashchange", followGuide);
}

if ($("#install-code")) {
  const systems = {
    darwin: {
      name: "macOS",
      cpus: [
        ["arm64", "Apple silicon"],
        ["amd64", "Intel"],
      ],
    },
    linux: {
      name: "Linux",
      cpus: [
        ["amd64", "x64"],
        ["arm64", "ARM64"],
      ],
    },
    windows: {
      name: "Windows",
      cpus: [
        ["amd64", "x64"],
        ["arm64", "ARM64"],
      ],
    },
  };
  const unixInstall = $("#install-code").textContent;
  const arch = $("#arch");
  let platform;
  function download() {
    const name = "cli-uploader-" + platform + "-" + arch.value;
    const format = platform === "windows" ? ".zip" : ".tar.gz";
    const file = name + format;
    $("#format").textContent = format;
    if (platform !== "windows") {
      $("#install-code").textContent = unixInstall.replaceAll("cli-uploader-darwin-arm64", name);
    }
    $("#archive").href = "./downloads/" + file;
    $("#archive").title = file;
    $("#filename").textContent = file;
  }
  function choose(os) {
    platform = os;
    const win = os === "windows";
    all("[data-os]").forEach((b) => b.setAttribute("aria-pressed", b.dataset.os === os));
    arch.replaceChildren(...systems[os].cpus.map(([value, name]) => new Option(name, value)));

    $("#note").textContent = win
      ? "Extract the ZIP and run this in PowerShell from the extracted folder."
      : "Run these commands in the folder containing the downloaded archive.";
    if (win) {
      $("#install-code").textContent =
        '$dir = "$HOME\\bin"\nNew-Item -ItemType Directory -Force $dir\nCopy-Item .\\cli-uploader.exe $dir\n$env:Path = "$dir;$env:Path"\ncli-uploader --version';
    }
    $("#path-note").textContent = win
      ? "Add your user bin folder to Path in Environment Variables for future sessions."
      : "Keep the export line in your shell profile for new sessions.";
    download();
  }
  all("[data-os]").forEach((b) => b.addEventListener("click", () => choose(b.dataset.os)));
  arch.addEventListener("change", download);
  const agent = navigator.userAgent;
  choose(
    /Windows/.test(agent) ? "windows" : /Linux/.test(agent) && !/Android/.test(agent) ? "linux" : "darwin",
  );
}

if ($("#facebook-schedule")) {
  // Keep the example inside the Page API's scheduling window.
  const schedule = $("#facebook-schedule");
  const nextWeek = new Date(Date.now() + 7 * 86400000);
  schedule.textContent = schedule.textContent.replace("YYYY-MM-DD", nextWeek.toISOString().slice(0, 10));
}

all("article pre").forEach((pre) => {
  const code = pre.querySelector("code");
  const btn = document.createElement("button");
  btn.type = "button";
  btn.className = "copy";
  btn.setAttribute("aria-label", "Copy example");
  const icon = '<svg aria-hidden="true"><use href="#copy"/></svg>';
  btn.innerHTML = icon;
  pre.append(btn);
  bindCopy(btn, code);
});
function bindCopy(btn, code, success = "✓") {
  const icon = btn.innerHTML;
  let timer;
  function reset() {
    clearTimeout(timer);
    btn.innerHTML = icon;
    $("#notice").textContent = "";
  }
  btn.addEventListener("click", async () => {
    reset();
    const text = code.textContent;
    try {
      await navigator.clipboard.writeText(text);
      if (text !== code.textContent) return;
      btn.textContent = success;
      $("#notice").textContent = "Copied to clipboard";
    } catch {
      if (text !== code.textContent) return;
      const details = code.closest("details");
      if (details) details.open = true;
      const range = document.createRange();
      range.selectNodeContents(code);
      const selection = getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      btn.textContent = /Mac/.test(navigator.userAgent) ? "⌘C" : "^C";
      $("#notice").textContent = "Text selected. Use your copy shortcut.";
    }
    timer = setTimeout(reset, 1800);
  });
  return reset;
}

const links = Array.from(all('aside a[href^="#"]'));
const jump = $(".jump select");
all("aside a").forEach((link) => jump.add(new Option(link.textContent, link.getAttribute("href"))));
jump.addEventListener("change", () => {
  location.assign(jump.value);
  jump.selectedIndex = 0;
});
function active() {
  const current =
    window.innerHeight + scrollY >= document.documentElement.scrollHeight - 2
      ? links.at(-1)
      : (links.filter((a) => $(a.hash).getBoundingClientRect().top < 150).at(-1) ?? links[0]);
  links.forEach((a) => {
    a.classList.toggle("active", a === current);
    if (a === current) a.setAttribute("aria-current", "location");
    else a.removeAttribute("aria-current");
  });
}
addEventListener("scroll", active, { passive: true });
active();

function highlight(code, text, isJSON = false) {
  const syntax = isJSON
    ? /("(?:\\.|[^"\\])*"(?=:)|"(?:\\.|[^"\\])*"|\b(?:true|false|null|\d+(?:\.\d+)?)\b)/g
    : /(cli-uploader\b|--[\w-]+|"[^"\n]*")/g;
  const parts = text.split(syntax).map((part, index, arr) => {
    if (index % 2 === 0) return document.createTextNode(part);
    const token = document.createElement("span");
    token.textContent = part;
    token.className =
      isJSON && arr[index + 1].startsWith(":")
        ? "key"
        : part.startsWith('"')
          ? "string"
          : part.startsWith("--")
            ? "flag"
            : part === "cli-uploader"
              ? "bin"
              : "value";
    return token;
  });
  code.replaceChildren(...parts);
}

if ($("#full-output")) {
  // These examples only render text. The browser never reads or sends a video.
  const output = $("#full-output");
  const command = $("#example");
  const expand = $("#expand");
  const plan = JSON.parse($(".output code").textContent);
  const examples = {
    preview: {
      command: 'cli-uploader upload clip.mp4 --title "Release notes" --dry-run',
      result: plan,
    },
    schedule: {
      command:
        'cli-uploader upload clip.mp4 --title "Release notes" --schedule "2030-01-15T20:00:00+06:00" --dry-run',
      result: {
        ...plan,
        metadata: { ...plan.metadata, schedule: "2030-01-15T14:00:00.000Z" },
      },
    },
    doctor: {
      command: "cli-uploader doctor",
      result: { account: null, media: "built-in", ready: false, verified: false, version: "0.7.0" },
    },
  };

  function setExpanded(open) {
    output.classList.toggle("expanded", open);
    expand.setAttribute("aria-expanded", String(open));
    expand.textContent = open ? "Collapse ↑" : "Show full output ↓";
    output.scrollTop = 0;
  }
  function demo(name) {
    all("[data-demo]").forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.demo === name)));
    const item = examples[name];
    highlight(command, item.command);
    highlight($(".output code"), JSON.stringify(item.result, null, 2), true);
    setExpanded(false);
    expand.hidden = name === "doctor";
  }
  all("[data-demo]").forEach((b) => b.addEventListener("click", () => demo(b.dataset.demo)));
  expand.addEventListener("click", () => setExpanded(!output.classList.contains("expanded")));
  bindCopy($(".terminal .copy"), command);
  demo("preview");
}
all("article pre code").forEach((code) => {
  if (code.id !== "install-code") highlight(code, code.textContent, code.textContent.startsWith("{"));
});

const setup = $("#agent-setup");
if (setup) {
  const select = $("#setup-platform");
  const promptText = $("#setup-text");
  const reset = bindCopy($("#copy-setup"), promptText, "✓ Prompt copied");
  promptText.textContent = setupPrompt(setup.dataset.platform);
  if (select) {
    for (const [value, guide] of Object.entries(setupGuides)) {
      select.add(new Option(guide.name, value));
    }
    select.add(new Option("All four platforms", "all"));
    select.value = setup.dataset.platform;
    select.addEventListener("change", () => {
      reset();
      promptText.textContent = setupPrompt(select.value);
    });
  }
}
