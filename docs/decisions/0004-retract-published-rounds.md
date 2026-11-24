# 0004. Retracting a published round

- Status: Accepted
- Date: 2026-11-24

## Context

On 2026-11-24 two rounds went out, the first with an item under the wrong family and address.
The wrong post was deleted on Mastodon by hand, but the round stayed on the site and in the
feeds: a published round had no way back, and the only fix was editing the database.

## Decision

- A new status, `retracted`, reached only from `published`, by an editor (Magos, Fundador)
  behind sign-in and CSRF (`POST /drafts/{id}/retract`), with a confirmation checkbox and an
  optional one-line reason (200 characters). No token or API route can retract.
- The post on @atualizacoes is deleted **first**; the round changes only when Mastodon answers
  200, or 404 (already gone: a repeated delete or one made by hand). Any other answer changes
  nothing and the button can be used again. A deleted post cannot be brought back, so there is
  no "unretract": a fix is a new round.
- Rounds without a post of ours call nobody: site-only rounds, and imported rounds, whose post
  belongs to the old @updates account (the page says it stays there).
- The row stays, with `retracted_at`, `retracted_by` and `retract_reason`, and keeps its
  `mastodon_id`, so `import-mastodon` never brings it back. Every public query already filters
  on `published`, so it leaves the site, feeds, app pages and stats at once; the drafts page
  lists it under "Recently published" with who, when and why.
- Not built: correcting a published round in place (edit the round and the post). Retract and
  publish again covers it with less code that can go wrong.

## Update (0.2.1, 2026-11-24)

The reason is required (3 to 200 characters), not optional: the first real use sent the form
without the checkbox and nothing happened, so both fields are now `required` in the form and
checked by the server, and the record always says why.

## Consequences

An editor can undo a wrong publication in one step, and the record of what went out stays.
A leaked editor session could take rounds off the site and delete their posts; the same
session could already publish, so the exposure is of the same kind. Feed readers and caches
(public pages are cached for 60 seconds) may keep the round a little longer.
