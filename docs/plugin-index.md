# Plugin index format

The market index schema (`registry.json`) that a Bangzi host reads when installing plugins.

The market reads a `registry.json`:

```json
{
  "version": 2,
  "updatedAt": "2026-12-10T00:00:00.000Z",
  "plugins": [
    {
      "id": "bark",
      "npmPackage": "@bangzi-dev/plugin-bark",
      "version": "1.1.0",
      "integrity": "sha256:<hex digest of the packed tarball>"
    }
  ]
}
```

- `version` is the schema version of the file. This host understands up to
  **2**, and refuses anything newer with a message saying so, because silently
  ignoring a field it has never been taught is how a schema bump weakens checks
  on the machines that did not upgrade.
- `integrity` pins the exact tarball bytes. From schema version 2 every entry
  must carry it, and an entry without one is refused. Version 1 indexes predate
  the field, so they still install, but the marketplace marks those plugins
  **Unverified** and the install result says so.

What this protects: a tampered artifact in transit, in a cache, or at a mirror.
What it cannot protect: a compromised index, because whoever writes the catalogue
also writes the hashes. Signing the index is the follow-up; until then, point
the index URL at a file you control and review the digests. The full threat model
is in the comment on `internal/plugin/market`.
