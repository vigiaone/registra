# 0003. Draft tokens, and publishing only by a person

- Status: Accepted (extended by 0008; the lock in the process: superseded by 0012)
- Date: 2026-11-22

## Context

The agent that does an upgrade should hand in the round without a browser, but what goes out
on the official @atualizacoes account must be seen and approved by a person. goweb's API
tokens (its decision 0008) are read only, and `RequireToken` lets a browser session through
when there is no `Authorization` header, without a CSRF check.

## Decision

- `POST /api/drafts` creates a draft and does nothing else. It takes only a token from its own
  file (`draft-tokens.json`, `updates token add <name>`), apart from any read token. A request
  without `Authorization` is refused before `RequireToken`, so no session (and no other
  bolha.* site) can use the route. goweb is not changed.
- Editing, publishing and discarding are pages behind sign-in (bolha.us: Fundador admin, Magos
  editor, others viewer) and CSRF. No token reaches them.
- Publishing posts exactly what the person saw: the form carries the SHA-256 of the previewed
  text and of everything the site shows (notes, levels, security), checked again after the
  round is locked as `publishing`. Publish, save and discard of a round run one at a time
  (a lock per round in the process; one replica), because Mastodon stores the idempotency key
  only after the post: two requests in flight would both post. The post uses the round id as
  Mastodon's `Idempotency-Key` (kept for an hour). A 4xx means nothing went out: the round is a
  draft again. Anything else may hide a post, so the round stays locked and the retry first
  looks for the round's link among the account's latest posts.
- Everything that goes into the post is validated: single-line fields, Latin letters and a few
  marks for names (no `@`, `#`, Markdown or a numbered-list start), versions by pattern, hosts
  only on the installation's domains (`UPDATES_LINK_DOMAINS` since 0.10.0, never an IP address;
  before it, a fixed list of the house's: bolha.*, gutocarvalho.net, gcn.sh, jornalismo.social,
  carvalho.life), https
  for upstream links, and the vaults never get an address.
- A draft token may have at most 20 drafts waiting (a leaked token fills the list, no more).
- With no `UPDATES_MASTODON_TOKEN`, posting is off and only "site only" publishes.

## Consequences

An agent can fill the drafts list but never publish; a leaked draft token costs drafts to
discard, not posts. Publishing by API after an approval in chat would need another decision
(a publish scope with its own audit).
