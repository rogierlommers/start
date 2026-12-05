---
title: Trace public bookmarklet inserts with private request provenance
date: 2026-11-03
last_updated: 2026-12-05
category: architecture-patterns
module: reading list
problem_type: architecture_pattern
component: api_layer
severity: medium
applies_when:
  - Diagnosing repeated reading-list URLs in a public RSS feed
  - Capturing request provenance for a public ingestion endpoint
tags: [reading-list, rss, bookmarklet, diagnostics, privacy, api-token, mail]
---

# Trace public bookmarklet inserts with private request provenance

## Context

Several reading-list RSS items can have the same URL and GUID but different publication dates. The RSS handler is read-only: it lists database rows, so distinct dates indicate distinct inserts rather than a feed reader inventing new records. The earlier public bookmarklet GET route inserted a row on every visit; a browser retry, visited bookmarklet URL, or other requester could have produced the additional visits, but the historical rows alone cannot identify which one did. The current browser GET is read-only and displays a save form; insertion requires an explicit, CSRF-protected POST through the VoidAuth ingress.

## Guidance

Capture provenance at the request boundary of **both** add handlers, before calling the service: a claimed client IP, a bounded user agent, and only the origin of the optional referrer. Carry it through the service into SQLite alongside the URL and timestamp. Include the diagnostics in the original reading-list JSON endpoint and show them behind an expandable detail in the dashboard, both protected at the VoidAuth ingress; keep them out of the RSS feed and bookmarklet confirmation page. The additive migration in `internal/repository/sqlite_migrations.go` gives existing rows empty fields rather than guessing historical values. The dashboard renders an explicit no-details state for those earlier rows rather than implying the missing fields identify a requester.

Non-browser clients now use dedicated `/api/external/` routes protected by one
shared `API_TOKEN`. The original dashboard API must remain behind VoidAuth:
exempting the whole `/api/` prefix would expose the unguarded original routes.
Separate route registration makes the authentication boundary explicit without
embedding the shared secret in browser code. Both the browser save POST and the
external JSON add handler collect provenance before calling the service. Browser
provenance now describes the save POST from the dashboard, not the initial
navigation from the source website; older rows retain their original provenance. External
read access includes RSS and bookmarks, not the diagnostic reading-list JSON route;
the add-item JSON response still carries the provenance of that new request.

RSS readers may need URL credentials because they cannot supply headers.
Restrict query-token acceptance to the external RSS route only; other
external routes require a Bearer header. Referrer-origin truncation alone does not
protect a token in the request URL: the Gin access logger also needs
`SkipQueryString: true`. Strip query credentials from both the request URL and
`RequestURI` after authentication, before downstream handlers and recovery can
dump the request. Keep tokens out of generated feed and confirmation links,
mark external responses `no-store`, and treat ingress logs, browser history, and
saved feed URLs as separate disclosure risks. An empty configured token must deny
external access, not turn it into anonymous access. These boundaries are exercised
in `internal/httpapi/external_test.go` and `internal/server/api_token_test.go`.

Query-token acceptance is a credential-transport rule, not a permission scope.
The external mail shortcut previously reused the same `API_TOKEN` as RSS and
bookmarks. Restricting mail to Bearer authentication still let anyone who learned
the RSS URL's token use it to queue email. That endpoint was initially removed when
the operator no longer needed it. The operator now needs multiple apps to send
email, so the pending implementation restores `/api/external/mail/send` with
Bearer-only authentication, explicitly granting mail access to all existing token
holders. The original `/api/mail/send` route remains behind VoidAuth. Adding an operation to the external
namespace expands every existing client's permissions, not just the intended new
shortcut's. Independent client permissions require separate credentials, not
different transport rules for the same credential.

Removing an external capability must remove both its application route and its
proxy authentication exception, then regenerate OpenAPI and update usage docs.
Keep the underlying dashboard handler and its tests when that capability remains
available behind VoidAuth. If the operation is intentionally restored, replace
absence assertions with authentication and side-effect tests rather than keeping
documentation that claims it is disabled. `internal/httpapi/external_test.go` now
checks that missing/invalid headers and query-only credentials cannot reach mail,
valid Bearer requests queue the expected recipient and attachments, and invalid
payloads do not occupy the queue. The original multipart mail handler's validation
and attachment behavior remain covered in `internal/httpapi/handlers_test.go`.

Token authentication must run before multipart parsing. The external wrapper
limits the complete request to 32 MiB and removes parsed temporary upload files
after forwarding to the shared handler. A per-file read limit alone would still
allow arbitrarily many small files to consume request resources. These limits do
not provide per-app quotas or isolation: the dashboard and external callers share
the same bounded mail queue, and a leaked shared token still permits sending to
explicit addresses. Keep credentials in trusted client runtimes and document
shared-token permissions before expanding the external API.

Inventory email capability by following calls to `SendMail` into route
registration, not by searching only the mail URL namespace. The former temporary
Bimcollab callback also emailed complete incoming headers and body to the private
address, including on GET. Its removal is pending in this tree: the handler and
all three GET/POST/PUT registrations are gone, and both `swagger-docs/swagger.yaml`
and the documentation copy `docs/swagger.yaml` omit it. Updating only the generated
specification would leave the other copy advertising a removed capability.
`TestRemovedBimcollabRoutes` verifies 404 responses and uses a subsequent ordinary
Notify message as a queue barrier, checking that no callback report precedes it.
This also verifies that removing the diagnostic sender does not disable Notify.

Do not treat a browser bookmarklet as an API client that needs the shared token.
Use the existing VoidAuth-protected origin to show a save form, keep GET
read-only, and save through POST with a random double-submit CSRF nonce in a
secure host-prefixed cookie and a hidden field. The cookie's `__Host-` prefix,
absent Domain, and Path `/` prevent a sibling domain from planting it; the POST
also requires an exact same-origin Origin header. This nonce does not authenticate
the operator or replace VoidAuth. The removed external bookmarklet route must not
be recreated as a way around these browser checks.

There are two easy-to-miss bypasses when adding that form. First, a global
`Referrer-Policy: no-referrer` can cause normal form POSTs to send `Origin: null`.
The form therefore uses `same-origin`, which preserves the same-origin POST
context without leaking the reviewed URL to other sites; the saved confirmation
returns to `no-referrer`. Second, Gin's `ShouldBindJSON` does not itself enforce
Content-Type. The JSON add handler requires `application/json` so a simple
cross-site `text/plain` form cannot bypass the guarded browser save POST. Tests in
`internal/httpapi/bookmarklet_test.go` exercise the non-mutating GET, forged POSTs,
escaping, and forwarded HTTPS scheme; `internal/server/bookmarklet_test.go`
exercises a real HTTPS form/cookie round trip. These tests do not verify the live
VoidAuth configuration or a browser's login redirects.

The operator chose to use `X-Forwarded-For` from Caddy so the stored IP reflects the visitor rather than Caddy's LAN address. The handler takes the first valid IP in that header and falls back to `RemoteAddr` when it is absent or invalid. This deliberately trusts a claim supplied by the requester: anyone who can reach the backend port directly can forge it. Restrict direct access to the backend or correlate with Caddy access logs when attribution matters. A user agent or referrer may also be missing or fabricated; even a real IP may represent a shared connection.

## Why This Matters

RSS readers need saved URLs and dates, while IPs and browser details can identify visitors. Putting diagnostics in RSS would turn an investigation aid into a privacy leak. Protect the original JSON API at the VoidAuth ingress before exposing the application to the internet; backend requests bypassing that ingress are not authenticated by the original routes. Capturing diagnostics only when new rows are created also makes clear why a migration cannot answer who created earlier duplicates.

## When to Apply

- When the same URL appears multiple times in the feed, compare its `pubDate` values and stored rows before blaming the RSS reader.
- When adding HTTP provenance to any public write path, decide separately which authenticated read path may expose it.

## Examples

The reading-list request handler parses the first IP from `X-Forwarded-For`, falling back to `net.SplitHostPort(r.RemoteAddr)`, and stores the referrer as `scheme://host` rather than persisting query strings that might contain tokens. `/api/reading-list/items` includes `client_ip`, `user_agent`, and `referer`; the Reading List tab renders those untrusted strings with HTML escaping in a collapsible **Request details** section. `/api/reading-list/rss` continues to use only the URL, title, and creation time.

## Related

- `README.md` documents the current response fields, trust limitations, and historical backfill behavior.
