# BDWM TimeGate (`bdwmtimegate`)

A pure-Go nostalgic VT100/ANSI Term gateway for the new Peking University BDWM BBS (`bbs.pku.edu.cn`).

`bdwmtimegate` speaks **exclusively standard HTTP/JSON** to the new BBS (requiring zero backend compatibility shims or backdoors on the BBS side) and presents a classic 80×24 Term experience over SSH2 and Telnet for both modern terminals (`ssh`) and vintage BBS clients (FTerm, CTerm, STerm, FQTerm, Welly).

## Key Features

- **Dual-Mode Single Binary (Zero CGO)**:
  - **Local mode (`-mode local`, default)**: binds strictly to `127.0.0.1` (`:2222` SSH, `:2323` Telnet). HTTP traffic originates directly from the user's own IP address, preserving accurate `IP属地`, `上站记录`, and campus-only board policies without trusting a third-party server with credentials.
  - **Server mode (`-mode server`)**: supports remote SSH listeners (Telnet defaults off in server mode).
- **Encrypted SQLite Vault (`Adiantum` VFS + Argon2id + XChaCha20-Poly1305)**:
  - Pure-Go encrypted SQLite (`github.com/ncruces/go-sqlite3/vfs/adiantum`) with a mode-`0600` `.unlock` descriptor.
  - Stores active BBS session cookies, terminal encoding preferences (`UTF-8` / `GB18030`), optional opt-in vaulted credentials (`-store-passwords`), and per-user SSH `authorized_keys`.
- **SSH Public Key Auth & `ssh-copy-id` Support**:
  - Run `ssh-copy-id -p 2222 <account>@127.0.0.1` once (authenticating with your BBS password) to install your SSH public key directly into the encrypted vault.
  - Subsequent `ssh -p 2222 <account>@127.0.0.1` connections authenticate by public key and reuse the vaulted 30-day BBS session cookie with zero password/OTP prompts.
  - Also supports `ssh -p 2222 <account>@127.0.0.1 list-keys | add-key | del-key <id>` and in-terminal key management under `I → K`.
- **Classic 80×24 Term Interaction**:
  - Classic PKU Gate welcome art + live `本日十大热门话题` intro screen (`-skip-intro` to bypass; press `1`–`9`/`0` to jump directly into a Top-10 topic), PKU West Gate `TOPMENU`, `H` live `GB18030 ↔ UTF-8` switching, and goodbye confirmation (`G`).
  - `X` section/board directory, `F` favorite boards, `S` live Space-autocomplete board selector (longest-common-prefix completion, inverted `===== 列表 =====` multi-column candidates, `#` Chinese name/description search), `H` top-ten hot topics.
  - Board article list with `t` topic/single-post mode, `Ctrl-G` marked/attachments filter, `c` mark-read, `[`/`]` same-thread prev/next, `n` next unread, `.` full title preview, and unread `*` / pinned `[置底]` / marked `m` / attachment `@` indicators.
  - Two-layer article reader: long-article pager (`下面还有喔 %`, `/`, `n`, `:`) + end-of-article actions (`R` reply, `p` thread/only-author, `Space`/`↓`/`↑` continuous reading, `E` edit, `d` delete, `Ctrl-C` reprint, `+`/`-` reactions, `f` full text).
  - Full-screen multi-line editor (`Ctrl-P` / `R` / `E`) matching legacy `EditJob`: signature selection, `Ctrl-U` block selection (reverse-video highlight), `Ctrl-C`/`Ctrl-D`/`Ctrl-V` copy/cut/paste, `Ctrl-O` insert/overwrite, `Ctrl-S`/`Ctrl-T` doc start/end, `Esc s`/`Esc S`/`Esc n`/`Esc g` search & goto-line, `Esc f`/`Esc b`/`Esc r`/`Esc c` ANSI color editing/preview, encrypted `Esc e`/`Esc i` offline clipboard slots (`0`–`7`) persisted in the Adiantum vault, and bidirectional ANSI ↔ sanitized BBS HTML conversion.
  - `0`/`x`/`D` board highlights (精华区), `P` personal corpus (个人文集), `/` global & board search, `M` notifications inbox, `T` friends/blacklist & user profile query (`Q`), `I` personal toolbox.

## Quick Start

```bash
go build -o bdwmtimegate ./cmd/bdwmtimegate
./bdwmtimegate
```

Connect with modern SSH:

```bash
# First login with your BBS phone / email / legacy username and site password:
ssh -p 2222 your_account@127.0.0.1

# Optional: register your SSH public key via ssh-copy-id for passwordless reconnection:
ssh-copy-id -p 2222 your_account@127.0.0.1

# For accounts with 2FA (6-digit TOTP) enabled, use keyboard-interactive so ssh-copy-id prompts for both password and TOTP:
ssh-copy-id -p 2222 -o PreferredAuthentications=keyboard-interactive your_account@127.0.0.1
```

Connect with vintage clients (FTerm / CTerm / FQTerm / Welly):
- Telnet: `127.0.0.1:2323` (toggle GB18030 with `.` at login or `H` in the main menu, or start with `-encoding gb18030`).
- SSH2: `127.0.0.1:2222` (`-legacy-ssh=true` is enabled by default for legacy SSH2 KEX/cipher compatibility).

## Known Upstream Boundaries

Because the new BBS does not add gateway-specific endpoints or backdoors:
- Accounts that have only logged in via IAAA must first set a site password on the Web UI to sign in via Term password auth.
- Guest browsing, private mail sending/receiving, instant messaging / talk / pager, site-wide online user lists, and raw client IPv4 post footers are not exposed by the new BBS HTTP API.
