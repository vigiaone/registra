# 0008. A draft token sees, changes and discards its own drafts

- Status: Accepted (extends 0003)
- Date: 2026-12-17

## Context

0003 gave a draft token one thing: create a draft. An agent that made a mistake (a wrong
version, a missing item) could only ask a person to fix or discard it, and could not see what
became of its rounds. The family's standard adds a write API to every app, used by a CLI and an
MCP server.

## Decision

- With the same `drafts:write` scope, a token may `GET /api/v1/drafts` (its rounds still
  waiting), `GET /api/v1/drafts/{id}` (one of its rounds in any state: draft, publishing,
  published with its links, discarded, retracted), `PUT` it (note and items, checked like a new
  draft) and `DELETE` it (discard, as on the site).
- Only its own rounds: the author is `token:<name>`. Any other round, a person's included, is
  404, never 403, so an id says nothing.
- Only a draft changes: once a person starts publishing, or it was published or discarded, the
  answer is 409 `not_a_draft` with the status. A change takes the round's lock, so it never lands
  between a person's check and the post.
- Publishing, retracting and the security mark stay with a person behind sign-in (0003). A
  session never reaches these routes.

- Ownership follows the token's name (`token:<name>`, as `created_by` has always said), so a
  rotated token keeps its drafts. Token names are therefore unique by convention: two live
  tokens with the same name share their drafts, and a new token takes over the drafts of a
  revoked one with its name. Only an operator creates tokens.

## Consequences

A leaked draft token can now also change or discard the drafts it made, still never publish.
An editor's changes to a token's draft can be overwritten by that token while it is a draft; the
editor sees the new text before publishing (the preview hash).
