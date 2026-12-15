# Testing

Build before executable/browser checks so embedded web assets and the Swift helper are current:

```sh
./build.sh
GOCACHE="${TMPDIR:-/tmp}/burstpick-go-cache" go test -race ./...
GOCACHE="${TMPDIR:-/tmp}/burstpick-go-cache" go vet ./...
BURSTPICK_NATIVE_TESTS=1 GOCACHE="${TMPDIR:-/tmp}/burstpick-go-cache" go test -run TestNativeFocus -v
node browser_test.mjs /path/to/test-source /path/to/test-source/R0004002.DNG
```

Native tests require macOS framework access; sandboxed execution can prevent RAW rendering or Vision loading. The app's local listener and headless Chrome may also need the execution environment's normal escalation flow. Do not use accessibility automation.

## Go tests

- `main_test.go`: grouping/time basics, format recognition, scan/bundles, Trash/restore safety, HTTP boundaries, native picker and focus.
- `persistence_test.go`: preferences/state migrations, invalidation, restart, corrupt-state refusal, Undo retaining cached analysis.
- `decision_test.go`: tri-state defaults, first-keeper behavior, existing-Delete regression, rollback and picker boundary.
- `scan_test.go`: streamed partial groups, failed-scan rollback, batch decision atomicity.
- `sequence_test.go`: generated TIFF/JPEG MakerNotes in both endiannesses, malformed bounds, OM detailed modes, metadata overrides, duration/gap/cadence tests and optional real-file reference.
- `watcher_test.go`: real kqueue add/delete/switch, preserving choices/analysis and ignoring unrelated files.
- `sidecars_test.go`: precise filename matching, qualified-name precedence, exclusions, late/modified auxiliaries, image counts and Undo.

Optional independent reference validation:

```sh
BURSTPICK_METADATA_REFERENCE=/tmp/om-reference.json \
BURSTPICK_METADATA_FOLDER=/path/to/reference-images \
GOCACHE="${TMPDIR:-/tmp}/burstpick-go-cache" \
go test -run TestRealSequenceMetadata -v
```

The reference is an ExifTool JSON array with numeric/raw `DriveMode`, `SourceFile`, `FileName`, `DateTimeOriginal`, and `Model`. Use `exiftool -j -n -FileName -Model -DateTimeOriginal -DriveMode ...`. Relative SourceFile entries resolve under BURSTPICK_METADATA_FOLDER. ExifTool is development-only, not a shipped dependency.

## Browser harness

`browser_test.mjs` uses recent Node with native WebSocket, installed Google Chrome (`CHROME_PATH` can override), CDP and actual pointer/key events; no npm packages. It launches `./burstpick` with isolated config/profile and cleans up its processes. NSOpenPanel selection is injected at the HTTP boundary; actual metadata, previews, analysis and Trash use the native helper.

Use disposable source copies containing a 4–10-image burst plus a singleton, preferably an ORF burst and Ricoh DNG. Historically `/private/tmp/burstpick-final-source` held EM521733–EM521736.ORF and R0004002.DNG; confirm availability rather than assuming temp files persist. The harness makes further temporary fixture copies and performs destructive operations only there. It verifies original photo checksums and attempts recovery of test-copy Trash items even after failure. Automatic analysis may write `.burstpick-state.json` in the source fixture; do not point the harness at the user's live review folder.

The harness covers the shared Continuous review icon in both headers, cross-burst navigation, total numbering, filmstrip separators/scrolling, session restoration and live watcher updates in Continuous mode, plus layout, shared selectors/scores, viewport fit, zoom/full RAW detail, keyboard navigation, Cmd+Backspace, Cmd+X/C, background analysis interaction, watcher updates/removal of the open photo, sidecar confirmation/real Trash/Undo, List/Grid confirmation, thumbnail rows, per-photo return to Undecided, and scrolling, five-second toasts, persistence and a real executable restart on a new port.

A 2,400-photo metadata fixture with CDP-served JPEG previews checks bounded mounted card/thumbnail sources, unloading on long scroll jumps and when opening the viewer, zoom restoration, distant viewer navigation, and large-image/filmstrip release on close. It isolates browser resource retention from native scan time; the real-fixture checks still exercise native scanning, preview rendering, decisions and watcher refreshes.

Artifacts under `.build/`: `browser-test-results.json`, `browser-real-folder.png`, `browser-full-view.png`, `browser-continuous-view.png`, `browser-continuous-large-view.png`, `browser-trash-grid.png`, `browser-trash-list.png`, and `grouping-calibration.json`. Inspect relevant screenshots for visual changes. Do not count only existence of an image as proof that its content/zoom is correct.

Latest implemented changes passed race-enabled Go tests, vet, and the full headless browser regression, including sidecars and group command shortcuts. Rerun only checks justified by the next change; do not treat this statement as fresh validation after edits.
