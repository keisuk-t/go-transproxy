# Technical debt registry

This file tracks known technical debt in go-transproxy. Every `TODO`, `FIXME`,
`XXX`, or `HACK` comment in the code must link to a tracked item, either an
entry here or a GitHub issue:

```go
// TODO(TD-1): short description
// FIXME(#42): short description
```

`scripts/check-tech-debt.sh` enforces this in CI (`.github/workflows/tech-debt.yml`).
The check fails when:

- a marker has no `(TD-N)` or `(#N)` reference,
- a marker references a `TD-N` that is not listed here,
- a marker references an item listed under **Resolved**, or
- an open item below no longer has any marker in the code.

To add debt, add a `### TD-N` entry under **Open** with the next free number and
reference it from the code. When the work is done, remove the markers and move
the entry under **Resolved**. Do not reuse numbers.

Run the check locally with:

```sh
scripts/check-tech-debt.sh
```

## Open

### TD-1: Resolve domain names before applying NO_PROXY rules

`useProxy` in `common.go` compares the target string directly against the
`no_proxy` domain suffixes and IP list. When the target is an IP address, a
`no_proxy` domain entry never matches it, and when the target is a host name, a
`no_proxy` IP entry never matches it. Resolving the target (forward or reverse
as appropriate) would make NO_PROXY matching consistent.

### TD-2: Support HTTP requests without a Host header

The transparent HTTP proxy (`http.go`) rejects requests with an empty `Host`
header, such as HTTP/1.0 clients, with a plain-text error. The original
destination is available from the intercepted connection
(`TCPConn.OrigAddr`, from `SO_ORIGINAL_DST`) and could be used as the request
host instead.

### TD-3: Apply NO_PROXY by domain for HTTPS connections without SNI

When a TLS client sends no SNI, the HTTPS proxy (`https.go`) falls back to the
original destination `IP:port`. NO_PROXY is then checked against the IP only,
so domain-based `no_proxy` entries are ignored for these connections. Mapping
the IP back to a domain (for example from recent DNS proxy answers) would fix
this. Related to TD-1.

### TD-4: Apply NO_PROXY by domain for the TCP proxy

The TCP proxy (`tcp.go`) only knows the original destination `IP:port`, so
NO_PROXY is checked against the IP and domain-based `no_proxy` entries never
match. Same root cause as TD-3. Related to TD-1.

## Resolved

None yet.
