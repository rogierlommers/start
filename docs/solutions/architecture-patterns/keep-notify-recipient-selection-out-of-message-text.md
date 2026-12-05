---
title: Keep Notify recipient selection out of message text
date: 2026-12-05
last_updated: 2026-12-05
category: architecture-patterns
module: mail
problem_type: architecture_pattern
component: api_layer
severity: medium
applies_when:
  - Adding explicit controls alongside legacy body-prefix shortcuts
tags: [mail, notify, compatibility, recipient-routing]
---

# Keep Notify recipient selection out of message text

## Context

The Notify UI originally shared the mail API's shortcut convention: a leading
`w ` selected work mail and was stripped from the body. Adding radio buttons looks
like a frontend-only change, but translating a Work choice into a text prefix
would retain a second, invisible routing mechanism. Selecting Private could still
send to Work when the operator's actual message starts with `w `.

## Guidance

Treat the destination as separate metadata, resolved against configuration on the
server. The operator confirmed that no clients needed the prefix convention, so
the pending implementation removes the parser rather than retaining unused
compatibility code. `internal/httpapi/mail.go` accepts a `recipient` field and
preserves message text regardless of whether that field is set. For example:

```text
recipient=private
body=w keep this text
```

This must select private mail and retain the entire body. Omitting both recipient
and explicit address also selects Private; Work requires an explicit destination.
Do not silently infer routing from text when an explicit selection fails: that can change the
destination. Reject conflicting destination fields and missing configured
destinations instead of guessing.

## Why This Matters

An additive form field is not sufficient evidence of safe mixed-version rollout.
The former handler ignores unknown form fields, so it can accept a new UI's Work
request while sending to Private. Keep backend and embedded dashboard deployment
coupled; separately cached or hosted frontend copies need compatibility checks
before sending, not a successful HTTP response afterward.

## When to Apply

Use this separation when introducing explicit controls beside older text-command
interfaces, especially when a wrong destination would disclose private content.

## Examples

`TestSendMailRecipientSelection` in `internal/httpapi/handlers_test.go` captures
the queued message, checking the destination, preserved body, generated subject,
and attachment content. Checking only the accepted HTTP status would not catch
misrouting. The current endpoint contract and deployment caveat live in README.md.
