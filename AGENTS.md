# Coding guidelines

- Program to interfaces: separate contracts from implementations and depend on abstractions at component boundaries. Avoid abstractions without a clear responsibility or need.
- Use clear, specific names for functions, variables, types, and interfaces. Names should express intent and domain without relying on comments to be understood.
- Keep functions small and cohesive, each with a single responsibility. Separate independent steps when doing so improves understanding and testing, without unnecessarily fragmenting the code.
- Prefer self-explanatory code over comments. Write comments only when necessary to explain a decision, constraint, or context that is not evident from the code; do not repeat what the code does.

# Architecture

- Keep composition and process lifecycle in `cmd/peculi`; configuration validation belongs in `internal/config`. Separate domain, use cases and adapters; domain must not depend on HTTP, storage or provider SDKs.
- The server is local-only: bind loopback, enforce the expected Host, validate Origin when present on mutations, require CSRF, and retain body limits, timeouts and graceful shutdown. Route everything through the security stack; safe methods must not change business facts.
- Render with `html/template` and embedded local assets; preserve contextual escaping and buffer before responding. Do not expose secrets or configuration values in errors, logs or pages; provider keys must not be required for manual operation.
- New financial code uses exact decimal arithmetic, not floats; preserve absence separately from zero, civil dates separately from UTC timestamps, and same-day event order. The existing float-based service is legacy, not a model for new work.
- Persist facts and provenance, not just projections. Use versioned migrations, atomic transactions, idempotent imports and auditable corrections; external data failures must not become zero or erase the last dated value. Do not present tracking calculations as tax assessment.
- Follow `docs/prontidao.md` for approved technical and decimal policies and `docs/modelo-e-csv.md` for data/CSV contracts. `docs/validacao` is a separate Go module; root `go test ./...` does not test it.
