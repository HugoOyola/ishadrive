# ishadrive

A fork of [File Browser](https://github.com/filebrowser/filebrowser) `v2.63.23`,
built and used daily by a small laser-cutting and signage workshop.

File Browser [is being archived on 2026-09-01](https://github.com/filebrowser/filebrowser)
and will receive no further fixes. We had already been extending it for our own
use, so we are publishing that work in case any of it is useful to someone else
in the same position.

Apache License 2.0, same as upstream.

> **Read this before deploying.** Upstream is archived, so its
> [security advisories](https://github.com/filebrowser/filebrowser/security/advisories)
> are the end of the story. Of the forty published, thirty-six were fixed
> upstream in the closing run of releases, and they are all here — this fork is
> based on the last one, `v2.63.23`. Four stay open forever.
>
> This fork fixes the only one of those four that reaches a default install:
> sessions outliving a password change
> ([GHSA-v7vv-5wj2-gfcj](https://github.com/filebrowser/filebrowser/security/advisories/GHSA-v7vv-5wj2-gfcj)).
> The other three need a feature that ships disabled — proxy authentication,
> the command runner, hooks. Leave them off. Nobody is coming to fix them, and
> with hooks on, a file named `; id #` is remote code execution.
>
> Beyond that, the parting advice still stands: do not expose this directly to
> the internet. Put an authenticating proxy in front (we use Cloudflare Access)
> and run it unprivileged in a container.

---

## What this fork adds

### Trash

Deleting moves a file into a hidden folder inside the user's scope instead of
removing it. Each item stores its original path in a `.origen` sidecar so it can
be restored to where it came from — or recovered by hand from disk if the app
ever fails. Items expire after 30 days.

A sidecar per item, rather than a central index, so two simultaneous deletes
cannot collide.

Can be disabled per instance with `FILEBROWSER_PAPELERA=off`. That matters when
a user's scope spans several mounts: the trash lives at the root of the scope,
so deleting from another disk means copying the file there first. On a media
library that can mean copying tens of gigabytes onto the system disk.

### File version history

Before anything overwrites a file, the previous contents are set aside. Fifteen
versions per file, thirty days. Restoring is itself undoable — the current
contents are archived before being replaced.

Three deliberate limits:

- Nothing above 512 MB is versioned. Fifteen copies of a video would fill a disk
  nobody asked to fill.
- Five minutes between versions. Editors that autosave every few seconds would
  otherwise flush the useful history out in a single afternoon.
- Deleting a file does not delete its history, so it survives a trip through the
  trash.

Hooks live at every write path, including the chunked-upload handler — which
opens and truncates the destination itself and does not go through `writeFile`.
That path is the one used by large files, which are exactly the ones you least
want to lose.

### Indexed search

Upstream walks the whole tree on every query. Measured against a real library of
158,311 files that is 3.2 seconds warm, which makes search-as-you-type
impossible.

This walks once, keeps the paths in memory, and answers from there: 40–170 ms.
The index refreshes itself every five minutes, and individual entries are updated
in place whenever something is uploaded, deleted, renamed or moved — rebuilding
the whole index on every upload would put you right back where you started.

Filters by file family and by modification date. Multi-word queries match in any
order.

### Previews and thumbnails for `.ai`

Illustrator files have been PDF internally since Illustrator 9. They are declared
as `application/pdf` and rendered with `pdftoppm`, so a folder of vectors becomes
a contact sheet instead of a wall of identical icons.

`.mov` is declared as `video/mp4` for the same class of reason — browsers refuse
the QuickTime type even when the container is playable.

### Office document editing

Integration with an [ONLYOFFICE](https://github.com/ONLYOFFICE/DocumentServer)
document server: double-click a `.docx` or `.xlsx` and edit it in place.

Three URLs are configurable because the three legs of the conversation are
genuinely different: what the *browser* loads, what *this server* uses to reach
the document server, and what the *document server* uses to reach back.

```
FILEBROWSER_ONLYOFFICE_URL       browser-facing, public
FILEBROWSER_ONLYOFFICE_INTERNAL  this server -> document server
FILEBROWSER_ONLYOFFICE_SELF      document server -> this server
FILEBROWSER_ONLYOFFICE_SECRET    shared JWT secret
```

The save indicator waits for the file's modification time to actually change,
not for the document server to acknowledge the request. Showing "saved" before
the bytes land teaches people to close the tab too early.

### Recent and Starred

Two views that anyone arriving from Google Drive expects. They render through the
normal file listing rather than a bespoke screen, so they inherit thumbnails,
selection, the context menu, and anything added later.

---

## Fixes worth calling out

**Changing a password did not end the session.** The token is a signed JWT
that was good until it expired, and nothing else was consulted. Reset a
compromised account's password and the browser already inside kept working
until the clock ran out. Upstream noticed the change and asked the client to
renew, but never refused the request — and it noticed by reading a value held
only in memory, so restarting the server handed the old token its validity
back. The token now carries a fingerprint of the password it was issued
against, checked on every request. No session store, no bookkeeping, and it
survives restarts because the truth lives in the database.
([GHSA-v7vv-5wj2-gfcj](https://github.com/filebrowser/filebrowser/security/advisories/GHSA-v7vv-5wj2-gfcj))

**A rejected session locked users out.** When the server refused a stored token,
the startup path rethrew the error, nothing caught it, and the app never
mounted — no file list, and no login form either. An expired session should take
you to the door, not leave you outside the building.

**Failed saves were abandoned silently.** The document server hands back a URL to
fetch the edited file from, built from whatever hostname it was reached by. The
old code string-matched that against a configured value; when it did not match,
the callback returned 500, the document server retried twice and gave up. Now the
host is rewritten unconditionally.

**Trash across mount points.** `rename` only works within one mount. Once shared
folders are mounted inside a user's scope, deleting from one means leaving that
mount, and the move fails even on the same disk. Falls back to copy-and-delete.

---

## Notes

Code comments are in Spanish, as is the added UI text. The Spanish translation
was completed along the way — upstream shipped 57 untranslated strings, including
the "a file with this name already exists" dialog, which appears at exactly the
moment someone has to make a decision.

This is not a product and we are not seeking to become one. It is one workshop's
working copy, published because the upstream project is closing and some of these
changes are the kind of thing you would otherwise have to work out from scratch.

If you want an actively maintained fork with a broader scope, look at
[FileBrowser Quantum](https://github.com/gtsteffaniak/filebrowser), which is a
separate and much larger effort by a different author.
