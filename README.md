# bdwmtimegate

A pure-Go nostalgic VT100/ANSI Term client and SSH/Telnet gateway for the new Peking University BDWM BBS (`bbs.pku.edu.cn`), communicating strictly over standard HTTP/JSON APIs.

## Install & Upgrade

Linux / macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/thezzisu/bdwmtimegate/main/scripts/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/thezzisu/bdwmtimegate/main/scripts/install.ps1 | iex
```

Once installed, run `bdwmtimegate upgrade` to upgrade in place from GitHub Releases.

## Usage

### Direct Terminal Mode (Default)

```sh
bdwmtimegate
```

Runs directly in your current terminal with no local port or SSH hop. After your first login (phone / email / legacy username + site password + optional 6-digit TOTP), your session cookie is stored in a local Adiantum-encrypted SQLite vault (`~/.local/share/bdwmtimegate/vault.db`) and resumed automatically on subsequent launches.

- Switch account: `bdwmtimegate --switch-account`
- Pick a saved account: `bdwmtimegate --account <name>`
- Skip welcome / Top-10 intro: `bdwmtimegate --skip-intro`

### Local Gateway Mode (for FTerm / CTerm / FQTerm / Welly & SSH)

```sh
bdwmtimegate --mode local
```

Listens on loopback `127.0.0.1:2222` (SSH2 with `--legacy-ssh=true`) and `127.0.0.1:2323` (Telnet):

```sh
ssh -p 2222 <account>@127.0.0.1
ssh-copy-id -p 2222 <account>@127.0.0.1
```

### Multi-User Server Mode

```sh
bdwmtimegate --mode server --ssh :2222
```

Enables remote SSH listeners (plaintext Telnet defaults off), encrypted vault session reuse, `ssh-copy-id`, and `list-keys | add-key | del-key <id>` over SSH exec or `I → K`.

## Highlights

- Classic 80×24 Term UI: PKU Gate welcome art, live Top-10 intro (`1`–`9`/`0` jump), West Gate `TOPMENU`, `H` live `UTF-8 ↔ GB18030` toggle.
- `S` Space-autocomplete board selector (`===== 列表 =====`, `#` Chinese search), `X` sections, `F` favorites, `0`/`x`/`D` highlights, `P` personal corpus, `/` search, `M` notifications, `T`/`Q` friends & profiles, `I` toolbox.
- Two-layer article pager/reader and legacy `EditJob`-style full-screen editor (`Ctrl-U` block select, `Ctrl-C`/`Ctrl-D`/`Ctrl-V`, `Ctrl-O`, `Esc s`/`Esc g`, ANSI colors, and encrypted `0`–`7` offline clipboards).

## Upstream Notes

- Accounts that only signed in via IAAA must first set a site password on the Web UI before logging in via Term.
- Guest browsing, private mail sending/receiving, talk/pager, online user lists, and raw client IPv4 footers are not exposed by the new BBS HTTP API.

Licensed under [MIT](LICENSE).
