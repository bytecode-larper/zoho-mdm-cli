# zoho-mdm-cli (`mdm`)

Hardened authenticated CLI for **ManageEngine Mobile Device Manager Plus** (Zoho MDM Cloud).

Handles OAuth, secure creds storage, and host allowlisting so you (or an agent) can call the full REST API from the [official docs](https://www.manageengine.com/mobile-device-management/api/introduction/index.html).

## Install

### Prebuilt binaries

Every `v*` tag runs GoReleaser and attaches linux/macOS/windows binaries:

**[Releases](https://github.com/bytecode-larper/zoho-mdm-cli/releases)** — grab `mdm_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows).

### From source

```bash
go install github.com/bytecode-larper/zoho-mdm-cli/cmd/mdm@latest
# or
git clone https://github.com/bytecode-larper/zoho-mdm-cli
cd zoho-mdm-cli && go build -o mdm ./cmd/mdm
```

## Credentials

### Location (first match)

1. `--creds PATH` / `-c`
2. `MDM_CREDS_FILE`
3. `./creds.json` if present (dev convenience)
4. `~/.config/mdm/creds.json` (`$XDG_CONFIG_HOME/mdm/creds.json`)

### Format

See `creds.example.json`:

```json
{
  "access_token": "...",
  "refresh_token": "...",
  "client_id": "...",
  "client_secret": "...",
  "api_domain": "https://www.zohoapis.eu"
}
```

### Security guarantees

| Control | Behavior |
|---------|----------|
| Git | `creds.json` is gitignored |
| Permissions | File must not be group/world-readable; CLI `chmod 0600` on load |
| Writes | Atomic temp+rename, mode `0600`, parent dir `0700` |
| Transport | HTTPS only |
| Host allowlist | Requests only to configured MDM origin; no token on redirects cross-origin |
| Local targets | Loopback / private / link-local hosts rejected |
| Logs | Tokens redacted in `whoami`; error bodies scrubbed if they look token-like |
| Wipes | `complete_wipe` / `corporate_wipe` blocked unless `MDM_ALLOW_DESTRUCTIVE=1` |

Recommended install:

```bash
mkdir -p ~/.config/mdm
cp creds.example.json ~/.config/mdm/creds.json
chmod 600 ~/.config/mdm/creds.json
# edit tokens…
```

Env overrides (optional): `ZOHO_ACCESS_TOKEN`, `ZOHO_REFRESH_TOKEN`, `ZOHO_CLIENT_ID`, `ZOHO_CLIENT_SECRET`, `MDM_BASE_URL`.

Scopes: `MDMOnDemand.MDMDeviceMgmt.ALL` `MDMOnDemand.MDMInventory.ALL`

`api_domain` `.eu` → `https://mdm.manageengine.eu` + `https://accounts.zoho.eu`.

## Usage

```bash
mdm whoami
mdm config

mdm get /api/v1/mdm/devices -q exclude_removed=true
mdm get /api/v1/mdm/devices/DEVICE_ID
mdm post /api/v1/mdm/devices/DEVICE_ID/actions/scan -d '{}'
mdm post /api/v1/mdm/devices/DEVICE_ID/actions/lock -d '{"lock_message":"Contact IT"}'

mdm get /api/v1/mdm/groups
mdm -c ~/.config/mdm/creds.json get /api/v1/mdm/devices
```

## Agent notes

1. Prefer docs → `mdm <method> <path>`.
2. Discover actions: `mdm get /api/v1/mdm/devices/{id}/actions`.
3. Do not set `MDM_ALLOW_DESTRUCTIVE` unless explicitly required.
4. Put long-lived secrets in `~/.config/mdm/creds.json` (0600), not the repo.

## Layout

```
cmd/mdm/              CLI
internal/config/      creds path, 0600, atomic write, DC mapping
internal/mdm/         HTTP client, origin allowlist, wipe guard
creds.example.json    template (no secrets)
```
