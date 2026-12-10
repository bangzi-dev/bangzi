---
name: release-notes
description: Polish a Bangzi GitHub Release's notes after publishing, and phrase the version tag annotation. Use whenever cutting a release tag, publishing a new version (发布新版本/打 tag 发版), updating release notes or 更新说明, or writing the Highlights section of a Release page. Prepends a readable core-changes overview while preserving the GoReleaser-generated rollback, changelog, and migration sections.
---

# Bangzi Release Notes

Goal: a human-readable **Highlights** overview at the very top of the Release page, with the generated sections below it untouched.

## Gather facts (don't invent)

- Current body first: `gh release view vX.Y.Z --repo bangzi-dev/bangzi --json body -q .body` — save it; you will edit, not replace.
- Previous release: `gh release list` (Latest before this one) gives the diff base tag.
- Themes, not commits: `git log --merges --oneline <prev-tag>..origin/main` — group the PRs into 3–5 user-visible themes with their PR numbers.

## Write the Highlights block

Prepend this shape (English, matching existing Release pages):

```markdown
## Highlights

<one paragraph: what kind of release this is, its main thrust, and the upgrade consequence (e.g. no database migration means a straight binary/image swap)>

- **<Area>** — <what changed and why it matters, with PR refs>
- **<Area>** — ...
```

Rules learned the hard way:

- **Do not wrap lines yourself.** Each paragraph and each bullet is one single long line; the renderer wraps. Hard-wrapped paragraphs are the one formatting change reviewers will ask to undo.
- Bold lead per bullet; plain language about user-visible effects, not internal refactors — unless the refactor *is* the theme (v0.0.3 was a frontend-stack release).
- State migration status accurately — copy it from the generated note at the bottom of the current body.
- No private IPs, hostnames, local paths, or tokens anywhere in the text; placeholders only.

## Apply, preserving generated sections

New body = Highlights + blank line + the existing body byte-for-byte below it. The GoReleaser sections (**Upgrading** rollback commands, **Changelog**, the SQLite-migration note) must survive verbatim:

```sh
cat highlights.md current-body.md > new-body.md   # highlights first, generated body after
gh release edit vX.Y.Z --repo bangzi-dev/bangzi --notes-file new-body.md
```

For the tag itself, use an annotated tag on a green-`main` commit: subject `vX.Y.Z`, one short paragraph of themes, then the rollback/migration tail line used since v0.0.2. The tag message is for `git tag -l` readers; the Release page body gets the full Highlights treatment above.

## Verify

- `gh release view` shows Highlights first, then Upgrading.
- Rollback line and migration note each still present exactly once.
- Every PR number cited exists in the merge log; assets unchanged (this edit touches notes only).
