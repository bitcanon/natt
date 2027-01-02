# Documentation

| Path | Purpose |
| --- | --- |
| `README.md` | Short pitch, quick start and links to the wiki |
| `docs/wiki/*.md` | Sources for the [GitHub wiki](https://github.com/bitcanon/natt/wiki) pages |
| `docs/gifs/` | Demo definitions: `<name>.txt` (commands) and `<name>.conf` (settings) |
| `docs/img/` | Generated GIFs, referenced by the README and the wiki |
| `script/docs-gifs.sh` | Renders the GIFs |

## Publishing the wiki

`docs/wiki` is the source of truth; never edit pages in the GitHub wiki. GitHub
creates the wiki repository when its first page is saved, so create any page in
the web UI once. Then commit and push `docs/img/` (wiki pages embed GIFs from
`raw.githubusercontent.com/bitcanon/natt/main/docs/img/`) and run:

```sh
script/publish-wiki.sh --dry-run   # Show what would change
script/publish-wiki.sh             # Copy docs/wiki/*.md to the wiki and push
```

The role list in `Terminal-Colors-and-Themes.md` is generated and checked by
`go test ./internal/model`; refresh it with
`NATT_UPDATE_README=1 go test ./internal/model`.

## Generating GIFs

```sh
script/docs-gifs.sh --list       # Show the demos
script/docs-gifs.sh --preview    # Fast text check only
script/docs-gifs.sh              # Check, then render changed demos
script/docs-gifs.sh --force tasks
```

Each demo is recorded as text first and fails on `--More--` paging,
`% …` errors, `unknown command`, `usage:` or `panic` (override with `FORBID`
in the `.conf`). Rendering runs on a throwaway copy of the demo data with a
changed admin password, and only when the demo, natt binary, autotyper version
or frame changed. It needs Go, and downloads autotyper and its GIF renderer on
first use (set `AUTOTYPER` to use an existing binary).

### Adding a demo

1. Add `docs/gifs/<name>.txt` with one command per line.
2. Add `docs/gifs/<name>.conf` with `DESC`, `TITLE` and `EXEC` (`natt shell`
   or `bash`). Optional: `COLS`, `ROWS`, `CHAR_DELAY`, `PRE_DELAY`,
   `POST_DELAY`, `FRAME`, `FORBID`.
3. Keep output shorter than `ROWS` so paging doesn't swallow keystrokes.
4. Run `script/docs-gifs.sh --preview <name>`, then render and check the GIF.
