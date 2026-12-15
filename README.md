# BDWM TimeGate (`bdwmtimegate`)

A pure-Go nostalgic VT100/ANSI Term client & gateway for the new Peking University BDWM BBS (`bbs.pku.edu.cn`).

`bdwmtimegate` speaks **exclusively standard HTTP/JSON** to the new BBS (requiring zero backend compatibility shims or backdoors on the BBS side) and delivers a classic 80×24 Term experience directly in your local terminal—or over SSH2 and Telnet for vintage BBS clients (FTerm, CTerm, STerm, FQTerm, Welly) and self-hosted gateways.

## Install & Upgrade

### One-Click Install / Upgrade

Linux & macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/thezzisu/bdwmtimegate/main/scripts/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/thezzisu/bdwmtimegate/main/scripts/install.ps1 | iex
```

> Note: While the repository is private, export `GH_TOKEN` (with `repo` read access) or run the script from a local checkout. Once public, no token is required.

### Built-in Self-Upgrade

```sh
bdwmtimegate upgrade           # check & atomically upgrade in place from GitHub Releases
bdwmtimegate upgrade -check    # check for newer releases without installing
bdwmtimegate upgrade -version v1.0.0
bdwmtimegate version
```

## Quick Start

### 1. Standalone Direct Mode (Default — No SSH Required)

Just run the single binary directly in any terminal (Linux / macOS / Windows):

```sh
bdwmtimegate
```

- Attaches directly to your local terminal in raw VT100 mode (no listening ports, no SSH hop).
- First launch opens the classic PKU Gate login prompt (supporting phone / email / legacy username + site password + 6-digit TOTP 2FA).
- Saves the BBS session cookie into the local Adiantum-encrypted SQLite vault (`~/.local/share/bdwmtimegate/vault.db`).
- Subsequent launches automatically resume your saved session with zero password/OTP prompts. Use `-switch-account` to sign in with another account or `-account <name>` to pick a specific saved account.

### 2. Local Gateway Mode (`-mode local`, for FTerm / CTerm / FQTerm / Welly & SSH)

```sh
bdwmtimegate -mode local
```

- Binds strictly to loopback `127.0.0.1` (`:2222` SSH with `-legacy-ssh=true`, `:2323` Telnet).
- HTTP traffic originates from your own IP address, preserving accurate `IP属地`, `上站记录`, and campus-only board policies.
- Supports `ssh-copy-id` and passwordless SSH public key reconnection:

```sh
# First login with your BBS account and site password:
ssh -p 2222 your_account@127.0.0.1

# Register your SSH public key into the encrypted vault via ssh-copy-id:
ssh-copy-id -p 2222 your_account@127.0.0.1

# Accounts with 2FA (6-digit TOTP) enabled:
ssh-copy-id -p 2222 -o PreferredAuthentications=keyboard-interactive your_account@127.0.0.1
```

### 3. Multi-User Server Mode (`-mode server`)

```sh
bdwmtimegate -mode server -ssh :2222
```

- Allows non-loopback SSH listeners (plaintext Telnet defaults off in server mode).
- Supports `ssh -p 2222 <account>@<host> list-keys | add-key | del-key <id>` and in-terminal key management under `I → K`.

## Key Features

- **Pure-Go Single Binary (Zero CGO)**: static builds for `linux/{amd64,arm64}`, `darwin/{amd64,arm64}`, and `windows/{amd64,arm64}`.
- **Encrypted SQLite Vault (`Adiantum` VFS + Argon2id + XChaCha20-Poly1305)**:
  - Stores active BBS session cookies, terminal encoding preferences (`UTF-8` / `GB18030`), optional opt-in vaulted credentials (`-store-passwords`), encrypted offline editor clipboards (`0`–`7`), and per-user SSH `authorized_keys`.
- **Classic 80×24 Term Interaction**:
  - Classic PKU Gate welcome art + live `本日十大热门话题` intro screen (`-skip-intro` to bypass; press `1`–`9`/`0` to jump directly into a Top-10 topic), PKU West Gate `TOPMENU`, `H` live `GB18030 ↔ UTF-8` switching, and goodbye confirmation (`G`).
  - `X` section/board directory, `F` favorite boards, `S` live Space-autocomplete board selector (longest-common-prefix completion, inverted `===== 列表 =====` multi-column candidates, `#` Chinese name/description search), `H` top-ten hot topics.
  - Board article list with `t` topic/single-post mode, `Ctrl-G` marked/attachments filter, `c` mark-read, `[`/`]` same-thread prev/next, `n` next unread, `.` full title preview, and unread `*` / pinned `[置底]` / marked `m` / attachment `@` indicators.
  - Two-layer article reader: long-article pager (`下面还有喔 %`, `/`, `n`, `:`) + end-of-article actions (`R` reply, `p` thread/only-author, `Space`/`↓`/`↑` continuous reading, `E` edit, `d` delete, `Ctrl-C` reprint, `+`/`-` reactions, `f` full text).
  - Full-screen multi-line editor (`Ctrl-P` / `R` / `E`) matching legacy `EditJob`: signature selection, `Ctrl-U` block selection (reverse-video highlight), `Ctrl-C`/`Ctrl-D`/`Ctrl-V` copy/cut/paste, `Ctrl-O` insert/overwrite, `Ctrl-S`/`Ctrl-T` doc start/end, `Esc s`/`Esc S`/`Esc n`/`Esc g` search & goto-line, `Esc f`/`Esc b`/`Esc r`/`Esc c` ANSI color editing/preview, encrypted `Esc e`/`Esc i` offline clipboard slots (`0`–`7`), and bidirectional ANSI ↔ sanitized BBS HTML conversion.
  - `0`/`x`/`D` board highlights (精华区), `P` personal corpus (个人文集), `/` global & board search, `M` notifications inbox, `T` friends/blacklist & user profile query (`Q`), `I` personal toolbox.

## Build from Source

```sh
make check test
make build VERSION=dev
```

## Known Upstream Boundaries

Because the new BBS does not add gateway-specific endpoints or backdoors:
- Accounts that have only logged in via IAAA must first set a site password on the Web UI to sign in via Term password auth.
- Guest browsing, private mail sending/receiving, instant messaging / talk / pager, site-wide online user lists, and raw client IPv4 post footers are not exposed by the new BBS HTTP API.
