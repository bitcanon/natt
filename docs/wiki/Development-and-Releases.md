# Project layout

```text
cmd/                  # Application entry, interactive prompt, completion
internal/interpreter/ # Command processing and configuration format
internal/model/       # Application state
internal/runtime/     # Running/startup snapshots and dirty tracking
internal/storage/     # Startup loading and atomic saving
internal/config/      # User configuration paths
script/install.sh     # Install/update the SSH server as a systemd service
script/build.sh       # Increment the build number and build locally
script/release.sh     # Tests, cross-compilation, and releases
version               # Calendar version and build number
```

Interactive command names, descriptions, and mode/role availability are
registered in `internal/interpreter/commands.go`. Access-list entry,
access-group, and several configuration commands also use its grammar
definitions for execution and contextual help; other commands still use the
existing interpreter handlers and completion code. Configuration loading and
the outer CLI remain separate.

# Versioning and releases

NATT uses calendar versions such as `26.12.1` for the first release in
December 2026. The components are two-digit year, zero-padded month, and a
release number starting at 1 each month. Git tags use the `v` prefix, for
example `v26.12.1`. This is CalVer, not necessarily a strict SemVer tag.

The `version` file contains the release version and build counter, separated
by a space. Both values are embedded into the binary, so `natt --version` and
`show version` report, for example, `26.12.1 (build 1234)` regardless of the
current directory. `./script/build.sh` increments the counter and builds
`dist/natt` (or `dist/natt.exe` on Windows). A plain `go build` embeds the
current file contents but **does not increment** the counter. A failed
scripted build may consume a number; numbers are not reused automatically.

For a release, update the calendar version in `version` and commit any pending
changes. Run `./script/release.sh` with a clean worktree. It runs tests,
increments the build counter, automatically commits that change, then builds,
tags and publishes the release. All platform binaries share the same build
number. If a later build or publishing step fails, the release commit remains;
inspect the repository and release state before retrying. The script requires
`git`, `go`, `gh`, `tar`, and `zip`, plus a configured remote and authenticated
`gh`. Separate clones can allocate the same number independently; coordinate
counter changes when collaborating.

The `version` line in saved configurations records the application release,
not the build number or a configuration schema version. Existing configurations
remain readable; compatibility is not determined by the calendar version.


