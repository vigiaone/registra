# 0013. The installation writes its own texts

- Status: Accepted
- Date: 2026-12-27

## Context

registra was written for the bolha, and its pages said so: "What changed in the bolha", with the
names of the two families of services. Anyone else who installed it published a page about somebody
else's services.

## Decision

- The texts in the code speak of services in general.
- `texts` in `registra.yaml` replaces the ones in a closed list (`ownTexts`), per language. The
  bolha's words are in the bolha's file.
- The families keep their values in the API, the database and the files (`bolha`, `gcn`, `both`);
  only the name on the page changes.
- The texts are plain: the templates escape them like any other value. An error names the key, never
  the text.

## Consequences

- An installation of the bolha without `texts` shows the general ones.
- The section titles of the Mastodon post (`## Bolha Updates`) are still in the code, because
  `import-mastodon` reads them back.

Since 1.8.0 the titles of the post's sections are own texts too (`post_bolha`, `post_gcn`, `post_both`, always in
the installation's language: the post has one), and the footer names the posting account from `posting.account`.
