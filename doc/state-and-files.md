# Persistence, auxiliary files and Trash

## Saved state

- Preferences: `~/Library/Application Support/BurstPick/settings.json`; `BURSTPICK_CONFIG_DIR` overrides the directory for tests. Version 2 stores `gap` (first-to-last duration), `adjacentGap`, `auto`, `autoReject`, `mode`, and `lastFolder`. Version 1 migrates timing to 1s/1s because `gap` previously meant an adjacent interval, preserving the other preferences. Explicit startup folder overrides the remembered folder.
- Photo folder: `.burstpick-state.json`, version 3, filename-keyed records with `decision`, analysis and analysis version, legacy analysis region, and source size/mtime fingerprint. The optional top-level `selectedPhoto` stores the primary filename. The browser resolves the photo against visible bundles after scanning, so changes in burst numbering or membership do not invalidate the selection. Partial scans never save a selection. Cached analysis is reused unless the image source changes. Records for trashed images remain, enabling Undo to recover analysis. Keeper-only/v2 states migrate; invalid or unsupported files are not overwritten. JSON saves use temp files and atomic replacement.
- Default decision is `undecided`. Only an explicit `delete` decision permits backend Trash. Batch decisions are transactional. First-keeper peer rejection applies only when every photo in the burst is currently Undecided; any existing Keep or Delete prevents it.

## Photo bundles and auxiliaries

`Photo.Files` holds image files only: RAW + JPEG with the exact same stem form one selectable photograph. `Photo.Sidecars` separately lists matching auxiliary files. FileCount/ScanTotal remain image counts; sidecars do not create cards or affect focus analysis. Per-photo stamps include both images and associated auxiliaries so the watcher sees companion changes.

Allowed auxiliary extensions (case-insensitive): `.dop`, `.xmp`, `.acr`, `.afphoto`, `.af`. A file must match an image's exact stem or full filename: `IMG_1234.xmp`, `IMG_1234.ORF.dop`. Stems remain case-sensitive for safety on case-sensitive volumes; image/auxiliary extensions are normalized. An exact full-image-filename match takes precedence over a conflicting stem match. Prefix matches, renamed derivatives, directories, symlinks, unmatched auxiliaries and shared catalogs are excluded. Affinity `.afphoto` / `.af` are editing documents, not inherently sidecars; this app includes same-name documents at the user's explicit request.

`sidecarsByStem` and `readImageInventory` centralize association for scans, watcher reconciliation and deletion. Trash re-reads matching auxiliaries immediately before moving files, so a recently created or modified sidecar is included even if the prior scan did not know it. Required image files still undergo original stamp and regular-file validation. Global confirmation lists known image and auxiliary filenames and explains companions are included; its contact sheet shows one preview per photo.

Primary references: [DxO sidecar preferences](https://userguides.dxo.com/en/photolab/preferences), [Adobe XMP/ACR sidecars](https://helpx.adobe.com/uk/lightroom-classic/desktop/organize-photos-in-lightroom-classic/create-xmp-acr-files.html), [Affinity native formats](https://www.affinity.studio/help/media-place-images/).

## Deletion and Undo

Swift calls `FileManager.default.trashItem`; real files live in system `.Trash`/`.Trashes`. The helper rolls back partial moves on error. `.burstpick-trash/batch-.../manifest.json` contains names and actual system Trash destinations. The Go layer validates locations and handles manifest-write rollback. There is no permanent-delete endpoint or Empty trash UI.

- Global Trash: confirmation with thumbnail List / almost full-screen Grid modal with a rounded border and small outer gap; animated switching respects reduced motion, including marked singletons hidden by Bursts only. Each photo has a small Undo button (right of the list filenames or top-right of its grid preview) that immediately persists Undecided for the entire RAW/JPEG/auxiliary bundle and removes it from both preview modes. Cancel retains those decision changes. Counts update after each removal; confirming Trash revalidates the remaining Delete decisions. While a decision update is pending, confirmation controls and Escape are disabled; failure keeps the photo in the preview and shows an inline error. With no photos left, Move to trash is disabled.
- Group Trash: directly move only marked photos in that group, no confirmation.
- Cmd+Backspace: explicitly mark the focused photo Delete, then move only that photo and its companions; advance focus. This also applies to an earlier keeper. Undo restores files; the saved decision at deletion is Delete.
- Cmd+X/C: mark the entire current group Delete/Keep and advance; these shortcuts do not move files.

Undo restores the most recent batch, checks every destination before moving, refuses overwrite, and rescans. Legacy app-local recovery batches remain readable. If Finder empties system Trash, those files cannot be recovered by the app. TrashCount counts all files including companions, while FileCount counts images only.
