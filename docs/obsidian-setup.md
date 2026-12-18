# Obsidian setup

Kowalski writes each direction's notes as a Markdown file in a folder it keeps under git. Obsidian is the best place to read and edit them; nothing in Kowalski needs Obsidian to run.

## The vault

```
notes/                      # notes_dir, $KOWALSKI_HOME/notes by default
├── INDEX.md                # one wikilink per direction, rewritten after each notes round
├── directions/<slug>.md    # one file per direction
├── knowledge/              # yours: Kowalski never writes here
├── archive/                # notes of removed directions, with their history
└── .git/                   # every write by Kowalski is a commit; your edits are committed before its next write
```

Each notes file starts with frontmatter that Kowalski owns (`kowalski_direction_id`, `direction`, `updated_at`, `covered_until`). Keys you add, such as `tags` or `aliases`, are kept.

## Open it

1. In Obsidian: *Open folder as vault* and pick `notes_dir`. Obsidian names the vault after the folder.
2. If the vault has another name in Obsidian, tell Kowalski: `kow setup install --obsidian-vault "<name>"` (or `obsidian_vault` in `config.json`). The dashboard's *Open in Obsidian* button opens `obsidian://open?vault=<name>&file=directions/<slug>`, so the name must match.
3. `notes_dir` must be the root of the vault, not a folder inside another vault, or the links point to the wrong file.

### Several vaults

Each Kowalski home has its own `notes_dir` and `obsidian_vault`, so a work home and a preview home can each have a vault. To keep the notes inside a vault you already use, make that vault's root the `notes_dir` (`kow setup install --notes-dir ~/Obsidian/work`); Kowalski adds `INDEX.md`, `directions/`, `knowledge/`, `archive/` and a `.gitignore`, and leaves everything else alone.

## Recommended settings

- *Editor → Default editing mode: Live Preview*, so tables, callouts and diagrams render while you edit.
- *Files and links → Use [[Wikilinks]]* on: `INDEX.md` links to the notes with wikilinks.
- Mermaid needs no plugin: Obsidian renders ` ```mermaid ` blocks, and each notes file starts with a colored overview diagram.
- `.gitignore` already leaves out `.obsidian/workspace*.json`, `.obsidian/cache` and `.trash/`. To keep your Obsidian settings out of git too, add `.obsidian/` to it.

## Ask Kowalski to change the notes

Write a `kowalski` callout anywhere in a notes file:

```markdown
## On-call

> [!kowalski] Only list P0 alerts here
> and drop the resolved ones older than a week
```

On the next notes round, or when you press *Sync now* in the dashboard, Kowalski stores the callout as a comment on the section it sits under, rewrites the notes to answer it, and takes the callout out of the file. It does this even when no session sent anything new. Its reply shows in the dashboard's comments panel and in `kow dir comment ls <direction> --all`. A comment that sets a lasting rule ("from now on, …") is added to the notes' own rules at the end of the file.

You can also edit the text directly: Kowalski reads your edits as a git diff and keeps them over its own wording. To see what changed, run `kow dir notes-history <direction>` or open the history in the dashboard.

## Links in the notes

- `[m12](kowalski://message/<session>/<message>)` points to the message a statement comes from. The dashboard opens it with the messages around it; Obsidian shows it as an external link it cannot open.
- `[[directions/<slug>|<name>]]` in `INDEX.md` opens a direction's notes in Obsidian.
