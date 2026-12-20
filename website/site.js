const $ = (s) => document.querySelector(s);
const all = (s) => document.querySelectorAll(s);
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
const original = $("#install-code").textContent;
const arch = $("#arch");
let platform;
function download() {
  const file = "cli-uploader-" + platform + "-" + arch.value + ".zip";
  $("#zip").href = "./downloads/" + file;
  $("#zip").title = file;
}
function choose(os) {
  platform = os;
  const win = os === "windows";
  all("[data-os]").forEach((b) => b.setAttribute("aria-pressed", b.dataset.os === os));
  arch.replaceChildren(...systems[os].cpus.map(([value, name]) => new Option(name, value)));
  $("#instructions").textContent = "Install on " + systems[os].name;
  $("#note").textContent = win
    ? "Extract the ZIP and run this in PowerShell from the extracted folder."
    : "Extract the ZIP and run these commands in the extracted folder.";
  $("#install-code").textContent = win
    ? '$dir = "$HOME\\bin"\nNew-Item -ItemType Directory -Force $dir\nCopy-Item .\\cli-uploader.exe $dir\n$env:Path = "$dir;$env:Path"\ncli-uploader --version'
    : original;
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
all("pre").forEach((pre) => {
  const code = pre.querySelector("code");
  const btn = document.createElement("button");
  btn.type = "button";
  btn.className = "copy";
  btn.setAttribute("aria-label", "Copy example");
  const icon = '<svg aria-hidden="true"><use href="#copy"/></svg>';
  btn.innerHTML = icon;
  let timer;
  btn.addEventListener("click", async () => {
    clearTimeout(timer);
    try {
      await navigator.clipboard.writeText(code.textContent);
      btn.textContent = "✓";
      $("#notice").textContent = "Copied to clipboard";
    } catch {
      const range = document.createRange();
      range.selectNodeContents(code);
      const selection = getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      btn.textContent = "⌘/Ctrl+C";
      $("#notice").textContent = "Text selected. Use your copy shortcut.";
    }
    timer = setTimeout(() => {
      btn.innerHTML = icon;
      $("#notice").textContent = "";
    }, 1800);
  });
  pre.append(btn);
});
const links = Array.from(all("aside a"));
function active() {
  const current = links.filter((a) => $(a.hash).getBoundingClientRect().top < 150).at(-1);
  links.forEach((a) => a.classList.toggle("active", a === current));
}
addEventListener("scroll", active, { passive: true });
active();
