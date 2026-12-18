# pvecli — notes for Claude

Go CLI (cobra) for the Proxmox VE REST API. Module `pvecli`, Go version from `go.mod`.
User docs: README.md and the GitHub wiki. Audit and open items: docs/audit.md.

## Layout

- `main.go` → `cmd.Execute()`. `cmd/root.go` registers every command package via `Init(root)`
  and prints errors: `FriendlyError` without the `Error:` prefix, other errors via
  `output.PrintError`, then exits 1. Commands set `SilenceUsage`/`SilenceErrors` and
  **return** errors — never print an error and `return nil` (exit code would be 0).
- `config/` — `~/.devxo/pve.yaml`, multiple environments, `--env`, `--output`.
- `internal/pve/` — API client. `doRequest`/`doRequestWithData` (typed results) and
  `Get`/`Write` (generic `interface{}` data, `httpapi.go`). Escape path segments with
  `seg()` and build queries with `url.Values`.
- `internal/ssh/` — SSH client for `cluster update`; `cmd/instance/console.go` shells out to `ssh`.
- `internal/output/` — `Print`, `PrintSuccess`, `PrintError`, `Progressf`, `ExitError`
  (exit with a given status without printing, e.g. `agent exec`).
- `internal/prompt/` — `AddYesFlag`/`ConfirmCmd`: confirmation for commands that delete,
  interrupt or change infrastructure; the question gets an `[env <name> @ <host>]`
  prefix; refuses without a TTY or in json/yaml mode unless `--yes`. Ask before the
  first write request. `cmd/confirm_test.go` and `TestClusterWriteCommandsRefuseWithoutYes`
  list them; a new such command goes into both.
- `cmd/root.go` `rejectStrayArgs`: a command whose `Use` has no argument placeholder
  refuses positional arguments; write `Use: "name <arg>"` when a command takes one.

## Rules

- Output: stdout carries only the result. In json/yaml mode progress text must go through
  `output.Progressf` (stderr), never `fmt.Print*` to stdout.
- Locate guests with `FindNodeByVMID`/`FindVM`; they list IDs per node and do not read
  each guest's config. A missing guest matches `errors.Is(err, pve.ErrNotFound)`;
  any other error means the lookup failed — do not treat it as "not found".
- Never retry a request that changes state. Only reads may be repeated: a timed-out GET
  is sent once more (`doRequest`) and task polling tolerates transient errors (`WaitForTask`).
- Write calls that return a UPID are asynchronous: wait with `WaitForTask`/`WaitIfTask`
  (power actions: `FinishPowerAction` + `addWaitFlags`, giving `--no-wait`/`--timeout`),
  otherwise a failed task is reported as success.
- Commands that act on one node use `client.RequireNode(flag)` (error when the cluster has
  more than one node and no `--node`), not the first online node.
- Secrets: debug output goes to `debugWriter` (stderr) and form values pass through
  `RedactForm`. Do not put secrets in error messages. Prefer stdin over flags for new
  secret inputs (see `guest restore --password-stdin`).
- TLS: never add new `InsecureSkipVerify` paths; it is only set from `insecure_skip_verify`.
- SSH: never use `ssh.InsecureIgnoreHostKey`, `StrictHostKeyChecking=no` or
  `UserKnownHostsFile=/dev/null`. Host keys are strict by default: the known_hosts
  callback in `internal/ssh` refuses unknown and changed keys (`HostKeyError`), and
  every `ssh` the CLI runs gets `-o StrictHostKeyChecking=yes` (`hostKeyOptions`).
  Trust on first use only through `ssh_host_key_policy: accept-new` /
  `--accept-new-host-keys` (`ClusterConfig.AcceptNewHostKeys`), and a changed key is
  refused even then. Put `--` before the destination. Never dial an empty host
  (it means localhost).
- Values from the API or from guests (IPs, names) are untrusted when used as SSH
  targets or in remote commands: validate (`net.ParseIP`, digits-only VMID).
- Config writes go through `config.SaveConfig` (temp file + rename, mode 600, dir 700).
- Changing defaults, adding confirmations or changing what runs on nodes is a public
  behaviour change: propose it first (record it in docs/audit.md).
- All documentation is written in English: README, SECURITY.md, docs/*, the wiki,
  code comments and help text. The conversation with the user may be in another language.

## Checks

Run tests with a throw-away HOME so they cannot read a real `~/.devxo/pve.yaml` or `~/.ssh`:

```bash
export GOPATH=$(go env GOPATH) GOMODCACHE=$(go env GOMODCACHE) GOCACHE=$(go env GOCACHE)
HOME=$(mktemp -d) go test ./...
HOME=$(mktemp -d) go test -race ./...
go build ./... && go vet ./... && gofmt -l .     # gofmt must print nothing
golangci-lint run                               # v2.x, CI pins v2.12.2
govulncheck ./...
```

Tests use `httptest` and an in-process SSH server only. Command-level tests in package
`cmd` run against the mock in `cmd/isolation_test.go` (`TestMain` sets a temporary HOME
whose config names only the local server; `run()` returns the write requests sent). Never run commands or
`scripts/smoke_test.py` against a real cluster from an automated session; the smoke
test talks to the configured cluster.
