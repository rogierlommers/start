# START

A go backend for a home dashboard: serves HTML and APIs for bookmarks and storage/uploads with Gin + SQLite. It also sends quick notes by email (text/files) and includes a URL collector that scrapes titles and publishes a personal RSS feed.

## Authentication at the ingress

VoidAuth handles authentication at the upstream ingress. This application assumes
every incoming request has already been authenticated: it does not check credentials,
session cookies, identity headers, or tokens. The dashboard, `/docs`, `/openapi.yaml`,
and all API routes (including banking, mail, uploads, and downloads) are served
without application-level authentication.

Only expose the backend through the VoidAuth-protected ingress. Restrict direct
access to its listening port using private networking, firewall rules, or a
loopback-only bind where appropriate. A request that bypasses the ingress has full
access; the application cannot verify that VoidAuth was used. Keep input validation,
upload limits, and security headers in place even for authenticated requests.

The former `GET /login`, `POST /login`, and `POST /logout` routes have been removed,
along with the dashboard logout button. Login and logout are managed outside this app.
Remove `GUI_USERNAME`, `GUI_PASSWORD`, `GUI_SESSION_SECRET`, `API_USERNAME`,
`API_PASSWORD`, and `STORAGE_SECRET_KEY` from deployment configuration; they are
no longer read. Existing application session cookies are ignored. Storage links
use plain file URLs without a `secret-key` query parameter, and API clients no
longer send Basic auth credentials to this application.

Ingress policy determines whether health checks, legal pages (`/privacy`, `/terms`),
the reading-list RSS feed, and bookmarklet input are externally public. If Enable
Banking needs public legal-page URLs, configure those exceptions at the ingress.
SMTP credentials and Enable Banking signing/consent remain required for their
outbound integrations; they are independent of dashboard authentication.

## AI Skill

This repository includes a project-specific AI maintenance skill in [.github/copilot-instructions.md](.github/copilot-instructions.md).

Use it to guide AI assistants when adding features, fixing bugs, reviewing code, or maintaining the Go + Gin + SQLite backend.

## OpenAPI

The generated API specification is available at [swagger-docs/swagger.yaml](swagger-docs/swagger.yaml).

Regenerate it from handler annotations with:

`just generate-openapi`

Interactive API reference UI is available at `/docs` (served via gin-openapi).

## Mailer API

JSON-only endpoint:

- `POST /api/mail/send`

Request body:

```json
{
	"to": "person@example.com",
	"subject": "Quick note",
	"body": "Hello from start"
}
```

SMTP environment variables:

- `SMTP_HOST`
- `SMTP_PORT` (optional, defaults to `587`)
- `SMTP_USERNAME` (optional)
- `SMTP_PASSWORD` (optional)
- `SMTP_FROM`

If `SMTP_HOST` or `SMTP_FROM` are not configured, the mail endpoint returns `503`.

### Incident manager notification

The service can download an iCalendar (`.ics`/`.ical`) feed once per day and email
the `VEVENT` entries that overlap the following day to one or more configured recipients.

- `INCIDENT_MANAGER_ICAL_URL` enables the notification worker and contains the HTTP(S) feed URL.
- `INCIDENT_MANAGER_NOTIFICATION_TIME` sets the daily local send time in `HH:MM` format (default `17:00`).
- `INCIDENT_MANAGER_NOTIFICATION_EMAILS` is a required, comma-separated list of notification recipients when the worker is enabled. Each recipient receives a separate email.

The notification schedule and target calendar day always use the
`Europe/Amsterdam` timezone.

The feed URL may contain a private calendar token and should be treated as a secret.
All-day, timed, and recurring (`RRULE`/`EXDATE`) events are supported; the email
subject identifies the first matching duty as `📅 Today's <calendar summary>`,
and the body includes each event's summary, time, location, and description when present.
Cancelled events are omitted. The worker is disabled when
`INCIDENT_MANAGER_ICAL_URL` is empty.

The `GET /api/incident-manager` endpoint returns duties overlapping
today and the next 13 days. The homepage exposes the same read-only overview in
the **Incident Manager** tab next to **Reading List**, including explicit empty
and feed-error states.

## Storage Upload API

- `POST /api/storage/upload` (multipart form field: `file`)
- `POST /api/storage/uploads` (multipart form field: `files`, repeat for multiple files)
- `GET /api/storage/files` (list uploaded files)
- `GET /api/storage/files/{filename}` (download a specific uploaded file)

Storage environment variables:

- `STORAGE_UPLOAD_DIR` (optional, defaults to `uploads`)
- `STORAGE_MAX_UPLOAD_MB` (optional, defaults to `100`)
- `STORAGE_CLEANUP_DAYS` (optional, defaults to `30`; set to `0` to disable scheduled cleanup)

## Bookmarks API

- `GET /api/bookmarks`
- `GET /api/bookmark-csv` (additional bookmark CSV text)
- `PUT /api/bookmark-csv` (save additional bookmark CSV text)
- `GET /api/bookmarks/alfred` (Alfred workflow format with regular bookmarks and valid additional CSV rows; for CSV rows, `title` is the trimmed first column and `arg` is the trimmed second column; regular bookmarks also include `id`; supports `?include_hidden=true`)
- `POST /api/bookmarks`
- `PATCH /api/bookmarks/{id}`
- `PATCH /api/bookmarks/{id}/hidden`
- `PATCH /api/bookmarks/reorder`
- `DELETE /api/bookmarks/{id}`

## Database

Persistence is backed by SQLite.

Database environment variables:

- `SQLITE_PATH` (optional, defaults to `start.db`)

On startup, the backend automatically applies lightweight, versioned SQLite migrations.
Applied migration versions are tracked in the `schema_migrations` table.

## ING account balance

The homepage's **Banking** tab can show the available balances of personal ING Netherlands accounts through
[Enable Banking](https://enablebanking.com/). The integration is read-only and requests
balance and transaction access. It does not receive ING login credentials or persist
balances or transactions. For each connected account, the SQLite database stores the Enable Banking
session ID, account ID, account label, currency, and consent expiry needed to refresh the
balance.

### Enable Banking setup

1. Create a production application in the
   [Enable Banking Control Panel](https://enablebanking.com/cp/applications). Production
   registration requires a description, GDPR contact email, privacy-policy URL, and
   terms-of-service URL. Activate personal testing by linking or whitelisting your own
   account in the Control Panel.
2. Register this exact HTTPS callback URL for the application:
   `https://your-dashboard.example/api/banking/callback`.
3. Store the downloaded RSA private key outside the repository and restrict its file
   permissions to the service account.
4. Configure the following environment variables:

```dotenv
ENABLE_BANKING_APPLICATION_ID='your-application-uuid'
ENABLE_BANKING_PRIVATE_KEY_PATH='/run/secrets/enable-banking.pem'
ENABLE_BANKING_CALLBACK_URL='https://your-dashboard.example/api/banking/callback'
ENABLE_BANKING_ASPSP_NAME='ING'
ENABLE_BANKING_CACHE_MINUTES='60'
DATA_PROTECTION_EMAIL='you@example.com'
```

All three required values must be present or all must be empty. The callback must use
HTTPS. Protect the banking routes, including `/api/banking/callback`, at the
VoidAuth ingress because they contain sensitive financial data. Ensure the browser
can return from ING through that ingress to the exact registered callback URL.
`DATA_PROTECTION_EMAIL` must be the bare email address
published on the public `/privacy` and `/terms` pages. Register these URLs with Enable
Banking:

```text
https://your-dashboard.example/privacy
https://your-dashboard.example/terms
```

After restarting the service, open the dashboard through VoidAuth and select **Connect ING**. Enable
Banking redirects to ING for approval and then returns to the callback through the ingress. The
application stores and displays every account returned by ING, in provider order.

Successful balance responses are cached independently in memory for 60 minutes by default.
`ENABLE_BANKING_CACHE_MINUTES` changes both the cache lifetime and the background refresh
interval. A manual refresh bypasses that interval. If one account is temporarily unavailable
after a successful refresh, its card displays the cached value while the other accounts
continue to refresh. ING consent is requested for 180 days; the card prompts for
reconnection after expiry.

The Banking heading shows the age, in whole minutes, of the oldest balance or transaction
snapshot currently displayed. The browser recalculates this age every 30 seconds from the
API's `fetched_at` timestamps, so it continues to advance between background refreshes.

Each account card also shows its five most recent booked transactions from the last 90
days. Transaction details include the amount, currency, booking date, counterparty, and
payment description when ING supplies them. Responses are cached independently in memory
for the configured banking cache interval and are never written to SQLite. The background
worker refreshes balance and transaction caches at that interval. Connections created
before transaction support remain balance-only until **Reconnect for transactions** is
selected and the expanded ING consent is approved.

Use **Add name** or **Rename** on an account card to set a local alias of up to 80
characters. An empty value restores the ING-provided name. Aliases are stored separately
from provider sessions using Enable Banking's stable account identification hash, so they
survive consent renewal and account-session replacement. They only affect this dashboard.

The `GET /api/banking/balance` response contains the overall connection
`status` and an `accounts` array. Balance fields exist only on entries inside `accounts`;
the former top-level single-account fields have been removed.

## Reading List Bookmarklet

Reading-list endpoints:

- `POST /api/reading-list/items`
- `GET /api/reading-list/items`
- `GET /api/reading-list/rss`
- `GET /api/reading-list/bookmarklet-input?url={encodedUrl}`

Reading-list cleanup environment variables:

- `READING_LIST_CLEANUP_DAYS` (optional, defaults to `30`; set to `0` to disable scheduled cleanup)

The bookmarklet endpoint adds the incoming `url` as a new reading-list item and displays a confirmation page with the saved site's details. It does not redirect to the saved site.

New reading-list items also record the request's client IP (`client_ip`), user agent
(`user_agent`), and referring site origin (`referer`, without path or query). These
fields appear in `GET /api/reading-list/items` (and the add-item response), but **not** in the RSS feed or bookmarklet
confirmation page. Existing items have empty values; the migration cannot recover
past request details. `client_ip` uses the first valid IP from `X-Forwarded-For`
when present (as set by Caddy), otherwise the direct connection's IP. This header
is **not authenticated**: requests that bypass Caddy can supply a false IP. Restrict
direct access to the backend port if accurate attribution matters. Other request
headers may also be absent or falsified.
The dashboard's Reading List tab shows these fields under each item's expandable
**Request details** section; items saved before the migration show that no details
were recorded.

Bookmarklet one-liner:

`javascript:(()=>{const cur=location.href;location.href='http://127.0.0.1:3000/api/reading-list/bookmarklet-input?url='+encodeURIComponent(cur)+'&_='+Date.now()})()`
