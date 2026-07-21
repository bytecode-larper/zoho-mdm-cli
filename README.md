# Zoho MDM CLI

Thin authenticated client for **ManageEngine Mobile Device Manager Plus** (Zoho MDM Cloud).

Handles OAuth tokens and base URL so an agent (or you) can call the full REST API directly from the [official docs](https://www.manageengine.com/mobile-device-management/api/introduction/index.html).

## Build

```bash
go build -o mdm ./cmd/mdm
```

## Auth

Loads credentials from `creds.json` (or `MDM_CREDS_FILE`) / env:

```json
{
  "access_token": "...",
  "refresh_token": "...",
  "client_id": "...",
  "client_secret": "...",
  "api_domain": "https://www.zohoapis.eu"
}
```

| Variable | Purpose |
|----------|---------|
| `ZOHO_ACCESS_TOKEN` | Access token |
| `ZOHO_REFRESH_TOKEN` | Refresh token |
| `ZOHO_CLIENT_ID` / `ZOHO_CLIENT_SECRET` | Required for auto-refresh |
| `MDM_BASE_URL` | Override API root (default from `api_domain`) |
| `MDM_CREDS_FILE` | Path to creds JSON |

`api_domain` `.eu` → `https://mdm.manageengine.eu` (and matching `accounts.zoho.eu` for refresh).

On 401, the client refreshes the access token (if client credentials are present) and retries once. Updated `access_token` is written back to `creds.json`.

Scopes: `MDMOnDemand.MDMDeviceMgmt.ALL` `MDMOnDemand.MDMInventory.ALL`

## Usage

```bash
mdm <method> <path> [flags]
mdm whoami
```

```bash
# fleet
mdm get /api/v1/mdm/devices
mdm get /api/v1/mdm/devices -q exclude_removed=true -q platform=Android
mdm get /api/v1/mdm/devices/DEVICE_ID
mdm get /api/v1/mdm/devices/DEVICE_ID/summary

# actions: scan | lock | corporate_wipe | complete_wipe | restart | ...
mdm post /api/v1/mdm/devices/DEVICE_ID/actions/scan -d '{}'
mdm post /api/v1/mdm/devices/DEVICE_ID/actions/lock -d '{"lock_message":"Contact IT"}'

# location / apps / history
mdm get /api/v1/mdm/devices/DEVICE_ID/locations_with_address
mdm get /api/v1/mdm/devices/DEVICE_ID/apps
mdm get /api/v1/mdm/devices/DEVICE_ID/commandhistory

# groups
mdm get /api/v1/mdm/groups
mdm get /api/v1/mdm/groups/GROUP_ID/members
mdm post /api/v1/mdm/groups/GROUP_ID/members -d '{"member_ids":[1,2,3]}'

# body from file or stdin
mdm put /api/v1/mdm/devices/DEVICE_ID -d @body.json
echo '{"name":"Phone-01"}' | mdm put /api/v1/mdm/devices/DEVICE_ID -d -
```

Flags: `-d/--data`, `-q/--query` (repeatable), `-H` (headers on stderr), `-r` (raw body).

## Safety

These mutating calls are **blocked by default** (never sent to the API):

| Action | Why |
|--------|-----|
| `complete_wipe` | Factory reset / full data erase |
| `corporate_wipe` | Corporate wipe / unenroll |

Covers device actions, bulk `/api/v1/mdm/actions/...`, and knox variants.

To allow them intentionally:

```bash
MDM_ALLOW_DESTRUCTIVE=1 mdm post /api/v1/mdm/devices/ID/actions/corporate_wipe -d '{}'
```

Lock, scan, locate, restart, etc. are not blocked.

## Agent workflow

1. Read API docs for the endpoint you need.
2. Run `mdm <method> <path> …` — no token handling.
3. Prefer `list_device_actions` style discovery via  
   `mdm get /api/v1/mdm/devices/{id}/actions` before destructive calls.

## Layout

```
cmd/mdm/           CLI entrypoint
internal/config/   creds + DC mapping
internal/mdm/      HTTP client + token refresh
creds.json         local secrets (gitignored)
```
