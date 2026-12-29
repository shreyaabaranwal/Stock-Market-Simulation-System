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
