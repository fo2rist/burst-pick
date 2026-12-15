# Architecture and UI contracts

## Source map

| File | Responsibility |
|---|---|
| `main.go` | Types, HTTP routes, authentication, preview/analysis endpoints, Trash/Undo orchestration, executable startup |
| `scan.go` | Inventory, RAW/JPEG bundles, streamed metadata, progressive groups, state rollback/commit |
| `sequence.go` | Bounded TIFF/ORF/DNG/JPEG MakerNote reader; no ExifTool runtime dependency |
| `grouping.go` | Metadata-first grouping, first-to-last duration and secondary timing limits |
| `sidecars.go` | Inventory and exact-name auxiliary association |
| `watcher_darwin.go` | Native kqueue directory watch, debounce and reconciliation |
| `persistence.go` | Preferences, decisions and analysis schemas, migrations and atomic writes |
| `trash.go` | Native system Trash adapter |
| `native/main.swift` | ImageIO metadata/previews, Vision subject detection, subject sharpness, NSOpenPanel and FileManager Trash |
| `web/index.html`, `web/app.js`, `web/style.css` | Browser interface; no framework or package manager |
| `build.sh` | Compile Swift helper, then embed helper and web assets in Go executable |

The HTTP server binds loopback only. The printed URL sets a session cookie; requests are guarded by Host/Origin/token checks and a restrictive CSP. Native image processing stays on the Mac. The helper is extracted into a per-process temporary cache and removed on normal shutdown.

## Concurrency and refresh

`App.mu` guards state/maps; `App.op` serializes scans, settings, decisions and deletion/restore commits. Analysis runs outside those locks, with bounded workers; its final commit takes `op` then `mu`, revalidates file stamps and saves the result. Follow that lock order.

`scan` streams helper metadata as NDJSON, publishing partial groups every few records/time slice. Swift flushes stdout after each row. Selected folder name appears immediately; Loading and an animated line remain until the scan completes. The UI skips unchanged scan polls and reuses grid cards by photo ID and sidebar buttons by cover photo ID through completion. Keeping visible images connected prevents blank frames while viewport observers catch up. A failed scan restores the previous state. Preferences commit at successful completion. `readImageInventory` keeps image paths separate from matching auxiliary file info so auxiliary files are not sent to ImageIO or counted as photos.

The watcher starts in `main`, follows the current successfully scanned folder, and registers native vnode events. It compares stable inventories after about 400 ms; a two-second reconciliation catches copy completion and missed events. It uses `op.TryLock` and ignores unrelated files/app state-file writes. Sidecar changes count as inventory changes; orphan sidecars do not. Successful scans increment the state revision. The frontend checks `/api/changes` every 800 ms and fetches full state only for a new completed revision. Polls pause during busy operations, opening folders, settings and confirmation. Trash, Undo and watcher refreshes retain the active photo by ID across regrouping. If it disappears or becomes hidden, select the nearest surviving photo in the previous visible order, preferring the next on ties. Trash and Undo reveal the selected grid card. Watcher updates do so only if it was already in view; an empty viewer closes.

## Frontend contracts

- Review position belongs to the folder. The browser serializes selection writes to `/api/selection` and skips superseded requests. On open, resolve the saved filename against the completed scan and active filters, then reveal the selected card and its sidebar row. If unavailable, show the first visible photo without overwriting the saved position until review resumes. Sidebar rows are reused across redraws. Scroll the sidebar independently when the current row changes or moves.

- `decisionSelector` is shared by grid and viewer. `fillScore` is shared by the grid footer and viewer detail line; `updateScores` refreshes both as analysis arrives.
- Grid headers: filename / centered selector / file type and zoom controls. Footer: one focus/subject line, same score colors. Card height accounts for controls and a 38px bottom allowance. Fitted images pass wheel scrolling to the page; zoomed images pan internally.
- Viewer fills the viewport; one compact header includes filename, score/subject, a scrollable burst strip, navigation, zoom/Fit, selector and close. Thumbnails have green/red decision dots and a neutral active outline.
- ImageIO adds optional numeric EXIF fields to `capture` during metadata scanning. The primary image supplies the settings for a RAW + JPEG pair. Missing fields stay absent so zero EV and flash off remain distinct from unknown values.
- Grid and viewer share one image info toggle. The panel sits outside the scrolling zoom viewport. When visible it samples the loaded preview at 192 × 128 and plots 128 luminance bins with square-root height scaling. No histogram is persisted or requested from the server.
- `attachZoom` implements trackpad/touch pinch, pan and Fit. Zoom percentages use original image dimensions. Quick previews are 1000px (grid), 3000px (viewer), 160px (sidebar); zoom beyond preview detail requests full-resolution rendering. Preserve per-photo zoom state.
- Whole folder includes singletons; Bursts only hides them. The eye toggle between the mode selector and Analyze all hides groups whose remaining photos are all Keep, including singletons. Mixed Keep/Delete groups remain visible until their Delete photos are trashed. The toggle survives page reload within the session. Sidebar counts are gray while undecided, solid green for all Keep, outlined green for fully decided mixed groups, and outlined red for all Delete. Filtering follows decision, Trash/Undo and watcher updates; an emptied view shows a review-complete message. Arrow navigation and advancing shortcuts use visible groups.
- The shared Continuous review icon sits in the main top header (after the eye filter) and beside the viewer filename. Its pressed state and tooltip identify Continuous versus Bursts review; the mode survives session reloads. Continuous lists every photo in the visible groups, lets Left/Right cross burst boundaries, and numbers the viewer across that full sequence. Its horizontally scrollable filmstrip includes all visible photos with thin gray separators between groups. Whole folder / Bursts only and Hide completed still filter the sequence. Selecting a photo keeps its original group current, so group actions, auto-reject peers and suggestion scores remain scoped to that group. Switching modes and watcher/decision refreshes preserve the active photo when visible.
- Continuous grid entries are lightweight, sized placeholders. An IntersectionObserver mounts card controls, image and zoom handlers only within 350px of the viewport; leaving that window removes image sources, cancels pending full-detail images, destroys zoom handlers and releases card contents. Only per-photo zoom numbers and metadata remain. Sidebar and filmstrip thumbnails load within 64px of their own scroll viewport and remove sources outside it. Opening the viewer suspends Continuous grid previews and sidebar thumbnails; closing releases the large image and filmstrip and resumes the grid at the focused photo. Returning at Fit starts with a quick preview, requesting full detail only when zoom needs it. Group lookup and suggestion maps keep card/analysis work scoped to mounted cards, and filmstrip navigation updates only the previous/current indicators when decisions are unchanged.
- Analyze all / Stop analysis is one button with a tiny progress line along its bottom edge and no numeric progress text. Analyze all is disabled when every photo in the folder has successful cached analysis, including on initial folder load and refresh. Per-burst Analyze is hidden when auto analysis is enabled or every photo in the group is analyzed. Both actions skip successful cached results and retry failures. Sidebar rows show an animated 2px line from the thumbnail's right edge to the row's right edge only while photos in that group are actively being analyzed. Progress hides after completion or Stop; controls and shortcuts continue working during analysis.
- Global Trash confirmation switches between List and an almost full-screen Grid modal with a 6px outer gap, rounded border and 12px inner padding. Switching animates the modal bounds and fades in the selected content; rapid reversals start from the visible bounds. Reduced-motion preferences skip animation. The grid content scrolls while actions stay visible.
- Status/error messages use `message` and clear after five seconds. They overlay the bottom without affecting layout.

See README.md for the complete human-facing shortcut table. Cmd+X/C use `markGroupAndAdvance`; Cmd+Backspace uses `trashFocused`. Text fields, editable content and other dialogs retain normal editing shortcuts. Destructive/group command key repeats are ignored. Group button clicks mark decisions without advancing; command shortcuts advance after successful marking.
