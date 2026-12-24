// "name@version" to {name, version}; scoped names keep their leading "@" ("@scope/pkg@1.2.0").
export function splitPkg(spec) {
  const at = spec.lastIndexOf("@");
  return at > 0 ? { name: spec.slice(0, at), version: spec.slice(at + 1) } : { name: spec, version: "" };
}

export function generatePlaybook(data) {
  const lines = [
    "#!/bin/bash",
    `# basecamp playbook for ${data.meta?.hostname || "unknown"}`,
    `# Generated ${new Date(data.meta?.lastScan || Date.now()).toLocaleDateString()}`,
    "",
    "# === Homebrew ===",
    "if ! command -v brew &>/dev/null; then",
    '  /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"',
    "fi",
    "# A fresh install is not on PATH yet in this shell",
    'for b in /opt/homebrew/bin/brew /usr/local/bin/brew; do [ -x "$b" ] && eval "$($b shellenv)" && break; done',
    "",
    "# Packages: the Brewfile basecamp dotfiles keeps in your private repo",
    "# (restore it first: basecamp dotfiles init <url>)",
    "if [ -f ~/.basecamp/dotfiles/brew/Brewfile ]; then",
    "  brew bundle --file=~/.basecamp/dotfiles/brew/Brewfile",
    "fi",
    "",
    "# === macOS and app settings ===",
    "# Scripts basecamp dotfiles saves nightly; each one quits its app first.",
    "for f in ~/.basecamp/dotfiles/macos/defaults.sh ~/.basecamp/dotfiles/apps/*.sh; do",
    '  [ -f "$f" ] && bash "$f"',
    "done",
    "",
  ];

  const vscode = data.categories?.find((c) => c.id === "vscode");
  if (vscode?.items) {
    lines.push("# === VS Code Extensions ===");
    vscode.items
      .filter((i) => i.status !== "stale")
      .forEach((ext) => {
        // detail contains the extension ID (publisher.name or publisher.name@version)
        const id = ext.detail?.split("@")[0] || ext.name;
        lines.push(`code --install-extension ${id}`);
      });
    lines.push("");
  }

  const macos = data.categories?.find((c) => c.id === "macos");
  if (macos?.items) {
    lines.push("# === macOS Defaults ===");
    macos.items.forEach((pref) => {
      if (pref.systemNote && pref.systemNote.startsWith("defaults ")) {
        lines.push(pref.systemNote);
      }
    });
    lines.push("killall Dock Finder");
    lines.push("");
  }

  // Version managers
  const versions = data.categories?.find((c) => c.id === "versions");
  if (versions?.items) {
    const nvmItems = versions.items.filter((i) => i.versionManager === "nvm");
    if (nvmItems.length) {
      lines.push("# === Node.js via nvm ===");
      // nvm is a shell function, so a script has to load it before using it.
      lines.push('export NVM_DIR="$HOME/.nvm"');
      lines.push('if [ ! -s "$NVM_DIR/nvm.sh" ]; then');
      lines.push("  curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/v0.40.0/install.sh | bash");
      lines.push("fi");
      lines.push('. "$NVM_DIR/nvm.sh"');
      nvmItems.forEach((item) => {
        item.versions?.forEach((v) => {
          lines.push(`nvm install ${v.version}`);
          if (v.globals?.length) {
            lines.push(`nvm use ${v.version}`);
            const pkgNames = v.globals.map((g) => splitPkg(g).name);
            lines.push(`npm install -g ${pkgNames.join(" ")}`);
          }
        });
      });
      lines.push("");
    }

    const pyenvItems = versions.items.filter((i) => i.versionManager === "pyenv");
    if (pyenvItems.length) {
      lines.push("# === Python via pyenv ===");
      lines.push("if ! command -v pyenv &>/dev/null; then");
      lines.push("  brew install pyenv");
      lines.push("fi");
      lines.push('eval "$(pyenv init -)" # needed before pyenv shell');
      pyenvItems.forEach((item) => {
        item.versions?.forEach((v) => {
          lines.push(`pyenv install ${v.version}`);
          if (v.globals?.length) {
            lines.push(`pyenv shell ${v.version}`);
            const pkgNames = v.globals.map((g) => splitPkg(g).name);
            lines.push(`pip install ${pkgNames.join(" ")}`);
          }
        });
      });
      lines.push("");
    }
  }

  return lines.join("\n");
}
