# 8. A workspace synced with a folder

- Status: accepted
- Date: 2026-12-09

## Context

Teams want their collections in Git, next to the code, reviewed and merged
like it. Otter keeps everything in one SQLite database (ADR 1), which Git
cannot diff or merge.

Options considered: driving Git from Otter (status, commit, pull, push),
exporting and importing a folder by hand, or keeping a folder in step
with the database.

## Decision

- A workspace can be **linked to a folder**. Otter writes the collection
  there as text files and reads back what changes on disk. Git itself is
  left to the user's tools: Otter runs no Git command.
- **For a linked workspace, the folder is the source of truth of the
  collection.** SQLite is its local index (tree, search) and keeps what
  never goes to the folder: history, runtime variables, secret values,
  open tabs and unsaved drafts.
- **No database/folder conflict.** Every change made in Otter is written
  to disk inside the command itself, so the database never holds a change
  the folder lacks. After a pull, only the disk can have changed, and it
  is applied. Conflicts between versions are Git's, solved in Git.
- **Native format, lossless**: one YAML file per request, a `folder.yml`
  per folder (its variables, headers and the order of its children), an
  `otter.yml` at the root, `environments/*.yml`. Keys in a fixed order,
  defaults left out, one line per header or variable: small diffs, easy
  merges. Bruno's format was not reused: it cannot hold Otter's ignored
  headers, folder headers or disabled parameters.
- **Stable identity**: requests and folders get a `uid` (UUID v7, sorted
  by creation time), written in their file. The integer ID stays the
  internal key. A renamed or moved file keeps its `uid`, so it is a move,
  not a delete and a create, and keeps its history. A duplicated `uid`
  (file copied by hand) is replaced in the second file.
- **Reference state**: a `sync_file` table holds, per file, its path,
  modification time, size, SHA-256 of the content last written or read,
  and `uid`.
- **One three-way comparison** does all the work. A sync renders the
  database as files and compares, node by node (by `uid`; by path for
  `otter.yml` and environments), the base, the disk and that rendering:
  changed in the database only, it is written (atomically: a temporary
  file, then a rename); changed on disk, it is applied, and the disk wins
  a conflict. A sync runs shortly after each command (changes of a
  moment grouped), when the folder changes, and at start. This replaces
  the `sync_pending` table first planned: a change saved but not yet
  written when Otter stopped is found by the same comparison at start
  (changed in the database only), and so is what changed on disk while
  Otter was closed.
- **Reads**:
  - at start, a walk reads modification time and size only; only files
    where one changed are read and hashed;
  - while running, directories are watched (fsnotify); events are
    debounced about 300 ms and applied as one batch in one transaction,
    folders first, then requests, matched by `uid`;
  - an event whose hash is the one Otter just wrote is ignored (no echo);
  - changes are applied without asking, and summed up in a notice;
  - unreadable files (conflict markers, invalid YAML) are skipped and
    reported, never applied partially; the database keeps the last valid
    version.
- **Unsaved drafts** live in the database, so a pull or a branch switch
  never loses them. A tab whose request changed on disk asks "take the
  disk's" or "keep mine"; a tab whose request was deleted becomes a
  request not saved yet, with its changes. The banner goes away if the
  disk comes back to where it was.
- **Linking** an empty folder writes the collection; a folder holding an
  Otter collection replaces the workspace's content (asked first): the
  database's rendering is taken as the base, so the disk wins every
  file. Folders holding other files are refused: the scan reads every
  `.yml` file as a request.

## Consequences

- Secrets never reach the folder: each user types them once.
- Renaming a request renames its file; Git sees a rename.
- Two Otter instances on the same folder work through the files, like two
  people on a repository.
- File names come from names: a request name made only of forbidden
  characters gets a fallback name; the order never depends on names.
- A branch switch touching thousands of files costs one walk of the
  changed files and one transaction.
