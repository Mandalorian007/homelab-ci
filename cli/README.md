# hl: the homelab-ci CLI and device agent

One Go binary. `hl status`, `hl logs -f`, `hl redeploy` and the rest are for you; `hl agent enroll` and `hl agent run` turn a machine into a deploy target. Every command takes `--json` (JSON on stdout, `{"error":{"code","message"}}` on stderr, exit 1).

## Build and test (Docker only, no local Go)

Run from the repo root:

```sh
docker run --rm -v "$PWD":/src -v hlci-gomod:/go/pkg/mod -w /src/cli golang:1.25 \
  sh -c 'go generate ./... && go mod tidy && go vet ./... && go test -race -count=1 ./... && go build ./cmd/hl'
```

`go generate` must leave `internal/api/gen` unchanged; if it doesn't, the spec moved and the regenerated client should be committed.

Cross-compile for an Apple silicon Mac:

```sh
docker run --rm -v "$PWD":/src -v hlci-gomod:/go/pkg/mod -w /src/cli -e GOOS=darwin -e GOARCH=arm64 \
  golang:1.25 go build -ldflags "-X github.com/Mandalorian007/homelab-ci/cli/internal/cli.Version=v0.1.0" -o hl-darwin-arm64 ./cmd/hl
```

## Regenerating the API client

The client is generated from the control plane's `openapi/openapi.json` (OpenAPI 3.1) with oapi-codegen v2.8.2, pinned as a `tool` in `go.mod`:

```sh
docker run --rm -v "$PWD":/src -v hlci-gomod:/go/pkg/mod -w /src/cli golang:1.25 go generate ./internal/api
```

This writes `internal/api/gen/client.gen.go` (config in `oapi-codegen.yaml`), which is committed. `internal/api` aliases the generated models and implements `api.API` on the generated request builders, adding auth, the expected status codes and the `{"error":{"code","message"}}` envelope. `internal/api/contract_test.go` fails if an operation hl calls changes method, path, success status or query parameters. After the spec changes, regenerate, fix what no longer compiles, and run the tests.

`github.com/oapi-codegen/runtime` is pinned to v1.8.0: later versions need Go 1.26.

## Layout

| Path | What |
| --- | --- |
| `cmd/hl` | entry point |
| `internal/cli` | cobra commands |
| `internal/api` | control-plane client (`api.API`) over the generated `internal/api/gen` |
| `internal/auth` | Better Auth device flow for `hl login` |
| `internal/config` | `~/.config/homelab-ci/config.json` (honours `XDG_CONFIG_HOME`, mode 0600) |
| `internal/mask` | secret masker for job logs |
| `internal/infisical` | Universal Auth and secret fetch over HTTP |
| `internal/agent` | claim loop, heartbeats, log upload, step reporting |
| `internal/agent/templates/docker` | clone, build, env, up, health, rollback |
| `internal/agent/templates/native` | allowlist check, clone, env, deploy script, health, rollback, prune |
| `internal/agent/templates/compose` | allowlist check, clone, env files, mount check, compose up, health, rollback, prune |
| `internal/agent/templates/internal/tmpl` | helpers shared by the templates (git fetch, masked command runs, allowlist, health, prune) |

Agent state (release dirs, `.env` files, rollback state) lives in `$XDG_DATA_HOME/homelab-ci` (default `~/.local/share/homelab-ci`).
