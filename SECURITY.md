# Security Policy

## Supported Versions
The project is under active development. All commits to `main` and `dev` branches undergo:
- Static analysis (golangci-lint, staticcheck)
- Dependency vulnerability scanning (govulncheck)
- CodeQL security scanning

## Reporting a Vulnerability

If you discover a security issue, please report it responsibly using this repository’s official GitHub security advisory workflow:

Navigate to: **Security → Report a vulnerability**

GitHub will create a private security report that is visible only to the project maintainers.  
We will review, triage, and respond as quickly as possible.


## Security Principles
pvecli follows these practices:
- Token-based API authentication; no API passwords
- The API token secret is stored in plain text in `~/.devxo/pve.yaml`, written with mode `600` in a `700` directory; pvecli warns when the file is readable by other users
- TLS certificate verification against the system trust store and an optional `ca_cert` file, unless `insecure_skip_verify: true` is set for an environment (pvecli then warns on every run)
- SSH (only `console` and `cluster update`) verifies host keys strictly against `~/.ssh/known_hosts`: unknown and changed keys are refused (the `ssh` that `console` runs always gets `StrictHostKeyChecking=yes`, which overrides that one setting; which known_hosts files and trust sources ssh consults — `UserKnownHostsFile`, `VerifyHostKeyDNS`, `KnownHostsCommand` — still follow the user's ssh config); trust on first use is an explicit opt-in (`ssh_host_key_policy: accept-new` or `--accept-new-host-keys`) and never accepts a changed key
- Commands that delete or overwrite something ask for confirmation; without a terminal or in json/yaml mode they need `--yes`
- `--debug` output goes to stderr and redacts password, secret, token and key values
- Requests that change something are never retried automatically; a timed-out read is retried once
- API responses are limited to 64 MiB
- `agent exec` runs commands inside a VM through the QEMU guest agent when the guest allows it; it passes an argument list, not a shell line
- Minimal, vetted dependencies; GitHub Actions are pinned by commit SHA and the Docker images by digest

The latest audit and its open items are in [docs/audit.md](docs/audit.md).
