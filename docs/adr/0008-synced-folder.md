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
- **SQLite stays the source of truth of the app** (tree, search, history,
  runtime variables). The folder mirrors the collection: folders,
  requests, folder and request variables and headers, environments
  without secret values.
- **Native format, lossless**: one YAML file per request, a `folder.yml`
  per folder (its variables, headers and the order of its children), an
  `otter.yml` at the root, `environments/*.yml`. Keys in a fixed order,
  defaults left out, one line per header or variable: small diffs, easy
  merges. Bruno's format was not reused: it cannot hold Otter's ignored
  headers, folder headers or disabled parameters.
- **Writes** follow each command, for the files it touches only, written
  atomically (temporary file, then rename).
- **Reads**: the folder is watched; external changes are applied to the
  database as commands would, then the usual events refresh the UI. A
  request changed on disk while it has unsaved edits asks which to keep.
  Unreadable files (conflict markers, invalid YAML) are skipped and
  reported, never applied partially.

## Consequences

- Secrets never reach the folder: each user types them once.
- Renaming a request renames its file; Git sees a rename.
- Two Otter instances on the same folder work through the files, like two
  people on a repository.
- File names come from names: a request name made only of forbidden
  characters gets a fallback name; the order never depends on names.
