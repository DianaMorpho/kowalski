# Migration

## From an older Kowalski home

`kow migrate` copies an older Kowalski home into a new one and only reads the old one, so you can try the new version next to the one you run today and drop it if you do not like it.

| What | What happens |
|---|---|
| `kowalski.db` | Copied over a read-only connection as one snapshot (`VACUUM INTO`), so the old `kow run` keeps writing meanwhile. The copy's tables are brought up to date; every direction, session, message, grade, decision item and summary stays, and each message keeps its chat app id in `external_message_id`. |
| `inbox/` | Copied up to the last complete line, so the copy carries on where the old `kow run` stopped. |
| `config.json` | Rewritten without the keys this version no longer reads, such as the CLI profiles an older version used to write to the chat app. `llm_cli`, `notes_interval`, `user_open_id` and the other values stay. `notes_dir` and `obsidian_vault` are written out for the new home. |
| Notes vault | Created for the new home. Notes the old version kept in online documents are not copied: export them to Markdown and run `kow dir import-note`. |
| Hooks, launchd service | Not touched. `kow setup install` in the new home adds its own; until then, the new `kow run` reads the sessions through botmux alone. |

### Try it

```bash
make build                                    # or scripts/install.sh
export KOWALSKI_HOME=~/.kowalski-v1-preview   # the new home; the old one stays as it is

./kow migrate --from ~/.kowalski-preview --dry-run   # counts and says what it would do
./kow migrate --from ~/.kowalski-preview             # add --force to replace an earlier try

./kow run --llm-limit 0 --summary-limit 0     # first look without LLM calls; drop the flags to run for real
./kow dashboard current --open                # in another terminal
```

Then open `$KOWALSKI_HOME/notes` as a vault in Obsidian ([obsidian-setup.md](obsidian-setup.md)). Directions start without a notes file: their notes begin with the next messages, unless you import the old ones:

```bash
./kow dir import-note "<direction>" exported-notes.md
```

`kow migrate` refuses to run while the new home's `kow run` is running, and refuses a new home that already has `kowalski.db` or `config.json` unless you pass `--force`, which deletes that home first.

### Switch over

1. `kow setup install` with `KOWALSKI_HOME` set to the new home: it adds the new home's hooks and its own launchd service, next to the old home's.
2. Stop the old home and take its hooks off the way you installed it; for a home set up with `kow setup`, that is `KOWALSKI_HOME=~/.kowalski-preview kow setup reset --yes`.

While both run, both read the same sessions, and an urgent decision can reach you twice.

### Roll back

`KOWALSKI_HOME=~/.kowalski-v1-preview kow setup reset --yes --purge` removes the new home with its hooks and service. The old home was never changed.

## Before publishing on GitHub

The history of this repository has commits made with a company email and files that are no longer in the tree. Publish a single squashed commit of the current tree instead of the history:

```bash
make lint-leaks                                   # put private names in ~/.config/kowalski/leak-patterns first
git checkout --orphan public                      # a branch with the current files and no history
git add -A
git -c user.name="<name>" -c user.email="<login>@users.noreply.github.com" commit -m "Kowalski 1.0"
git log --format='%an <%ae>' | sort -u            # one author, no company email
git push git@github.com:<login>/kowalski.git public:main
```

Push only the `public` branch: no other branch or tag. Set `user.email` in the public clone to the GitHub noreply address, so later commits do not bring the company email back.
