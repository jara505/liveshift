# Tests

Structure:

- `unit/`: fast tests without external dependencies (no database).
- `integration/`: tests that need a running Postgres. They are skipped when
  `DATABASE_URL` is not set.
- `e2e/`: full command flows (`cmd/api`, `cmd/worker`, `cmd/seed`).
- `fixtures/`: shared SQL and seed data used by multiple test suites.

Conventions:
- New tests for a phase go into the matching subfolder.
- Unit tests import `github.com/example/liveshift/internal/...` and exercise
  pure logic only.
- Keep DB-dependent logic out of `unit/`.
