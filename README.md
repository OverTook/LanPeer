<div align="center">

# 🛰️ lanpeer

**Let the Claude Code sessions on all your PCs talk to each other**

Another PC on the same LAN, or another account on the same PC:<br>
they show up in the built-in `ListAgents` and answer to `SendMessage`.

![Claude Code](https://img.shields.io/badge/Claude_Code-2.1.224+-D97757?logo=claude&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/Windows_·_macOS_·_Linux-444)
![Encryption](https://img.shields.io/badge/XChaCha20--Poly1305-2E7D32)
[![License](https://img.shields.io/badge/License-MIT-blue)](LICENSE)

[Install](#-install) · [Usage](#-usage) · [Configuration](#%EF%B8%8F-configuration) · [Held messages](#-held-messages) · [Security](#-security) · [Troubleshooting](#-troubleshooting) · [Uninstall](#-uninstall)

<img src="docs/demo.gif" alt="A Claude Code session on a desktop asks a session on a laptop about an API change, gets the answer, and fixes the code" width="100%">

<sub>Real Claude Code sessions and lanpeer. The laptop is a Linux container, and model replies are scripted.</sub>

</div>

---

When Claude calls `ListAgents`, sessions on your other PCs and accounts appear below the built-in ones, in the same format:

```text
Peer sessions (1):
  frontend-fix [286d4e]  ·  interactive  ·  idle  ·  started 19s ago

Peer sessions on the user's other PCs (1) — SendMessage `to` is the lanpeer-… name; the brackets hold the session's title:
  lanpeer-macbook-7e68 [payment-api]  ·  interactive  ·  busy  ·  started 2h ago

Peer sessions under the user's other accounts on this PC (1) — SendMessage `to` is the lanpeer-… name; the brackets hold the session's title:
  lanpeer-desktop-f926 [checkout-bug]  ·  interactive  ·  waiting  ·  started 5m ago
```

## ✨ Features

| | |
|---|---|
| 🔌 **No new tools** | Claude keeps using `ListAgents` and `SendMessage` as it already does |
| 👥 **Works across accounts** | Sessions connect when they share a secret, whatever account they use |
| 📡 **Automatic discovery** | PCs on the same LAN find each other within seconds. On restricted networks, list addresses by hand |
| 🔒 **Encrypted** | Messages and session details are encrypted, and replayed packets are rejected |
| ✋ **Bypass protection** | Messages to sessions that skip permission prompts are held, not injected |
| 📦 **One binary** | The daemon, hooks and CLI are all in `lanpeer` |

## 🧭 How it works

```mermaid
flowchart LR
  subgraph A["💻 PC A"]
    S1["Claude Code session"] -- hooks --> D1["lanpeer daemon"]
  end
  subgraph B["🖥️ PC B"]
    D2["lanpeer daemon"] -- "socket / pipe" --> S2["Claude Code session"]
  end
  D1 <== "LAN, encrypted" ==> D2
```

Replies take the same path in reverse. If the daemon is not running, Claude Code's original results are left untouched.

## 🚀 Install

Do this **on every PC**. You need Claude Code 2.1.224 or later (2.1.234 on native Windows).

> [!IMPORTANT]
> lanpeer opens ports and broadcasts on the network. Before using it at work, check that your company's security policy allows this, and use different secrets for work and home.

**1. Pick a secret.** Create one long random value and use it on every PC and account, for example with `openssl rand -base64 32` or a password manager.

**2. Install the plugin.** Run this inside Claude Code and enter the secret when asked. If you use several accounts, repeat it for each one.

```text
/plugin marketplace add OverTook/LanPeer
/plugin install lanpeer@lanpeer
```

**3. Set up this PC.** Start a new session and run:

```text
/lanpeer:setup
```

Claude downloads the program for your OS, checks it, and registers the background service. Until this is done, Claude Code reports hook errors because the program is missing. On Windows, Claude also shows you firewall commands to run yourself in an administrator PowerShell.

**4. Start another new session** so the service receives your secret, then check the setup:

```sh
lanpeer doctor
```

To update, update the plugin and run `/lanpeer:setup` again. Your keys and settings are kept.

<details>
<summary>Installing the program by hand</summary>

<br>

Download the file for your PC from the [latest release](https://github.com/OverTook/LanPeer/releases/latest).

| | Intel / AMD | ARM |
|---|---|---|
| Windows | `lanpeer-windows-amd64.zip` | `lanpeer-windows-arm64.zip` |
| macOS | `lanpeer-darwin-amd64.tar.gz` | `lanpeer-darwin-arm64.tar.gz` (Apple silicon) |
| Linux | `lanpeer-linux-amd64.tar.gz` | `lanpeer-linux-arm64.tar.gz` |

Extract it, move `lanpeer` (`lanpeer.exe` on Windows) to a folder on your PATH such as `~/.local/bin`, and run `lanpeer install`.

The binaries are not code-signed. If you downloaded with a browser on macOS, clear the download flag with `xattr -d com.apple.quarantine ~/.local/bin/lanpeer`. On Windows, SmartScreen may ask you to confirm.

</details>

<details>
<summary>Building from source</summary>

<br>

With Go 1.26 or later, this installs to `~/go/bin`, which must be on your PATH:

```sh
git clone https://github.com/OverTook/LanPeer.git
cd LanPeer
go install .
lanpeer install
```

</details>

## 💬 Usage

Just ask Claude:

> Ask the session on my MacBook whether the API response format changed.

Remote sessions are addressed as `lanpeer-<PC name>-<4 characters>`. The brackets show the title you set with `/rename`, or one based on the folder. Changes to the title and status show up within a few seconds.

> [!NOTE]
> A successful send means the receiving daemon wrote the message to the session's socket. It does not mean the message was read.

| Command | What it does |
|---|---|
| `lanpeer status` | Shows the daemon's state and the sessions on this PC |
| `lanpeer peers` | Lists the sessions found on the LAN |
| `lanpeer inbox` | Shows held messages. Up to 100 are kept, in memory only, until the daemon restarts |
| `lanpeer doctor` | Checks versions, daemon, ports, firewall and peers |
| `lanpeer keygen` | Generates a random secret |
| `lanpeer install` / `uninstall` | Registers the service / removes the service, keys and plugin |

## ⚙️ Configuration

Optional. To change the defaults, create `config.toml` in this folder:

| OS | Folder |
|---|---|
| Windows | `%AppData%\lanpeer` |
| macOS | `~/Library/Application Support/lanpeer` |
| Linux | `~/.config/lanpeer` |

```toml
peers = ["192.168.0.10:47801"]  # for networks that block broadcasts
allow_bypass = false            # true turns off holding (see below)
udp_port = 47800                # must match on every PC
tcp_port = 47801
bind = "0.0.0.0"
```

Changes to `peers` and `allow_bypass` apply within seconds. For the rest, run `lanpeer install` again.

## ✋ Held messages

| Receiving session | What happens |
|---|---|
| default, acceptEdits, auto, dontAsk, plan | Delivered right away |
| `bypassPermissions`, or plan mode entered from it | Held |
| Permission mode not known yet (before the first prompt) | Held |

Read held messages with `lanpeer inbox`. They are not delivered later.

> [!WARNING]
> lanpeer learns a session's permission mode when you send a prompt or Claude uses a tool. **If you switch an idle session to bypass, lanpeer still goes by the old mode until your next prompt.** On Windows, Claude Code shows no approval dialog of its own for these messages, so any that arrive in between go straight in.

- On macOS and Linux, Claude Code asks for approval in bypass sessions even with `allow_bypass = true`. lanpeer never changes your `crossSessionInbound` setting.
- To stop loops, each sending session is limited to 10 messages a minute, and identical messages repeated within a minute are dropped.
- Messages can be up to 64 KB.

## 🔒 Security

Any device that knows the secret is treated as yours.

| Data | On the LAN |
|---|---|
| Message text, session titles, types, status and start times | 🔒 Encrypted (XChaCha20-Poly1305) |
| PC name, 4-character session ID, port | 👀 **Readable by anyone** (signed only) |
| Secret | 🚫 Never sent |

- The signing and encryption keys are derived from the secret with scrypt and HKDF. The daemon stores only the derived key; the secret stays in Claude Code's credential store.
- Timestamps and nonces are checked so that replayed packets are rejected.
- A short password can be guessed offline from captured announcements. Use `lanpeer keygen` instead.

## 🩺 Troubleshooting

Run `lanpeer doctor` first.

<details>
<summary><b>My other PC doesn't show up</b></summary>

<br>

- Use the same lanpeer version on every PC. Versions 0.1.0 and 0.1.1 cannot see 0.1.2 or later.
- Check that every PC uses the same secret. The daemon keeps one key per PC, so if accounts on one PC use different secrets, the session started last wins.
- PCs whose clocks differ by more than 60 seconds cannot see each other.
- If your network blocks broadcasts, add the other PC's address to `peers`.

</details>

<details>
<summary><b>A session on this PC has no lanpeer name in the list</b></summary>

<br>

lanpeer adds only sessions that use a different config folder (`CLAUDE_CONFIG_DIR`). Claude Code already lists the ones that share yours.

</details>

<details>
<summary><b>Notes for each OS</b></summary>

<br>

- **Windows**: The firewall rules apply to Private networks only. Cancelling the Windows firewall prompt creates a block rule, which overrides allow rules.
- **macOS**: Allow local network access and incoming connections if asked.
- **Linux**: To keep the daemon running after you log out, run `loginctl enable-linger`.
- **WSL2**: Counts as a separate PC from Windows. Discovery may not work in NAT mode, so use mirrored mode or set `peers`. Setting `peers` does not help with connections coming into WSL through NAT.

</details>

## 🧪 Tested on

Tested with Claude Code 2.1.358 against a fake API server.

| Environment | Status |
|---|---|
| Windows 11, Linux (containers) | ✅ Listing, sending and replying work |
| Automatic LAN discovery on Windows | ⚠️ Not tested (only with `peers`) |
| macOS | ⚠️ Automated tests and service install pass; not tried with real Claude Code sessions |

The message format that session sockets accept is undocumented, so a Claude Code update could break delivery. Titles and status come from an undocumented file too; without it, only the folder name is shown.

## 🧹 Uninstall

```sh
lanpeer uninstall
```

This removes the service, the keys and the plugin for the current account. Clean up the rest yourself:

- Plugins in other accounts: run `claude plugin uninstall lanpeer@lanpeer` in each one
- The marketplace entry: `claude plugin marketplace remove lanpeer`
- Your own `config.toml` and any firewall rules

## 📄 License

[MIT](LICENSE). Each release archive also contains the licenses of the libraries it includes.
