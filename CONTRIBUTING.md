# Contributing to go-transproxy

## Development setup

```sh
go build ./...
./build.sh            # builds bin/transproxy
```

## Linting

Naming conventions are enforced with [golangci-lint](https://golangci-lint.run/) (v2)
using the configuration in [`.golangci.yml`](.golangci.yml). Run it before sending a
pull request:

```sh
golangci-lint run ./...
golangci-lint fmt --diff   # gofmt check
```

The same checks run in CI on every push and pull request
(`.github/workflows/lint.yml`).

## Naming conventions

This project follows standard Go naming conventions
([Effective Go](https://go.dev/doc/effective_go#names),
[Go Code Review Comments](https://go.dev/wiki/CodeReviewComments)).
The linter rule that enforces each convention is noted in brackets.

### Packages and files

- Package names are short, lower case, single words without underscores or
  mixed caps: `transproxy`, not `trans_proxy` or `transProxy`.
- File names are lower case and named after the protocol or concern they
  implement: `dns.go`, `http.go`, `https.go`, `tcp.go`, `iptables.go`.
- Import aliases are lower case letters and digits only, e.g.
  `secop "github.com/fardog/secureoperator"` [revive `import-alias-naming`].

### Identifiers

- Use `MixedCaps` / `mixedCaps`, never underscores, for functions, methods,
  variables, constants, types and struct fields
  [revive `var-naming`, staticcheck `ST1003`].
- Exported identifiers start with an upper-case letter, unexported ones with a
  lower-case letter [revive `unexported-naming`].
- Initialisms and acronyms keep a consistent case for the whole word. This
  codebase uses many of them, so pay attention:

  | Do                              | Don't                           |
  | ------------------------------- | ------------------------------- |
  | `HTTPProxy`, `handleHTTP`       | `HttpProxy`, `handleHttp`       |
  | `HTTPSProxyConfig`              | `HttpsProxyConfig`              |
  | `DNSProxy`, `dnsTCPRule`        | `DnsProxy`, `dnsTcpRule`        |
  | `TCPConn`, `IPTables`           | `TcpConn`, `IpTables`           |
  | `ProxyHTTPTotal`, `NoProxyIPs`  | `ProxyHttpTotal`, `NoproxyIps`  |
  | `requestURL`, `userID`          | `requestUrl`, `userId`          |

- Do not shadow Go's predeclared identifiers (`len`, `new`, `string`,
  `error`, `close`, ...) [predeclared, revive `redefines-builtin-id`].
- Constructors are named `NewXxx` and return `*Xxx` (`NewHTTPProxy`,
  `NewDNSProxy`, `NewIPTables`).
- Each proxy type `XxxProxy` takes its settings in a matching `XxxProxyConfig`
  struct (`HTTPProxy` / `HTTPProxyConfig`).

### Receivers

- Receiver names are one or two letters derived from the type, never `this`
  or `self` [revive `receiver-naming`].
- Every method of a type uses the same receiver name
  [revive `receiver-naming`, staticcheck `ST1016`]. Proxy types use `s`
  (server), `IPTables` uses `t`, `Exporter` uses `e`.

### Errors

- Error variables are named `err` / `errXxx` for unexported and `ErrXxx` for
  exported sentinel errors [revive `error-naming`, errname].
- Custom error types end in `Error`, e.g. `ruleExistsError`
  [errname].

### Prometheus metrics

- Metric names are `snake_case`, prefixed with `transproxy_`, and counters end
  in `_total` (`transproxy_proxy_http_total`). The Go field that holds the
  metric uses the MixedCaps form of the same name (`ProxyHTTPTotal`).
