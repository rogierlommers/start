# START

A go backend for a home dashboard: serves HTML and APIs for bookmarks and storage/uploads with Gin + SQLite. It also sends quick notes by email (text/files) and includes a URL collector that scrapes titles and publishes a personal RSS feed.

## Authentication at the ingress

VoidAuth handles dashboard authentication at the upstream ingress. The dashboard,
`/docs`, `/openapi.yaml`, and existing API routes trust that ingress and do not check
credentials, session cookies, or identity headers. The dedicated `/api/external/`
routes are the exception: they require the shared `API_TOKEN` described below.

Only expose the backend through the ingress. Keep every route except the explicitly
token-protected external routes behind VoidAuth. Restrict direct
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

Ingress policy determines whether health checks and legal pages (`/privacy`,
`/terms`) are externally public. The browser bookmarklet's GET and POST routes must
remain protected by VoidAuth. If Enable Banking needs public legal-page URLs,
configure those exceptions at the ingress.
SMTP credentials and Enable Banking signing/consent remain required for their
outbound integrations; they are independent of dashboard authentication.

### External API token

Set `API_TOKEN` to a long, randomly generated secret and restart the service.
An unset, empty, or whitespace-only value disables external access: external
routes return `503`, never anonymous access. Missing or invalid credentials return
`401` with a Bearer challenge. This is one shared token, not separate user accounts
or per-user permissions; rotating it revokes every client's old token.

Only these external routes exist:

| Method | Endpoint | Purpose |
| --- | --- | --- |
| POST | `/api/external/reading-list/items` | Add an item using the existing JSON payload |
| POST | `/api/external/mail/send` | Queue an email with optional attachments |
| GET | `/api/external/reading-list/rss` | Fetch the reading list as RSS |
| GET | `/api/external/bookmarks` | Fetch bookmarks as JSON |
| GET | `/api/external/bookmarks/alfred` | Fetch bookmarks in Alfred format, including additional CSV entries |

Both bookmark endpoints support `?include_hidden=true`. External routes reuse the
existing handlers and response formats; they do not grant banking, storage,
bookmark-write, or reading-list diagnostics access. The dashboard does not receive
the token and continues using the original VoidAuth-protected routes.

**Shared-token permissions:** every holder of `API_TOKEN` can add reading-list
items, fetch RSS/bookmarks, and send email to configured destinations or an explicit
`to` address. This includes FreshRSS if its feed URL
contains the token. Query-token support being limited to RSS does not limit what a
leaked token can do when sent as a Bearer header. Mail requires a Bearer header;
query tokens are not accepted for mail. All apps share the same permissions and
mail queue; there is no per-app token, revocation, or rate limit. Protect tokens in
each app's server-side configuration, never distribute them in public browser or
mobile app bundles. Rotating the token revokes all clients together. `API_TOKEN`
does not bypass VoidAuth on the original `/api/mail/send` route.

Send `Authorization: Bearer <token>` on external requests. For example, using an
already configured local `API_TOKEN` environment variable:

```sh
curl --header "Authorization: Bearer ${API_TOKEN}" \
  https://your-dashboard.example/api/external/bookmarks

curl --header "Authorization: Bearer ${API_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"url":"https://example.com/article","title":"Read later"}' \
  https://your-dashboard.example/api/external/reading-list/items
```

For RSS readers that cannot set headers, only the external RSS endpoint also
accepts `?token={urlEncodedToken}`. When a request
supplies an Authorization header it takes precedence; invalid headers do not fall
back to a query token. Duplicate query tokens are rejected.

Use HTTPS. Query-token URLs are secrets: do not share them, and redact or suppress
them in ingress/access logs, monitoring, and analytics. They may remain in browser
history and RSS-reader settings. The app's Gin access logger
omits all query strings. After authentication, query tokens are removed from the
request URL before downstream handlers or panic recovery can inspect it. External
responses use `Cache-Control: no-store`.
RSS channel links do not copy the authentication token
into outgoing links; the existing `Referrer-Policy: no-referrer` remains enabled.

**Ingress setup:** bypass VoidAuth only for the five external method/path pairs
above (or their dedicated namespace), allowing the app to validate the token.
Keep the original `/api/reading-list/*`, `/api/bookmarks*`, and `/api/mail/send` routes behind VoidAuth;
making all of `/api/` public would bypass protection on the original endpoints.
Do not strip the Authorization header before forwarding external requests. This
repository change does not configure or verify your live VoidAuth ingress.

The token-authenticated external bookmarklet endpoint has been removed. Browser
bookmarklets use the VoidAuth-protected form flow below and never contain
`API_TOKEN`. The JSON reading-list add endpoints require
`Content-Type: application/json` (otherwise `415`); this prevents simple cross-site
HTML forms from bypassing the browser save flow.

Example Caddy entry for the current external routes:

```caddyfile
start.lommers.org {
    @external_reads {
        method GET
        path /api/external/bookmarks /api/external/bookmarks/alfred /api/external/reading-list/rss
    }

    @external_writes {
        method POST
        path /api/external/reading-list/items /api/external/mail/send
    }

    handle @external_reads {
        reverse_proxy 192.168.1.106:7001
    }

    handle @external_writes {
        reverse_proxy 192.168.1.106:7001
    }

    handle {
        import voidauth
        reverse_proxy 192.168.1.106:7001
    }
}
```

This assumes the existing `voidauth` snippet can be imported inside `handle`.
The fallback keeps the dashboard, original mail endpoint, and both browser
bookmarklet methods behind VoidAuth. Validate the merged Caddyfile before
reloading it; this example does not deploy or verify your live ingress.

## AI Skill

This repository includes a project-specific AI maintenance skill in [.github/copilot-instructions.md](.github/copilot-instructions.md).

Use it to guide AI assistants when adding features, fixing bugs, reviewing code, or maintaining the Go + Gin + SQLite backend.

## OpenAPI

The generated API specification is available at [swagger-docs/swagger.yaml](swagger-docs/swagger.yaml).

Regenerate it from handler annotations with:

`just generate-openapi`

Interactive API reference UI is available at `/docs` (served via gin-openapi).

## Mailer API

Endpoints (same mail implementation, separate authentication boundaries):

- `POST /api/mail/send` (dashboard; VoidAuth-protected ingress)
- `POST /api/external/mail/send` (other apps; `Authorization: Bearer <API_TOKEN>`)

These are the only API endpoints that send email. The temporary Bimcollab
request-report callback has been removed; its former GET, POST, and PUT routes
return `404`. Incident Manager emails are sent by the scheduled worker, not an API.

Both endpoints accept **multipart/form-data**, even when there are no attachments.
Fields are `body` (required), `subject` (optional), `to` (optional), `recipient`
(optional: `private` or `work`), and repeated `attachments` file fields.
JSON is not supported by the current mail handler.
`recipient` selects `MAILER_EMAIL_PRIVATE` or `MAILER_EMAIL_WORK` on the server,
preserves the message text, and generates the subject when omitted. Combining
`recipient` with `to`, or specifying an unknown recipient,
returns `400`. An unconfigured selected destination returns `503` without falling
back to the other address.
If both `recipient` and `to` are omitted, `MAILER_EMAIL_PRIVATE` is used.
When `subject` is omitted, the first non-empty body line supplies it, up to 80
characters. The former `w ` / `W ` prefix routing has been removed: prefixes are
ordinary message text, never select Work, and are never stripped. Use
`recipient=work` or an explicit `to` address to select a work destination.

The dashboard's **Notify** tab defaults to **Private email** and offers a **Work
email** radio option. Drag files into the attachment area or use the file picker;
both add to the same list, where individual files can be removed. Matching name,
size, and last-modified time are treated as duplicates. Each file is limited to
10 MiB, with oversized files rejected both in the UI and by the API (rather than
truncated). Sending locks the form until the request finishes; errors retain the
draft and attachments, while success clears the form and restores Private email.
No email is sent merely by choosing a destination or adding a file.

Deploy the updated backend and embedded dashboard together. Older backends ignore
the new `recipient` field and can route a Work selection to the private address.
Both destination environment variables must be configured to use both options.

Repeat the `attachments` multipart file field for each attachment. A `202` response
means the email was queued, not necessarily delivered. Missing/invalid mail
payloads return `400`; a disabled mailer or full queue returns `503`.

The external mail endpoint also enforces a **32 MiB total request limit** (including
multipart overhead), returning `413` when exceeded. Non-multipart requests return
`415`. Authentication runs before parsing uploads: invalid/missing Bearer tokens
return `401`, and an unconfigured `API_TOKEN` returns `503`. Per-file limits and
recipient validation are identical to Notify. A request is queued once per accepted
call; there is no idempotency key. Retrying after an ambiguous network failure may
queue a duplicate. Delivery failures after `202` are logged server-side rather
than reported back to the client.

Example from another app, using an existing `API_TOKEN` environment variable:

```sh
curl --header "Authorization: Bearer ${API_TOKEN}" \
  --form-string 'body=Build finished successfully' \
  --form-string 'recipient=work' \
  --form-string 'subject=Build notification' \
  --form 'attachments=@./build.log' \
  https://your-dashboard.example/api/external/mail/send
```

Omit `attachments` when sending only text. Use `recipient=private` for private
email, or omit `recipient` and provide `to=person@example.com` for an explicit
address. Update the ingress POST exception above to expose the new external route;
keep the dashboard mail route behind VoidAuth. This repository change does not
deploy the backend or modify the live ingress.

SMTP environment variables:

- `MAILER_SMTP_HOST`
- `SMTP_PORT` (optional, defaults to `587`)
- `MAILER_SMTP_USERNAME` (optional)
- `MAILER_SMTP_PASSWORD` (optional)
- `MAILER_SMTP_FROM`

If `MAILER_SMTP_HOST` or `MAILER_SMTP_FROM` are not configured, the mail endpoint returns `503`.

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
- `POST /api/reading-list/bookmarklet-input` (browser form submission only)

Reading-list cleanup environment variables:

- `READING_LIST_CLEANUP_DAYS` (optional, defaults to `30`; set to `0` to disable scheduled cleanup)

The bookmarklet opens a **Save to your reading list** form through VoidAuth. Its
GET request only displays the proposed URL and optional title; opening, refreshing,
or revisiting that URL does not create an item. Select **Save** to submit a
CSRF-protected POST. The response shows the saved site's details and an **Open
saved page** link, without automatically navigating to that site. `return_to` is
ignored for compatibility.

The form uses a random nonce in a hidden field and a host-only
`__Host-start_reading_list_csrf` cookie (`Secure`, `HttpOnly`, `SameSite=Strict`,
15-minute browser lifetime). A save requires that cookie, a matching form nonce,
and a same-origin `Origin` header. This is a CSRF cookie, not an app login session
or API token. Opening another form replaces it; saving clears it. If a form is
expired or superseded, reopen the bookmarklet before saving. Invalid submissions
return `403` without writing. Form bodies are limited to 16 KiB.

Use **HTTPS** for the browser flow so the secure host-prefixed cookie works.
The ingress must protect both methods on `/api/reading-list/bookmarklet-input`,
preserve the public `Host` and `Origin` headers, and set `X-Forwarded-Proto: https`
when it terminates TLS. VoidAuth must return the browser to the original form URL
after login. Keep the backend port private. The form uses
`Referrer-Policy: same-origin` so browsers retain Origin on its POST without
leaking the URL to other sites; the saved confirmation uses `no-referrer`.
Do not override the form's policy with `no-referrer` at the ingress, as that can
make browsers submit `Origin: null` and fail the same-origin check.

Browser-item provenance describes the save POST, not the initial navigation from
the source website. Its referrer, when sent, is the dashboard's origin. The
existing JSON add API remains available to non-browser clients using Bearer auth
at `/api/external/reading-list/items`.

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

Replace `https://your-dashboard.example` with your VoidAuth-protected dashboard
origin. No credential is needed in the bookmarklet:

`javascript:(()=>{location.href='https://your-dashboard.example/api/reading-list/bookmarklet-input?url='+encodeURIComponent(location.href)+'&title='+encodeURIComponent(document.title)})()`

If you previously embedded `API_TOKEN` in a bookmarklet or its URL, remove it and
rotate `API_TOKEN` to revoke copies that may remain in browser history or logs.
