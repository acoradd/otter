# 7. Dynamic variables and pre-request scripts

- Status: accepted
- Date: 2026-12-09

## Context

Users need values made at send time: a fresh UUID in a body attribute, a
timestamp, a signature computed from other values. Otter's rules (ADR 4)
are that `resolve` is pure (no clock, no randomness, no I/O) and that what
the preview shows is what is sent.

Two ways were possible: let a script rewrite the request (Postman's
`pm.request.body.update`), or let it set variables that the request uses.

## Decision

- **Variables, never a rewritten request.** The URL, headers and body hold
  `{{name}}`; values made at send time are variables. A pre-request script
  sets variables (`bru.setVar`), it does not change the request.
- **Dynamic variables** (`$uuid`, `$timestamp`, `$isoTimestamp`,
  `$randomInt`, `$randomAlphanumeric`; aliases `$guid`, `$randomUUID`) are
  drawn by the send service, once per send, and handed to `resolve` as one
  more layer. `resolve` stays pure: it receives values, it never draws them.
  The preview resolves with a "computed when sending" marker instead of a
  value.
- **The pre-request script** runs in goja before the send, sees the
  request as resolved (read only), and adds a "script" layer, the last one.
  The request is then resolved again, by the same code path as the
  preview, and only that result is sent.
- A user variable named like a dynamic one wins over it.

## Consequences

- The preview cannot show the exact values; it marks them, and "Run the
  pre-request script" shows them on demand.
- A script cannot add a header or change the method: it can only fill
  what the request references. Scripts imported from Postman or Bruno that
  rewrite the request need adapting; the import warns.
- Each copy of a burst draws its own values and runs the script once.
