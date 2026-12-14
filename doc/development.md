# Development and installation

The project lives in `~/Develop/burstpick`. The user runs the root `burstpick` executable; `build.sh` atomically replaces `./burstpick`, ready to run. Restart an existing listener to use the new build. macOS + Xcode command-line tools + Go 1.23+ are required. There are no third-party runtime dependencies.

```sh
./build.sh
./burstpick --no-open --port 65292
```

Build compiles `native/main.swift` into a temporary helper and atomically replaces `native/helper`, then Go embeds it along with `web/*`. The executable is built in a temporary staging directory and atomically moved to `./burstpick`. Swift/Go caches go under TMPDIR. See testing.md before modifying test fixtures or performing destructive checks.

## Restricted editing environments

If the project is outside current writable roots, copy it into a unique `/private/tmp/burstpick-...` staging directory, edit/build/test there, then use the permitted escalation mechanism to install the concrete tested files. Check the installed source has not changed concurrently before copying. Environment permissions are session-specific; do not assume a past approval changes current rules.

Install binaries atomically: copy to a fresh temporary file in the target directory, preserve executable mode, and `os.replace` it over the target. Overwriting an existing running binary inode in place can trigger macOS code-signature caching and exit 137. Do this for root `burstpick` and `native/helper` when replacing them. Install changed sources/tests/docs and relevant validation artifacts as well.

## Restart and authentication

1. Find the listener on the app's port with lsof (historically 65292).
2. Verify its process command is the installed BurstPick executable before stopping it. Do not terminate an unrelated listener.
3. Send SIGTERM and start `~/Develop/burstpick/burstpick --no-open --port 65292` in a persistent execution session.
4. Give the user the newly printed authenticated localhost URL. Each process has a new token; old URLs/cookies can be stale. Never commit/store tokens in these docs.

No folder flag means the remembered folder is used. The frontend loads it through the normal scan flow after opening. Do not force a new live scan merely for testing or mutate the user's decisions. Separate headless tests use isolated browser profiles/config; avoid opening multiple test app instances in the user's browser because the session cookie is host-scoped rather than port-scoped.

The user's live photo directory has been `~/Pictures/OM Workspace`, with additional Ricoh examples under `~/Pictures/Ricoh`. Treat these as user data, not disposable fixtures. Use read-only inspection or copies. The specific metadata example EM520051–EM520053 is a three-shot burst. See grouping.md for the validated algorithm and testing.md for disposable fixture conventions.
