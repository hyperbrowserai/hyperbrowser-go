# Go SDK guide for agents

A hand-written client for the Hyperbrowser API. The Node and Python SDKs do the
same in their languages, so add a new API field to all three.

## Commands

```bash
go test ./...              # unit and contract tests; needs no API key
go vet ./...
golangci-lint run
(cd examples && go vet ./...)
(cd integration && go test -tags integration ./...)  # live API; needs HYPERBROWSER_API_KEY
```

`examples` and `integration` are modules of their own, so that their
dependencies stay out of the SDK's `go.mod`.

## Layout

- The root package holds the client, with one file per resource.
- `option` holds the client options.
- `sandbox/terminal` and `sandbox/filewatch` are the only packages that may use
  a dependency, the WebSocket library.
- `internal/transport` sends requests, retries GETs and decodes errors.
- `internal/contract` checks the code against `openapi.json`, a copy of the file
  in hyperbrowserai/docs. `allowlist.txt` names each deliberate difference and
  the reason for it.
- `testdata` holds requests recorded from the Node SDK. `wire_test.go` checks
  that this SDK sends the same.

## Rules

- `context.Context` comes first. Ending it must stop the request and any polling.
- Params are structs named `<Service><Method>Params`. An optional field uses
  `omitzero`, and is a pointer only if its zero value means something.
- JSON names are the API's own. Enumerations are typed string constants. Model names, countries
  and states are plain strings, because those lists change.
- A response embeds `response`, so that `RawJSON` works.
- Only GET requests are retried.
- Each new method needs a row in `endpoints_test.go`. `TestEveryMethodIsTested`
  fails without one.
- To update the API specification, copy `openapi.json` from hyperbrowserai/docs
  over `internal/contract/openapi.json` and run the tests. When the specification
  and the server differ, follow the server and say so in `allowlist.txt`.
- Keep the module on `go 1.24`. Newer versions of the WebSocket library need a
  newer Go.

## Release

1. In a pull request, set `internal/version` and add the version to
   `CHANGELOG.md`.
2. After the merge, run the Release workflow on main. It runs all checks and the
   live tests, and only then creates the tag and the GitHub release. Never push a
   version tag by hand: Go keeps a published version for good.
