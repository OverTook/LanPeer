---
description: Install or update the lanpeer program on this PC and register its background service
disable-model-invocation: true
---

Set up lanpeer on this PC. Work in the user's language and keep it brief.

1. Tell the user what is about to happen: the script downloads the lanpeer release matching this plugin's version from GitHub, checks its SHA-256, puts the program in `~/.local/bin` (or replaces the copy already on PATH), and registers a background service that listens on the LAN (TCP 47801 and UDP 47800 by default).
2. Run the script for this OS, unmodified:
   - Windows: `powershell -NoProfile -ExecutionPolicy Bypass -File "${CLAUDE_PLUGIN_ROOT}/scripts/setup.ps1"`
   - macOS or Linux: `sh "${CLAUDE_PLUGIN_ROOT}/scripts/setup.sh"`
3. If it fails, show the error and stop. A download error usually means this PC cannot access the repository: ask the user to run `gh auth login`, then try again. Do not skip the checksum or fetch the program from anywhere else.
4. If it warns that the folder is not on PATH, explain how to add it and offer to do so. The hooks cannot run until it is, and Claude Code must be restarted afterwards.
5. If it printed firewall commands, show them for the user to run themselves. Never run them, and never change firewall settings.
6. Finish by telling the user to start a new session, because the secret reaches the service only when a session starts, and then to run `lanpeer doctor`. Never ask for the secret or print it; it is entered in the plugin's options.
