# 5. Import, export and OpenAPI resync

- Status: accepted
- Date: 2026-12-01

## Context

The spec (section 12) asks for imports from several tools with an analysis
before anything is written, exports to several formats, and a resync of
OpenAPI imports that never overwrites what the user edited.

## Decision

- **One model, many formats**: every format converts to and from
  `store.Collection` (a folder tree with requests, and environments). The
  format packages (`importexport/native`, `openapi`, `postman`, `curl`) are
  pure: bytes in, collection and warnings out. Only `store` writes, in one
  transaction with prepared statements (`ImportCollection`).
- **Analyse, then import**: `AnalyzeImport` parses the source and keeps the
  result in memory under a token; `RunImport(token, destination)` writes it.
  Nothing is written before. One analysis is kept at a time.
- **Where an import goes**: in a new workspace, a collection whose root holds
  only folders puts them at the workspace root (a workspace export comes back
  as it was); anything else becomes one folder. Environments are added,
  renamed `name (2)` on a clash. Secret values are encrypted on the way in;
  without a keyring they are left empty and counted.
- **Losses are warnings with codes** (`SCRIPT_NOT_CONVERTED`,
  `OPTIONAL_QUERY_SKIPPED`…), counted and translated like the preview's.
- **Resync tracks requests, not the document**: `import_item` keeps, for each
  request an OpenAPI import created, its operation key (`GET /pets/{id}`) and
  the hash of the request as imported (`store.RequestHash`). On a resync:
  a key not known is added (its tag folder created if needed); a request
  whose current hash differs from the stored one was edited here and is only
  reported; otherwise a changed operation replaces it; keys gone from the
  document are listed, never deleted. A request deleted here keeps its row
  (`request_id` NULL) so a resync does not bring it back.
- **OpenAPI export is OpenAPI 3.1**: folder paths become tags, `{{var}}` in a
  path become path parameters, the variable a URL starts with
  (`{{baseUrl}}`) becomes the servers taken from the environments, an
  `Authorization: Bearer|Basic` header becomes a security scheme. Requests
  with the same method and path are merged.
- **Postman export writes inherited headers on each request**: Postman has
  no folder headers.
- **Bruno waits for sample files** (spec): neither read nor written yet.

## Consequences

- A new format is a package converting to `store.Collection`, plus a case in
  the desktop `readSource` and the export switch.
- The resync compares hashes of normalized requests: a change in how a
  request is normalized (`checkRequest`) shows every request as edited once.
