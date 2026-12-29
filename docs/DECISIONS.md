# Decisions

## D1. The build spec is stored as `SPEC.md`

- Choice: keep the spec in the repository root as `SPEC.md`.
- Reason: it is the source of truth, but it was missing from the clone and had no stated file name.
- Alternative: put it in `docs/`, which contradicts the spec's own statement that it lives in the root.

## D2. The first commit goes to `main`, the rest of M0 to a branch

- Choice: commit `SPEC.md` and `.gitignore` on `main`, then branch to `feat/m00-foundation`.
- Reason: the repository had no commits, so a branch had no base to be compared with or merged into.
- Alternative: put all of M0 on `main`, which breaks the rule of one branch per milestone.

## D3. Postgres uses host port 5433

- Choice: default `POSTGRES_PORT` to 5433.
- Reason: another Postgres container already uses 5432 on the development machine.
- Alternative: use 5432 and stop the other container, which would disturb unrelated work.

## D4. Secrets are blank in `.env.example`

- Choice: leave secrets blank and generate them with `make env`.
- Reason: a sample secret in a public file tends to reach real deployments.
- Alternative: ship a development default, which is simpler but unsafe.

## D5. The Makefile lists only commands that work

- Choice: add build, test, lint and run targets with the milestone that brings their code.
- Reason: the spec forbids placeholders.
- Alternative: define every target now and let most of them fail.

## D6. Goose runs the migrations as a library

- Choice: embed the SQL files in `cmd/migrate` and apply them with goose under a Postgres advisory lock.
- Reason: it runs each migration in a transaction and is safe when two copies start together.
- Alternative: write a runner, which means maintaining and testing that logic here.

## D7. The first migration adds only the append-only guard

- Choice: create the `reject_change()` trigger function, which M2 attaches to the ledger.
- Reason: M1 needs a real migration to prove the runner, and the tables belong to M2.
- Alternative: a throwaway table, which would stay in the history for ever.

## D8. `/readyz` stays healthy without Redis

- Choice: report `degraded` with status 200 when only Redis is down.
- Reason: Postgres is the source of truth, and losing Redis must not stop the service.
- Alternative: return 503, which would take every API copy offline during a Redis outage.

## D9. Health checks sit outside `/api/v1`

- Choice: serve `/healthz` and `/readyz` at the root.
- Reason: they serve infrastructure and should not change with the API version.
- Alternative: place them under the base path.

## D10. Pinned versions

- Choice: Go 1.27.5, Redis 8.12.2 and golangci-lint 2.16.0, the latest stable releases on 30 December 2026, and Postgres 18.7.
- Reason: section 2 of the spec asks for the latest stable versions, pinned; the owner chose Postgres 18 because it has had more patch releases than the new 19 series.
- Alternative: Postgres 19.0, the newest release, which cannot share a data volume with 18.7.

## D11. Integration tests fail when Postgres is missing

- Choice: `go test ./...` fails with instructions instead of skipping.
- Reason: a skipped test looks like a pass.
- Alternative: skip them or hide them behind a build tag.
