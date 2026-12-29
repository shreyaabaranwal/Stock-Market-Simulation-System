# Progress

Next milestone: **M1**

| # | Milestone | Status | Proof |
|---|---|---|---|
| M0 | Repository audit and structure | Done | `make check` |
| M1 | Config, logging, database pool, migration runner, health checks, Compose | Not started | |
| M2 | Schema, constraints, ledger trigger | Not started | |
| M3 | Auth, profile, wallet creation, rate limiting | Not started | |
| M4 | Price model, session clock, candle aggregator | Not started | |
| M5 | Seed data, worker, persistence, restart recovery | Not started | |
| M6 | Market and stock endpoints | Not started | |
| M7 | Accounting, market orders, idempotency | Not started | |
| M8 | Limit orders, partial fills, cancel, expiry, order book | Not started | |
| M9 | Portfolio, snapshots, watchlists, analytics | Not started | |
| M10 | Redis events and WebSocket | Not started | |
| M11 | GitHub Actions | Not started | |
| M12 | Frontend foundation | Not started | |
| M13 | Market explorer, stock details, live charts | Not started | |
| M14 | Order ticket, orders page, portfolio | Not started | |
| M15 | Dashboard, watchlists, analytics | Not started | |
| M16 | Learn section | Not started | |
| M17 | Full Compose, end-to-end test, final README | Not started | |

## M0

Audit: the clone and its remote had no commits and no files, so there was no existing work to preserve.

Decisions: D1 to D5 in [DECISIONS.md](DECISIONS.md).

## Known gaps

- There is no `go.mod` or `package.json`. M1 and M12 add them with the first code.
- The development machine has Go 1.26.0, while 1.26.12 and 1.27.5 are available. Choose the version to pin in M1.
- The development machine has Node 20, which is past end of life. Move to a supported LTS release before M12.
- M17 requires `docker compose up --build` to work from a fresh clone, but section 8 requires a missing secret to stop startup. M17 must settle how secrets are generated on first run.
