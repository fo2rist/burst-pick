# Working on BurstPick

BurstPick is a macOS-only local photo-culling app, distributed as one executable. Read this file first; open the focused documents below only when needed. Keep README.md written for people using the app, and keep implementation context in doc/.

Use a dedicated Git worktree for each agent session to keep that session's changes isolated.

## Read when needed

- [Architecture and UI contracts](doc/architecture.md): source map, concurrency, progressive scanning, watcher, frontend state and zoom.
- [Grouping and camera metadata](doc/grouping.md): MakerNotes, timing fallback, calibration and limitations.
- [Persistence, sidecars and Trash](doc/state-and-files.md): schemas, filename matching, deletion and Undo safety.
- [Testing](doc/testing.md): Go checks, native/headless browser tests, fixtures and artifacts.
- [Development and installation](doc/development.md): build, run, sandbox staging, atomic executable replacement and local auth.

## Preserve these requirements

- Keep the shipped app a single executable with no external runtime packages or network services. Go standard library + embedded Swift helper + plain browser JS/CSS.
- Do not use macOS accessibility automation. Use unit tests, native APIs and headless Chrome/CDP.
- Never run destructive tests on the user's actual photos. Use disposable copies and restore test-copy items from system Trash. Do not permanently delete photographs.
- Decisions are Delete / Undecided / Keep, with Undecided as default. Both views use `decisionSelector`; do not duplicate it. Auto-reject peers only when Keep is the first decision in an entirely undecided burst.
- Global Trash confirms with List / full-window Grid. Group Trash and Cmd+Backspace skip confirmation. All go to system Trash and support Undo, including matching auxiliary files.
- Keep review controls responsive during background analysis. Preserve choices, analysis, focus and zoom across refreshes where applicable.
- Grid decision controls belong in the card header; focus/subject share one footer line. Viewer controls stay in one compact header with focus/subject beneath the filename. Keep actions are green, suggestion stars golden (button star outlined black).
- Do not reintroduce manual focus-region controls, numeric photo-selection shortcuts, estimates warnings, permanent deletion, Empty trash, or status ribbons. Messages are five-second bottom overlay toasts.

## Finish work

Always commit completed changes and bring those commits back to the local `main` branch before reporting the task finished. A worktree is for isolation, not the final destination: do not leave completed work only in a worktree. Preserve unrelated local changes when integrating, resolve conflicts, and verify that `main` contains the completed commits. Do not push unless requested.

Run checks appropriate to the change; see doc/testing.md. Build before testing the executable. For browser changes, verify live updates/navigation as well as initial rendering. Update the relevant focused docs when behavior changes. If installing the requested update, atomically replace the executable and restart the verified BurstPick listener; report its freshly printed URL, never record authentication tokens in project docs.
