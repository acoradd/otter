# 9. Request kinds: GraphQL, WebSocket, SSE, gRPC

- Status: accepted
- Date: 2026-12-09

## Context

Version 1 sends HTTP requests only. Version 1.1 adds GraphQL, WebSocket,
Server-Sent Events and gRPC, which must keep what makes Otter: inherited
variables and headers, the preview before sending, search, the synced
folder.

## Decision

- A request has a **kind**: `http`, `graphql`, `websocket`, `sse`, `grpc`
  (`request.kind`, `http` by default). Each kind keeps the common parts
  (URL, headers, variables, scripts where they apply) and adds its own
  columns.
- **One resolution for all**: every kind is resolved by `resolve` into a
  preview (URL, headers, body or message), so inheritance, warnings and
  the preview work the same.
- **GraphQL is HTTP, so it is a body type**, not a kind: an HTTP request
  whose body is GraphQL (`body_type = 'graphql'`, the query in `body`, its
  variables in `graphql_variables`). `resolve` builds the JSON sent
  (`{"query", "variables"}`), so the preview, history, scripts, bursts
  and generated code need nothing new. Its schema, fetched by
  introspection, is a local cache per request (`graphql_schema`). The
  kinds below are for what is not a request and a response.
- **Streams** (WebSocket, SSE, gRPC streaming) are connections owned by a
  Go service: commands open, send and close; each message or event is
  emitted to the frontend as it comes (`stream.message`), with a stable
  connection ID. They are not kept in the history in 1.1.
- **gRPC** uses `google.golang.org/grpc`, server reflection, and
  `.proto` files compiled in Go by `github.com/bufbuild/protocompile` (no
  `protoc`, no CGO). Messages are edited as JSON.

## Consequences

- The tree, search and imports learn the kinds; exports to formats that
  lack one (OpenAPI for WebSocket, for instance) skip it with a warning.
- The binary grows with the gRPC libraries.
