# Progress

Next milestone: **M8**

| # | Milestone | Status | Proof |
|---|---|---|---|
| M0 | Repository audit and structure | Done | `make check` |
| M1 | Config, logging, database pool, migration runner, health checks, Compose | Done | `make up && make lint test build` |
| M2 | Schema, constraints, ledger trigger | Done | `make up && make verify` |
| M3 | Auth, profile, wallet creation, rate limiting | Done | `make up && make verify` |
| M4 | Price model, session clock, candle aggregator | Done | `cd backend && go test -race -count=1 ./internal/simulation` |
| M5 | Seed data, worker, persistence, restart recovery | Done | `cd backend && ../scripts/with-env.sh go test -race -count=1 -run "Seeded\|Restarted\|Sessions\|Worker\|Stale" ./tests` |
| M6 | Market and stock endpoints | Done | `cd backend && ../scripts/with-env.sh go test -race -count=1 -run "Timeframe\|Stock\|Market" ./tests` |
| M7 | Accounting, market orders, idempotency | Done | `cd backend && ../scripts/with-env.sh go test -race -count=1 -run "Random\|Fifty\|Repeated\|Market" ./tests` |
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

## M1

Automated tests cover configuration, secret redaction, error responses, request logs, clean shutdown, and migrations that run repeatedly, concurrently or fail halfway. One test cuts off a real Postgres database and checks that readiness fails and then recovers.

To check the outage by hand, run `make up`, `make migrate` and `make api`, then in a second terminal:

```
docker compose stop postgres
curl -i localhost:8080/readyz
docker compose up --detach --wait postgres
curl -i localhost:8080/readyz
```

The first `curl` returns 503 and the second returns 200, without restarting the API.

Decisions: D6 to D11 in [DECISIONS.md](DECISIONS.md).

## M2

The schema has 15 tables of its own. 52 test cases insert or change a bad row and check which rule refuses it. Another test reverses every migration, confirms that nothing is left, and applies them again.

`make verify` is the gate for every milestone. It runs the format check, lint, vet, race tests, build, structure check, comment check, and the migrations twice on a new database.

Decisions: D12 to D15 in [DECISIONS.md](DECISIONS.md).

## M3

Integration tests use a real Postgres and Redis. They cover registration with a funded wallet, equal answers and similar timing for an unknown email and a wrong password, token rotation, reuse detection, eight refreshes at once, expiry, log out, CORS, cross-site requests, body limits, and rate limiting with Redis up, down and hanging.

Decisions: D16 to D19 in [DECISIONS.md](DECISIONS.md).

## M4

The `simulation` package is pure: time, seed and state are passed in. Tests check that a seed always gives the same market, that saved state continues exactly, and that candles aggregate the same way in one step or several.

Over 3,000 simulated sessions, volatility and volume stay within 10% of their configured values and the covariance between stocks within 20% of what their betas imply. No tick moves a price by more than 1%.

Results repeat exactly on one processor type. Go may round floating-point arithmetic differently on another, such as ARM.

Decisions: D20 to D23 in [DECISIONS.md](DECISIONS.md).

## M5

`make migrate` creates 18 stocks, 252 daily candles for each and five days of minute candles. Tests check that they agree. `make worker` runs the market.

One test interrupts a market four times and compares every stored row with an uninterrupted run. They are identical. The compiled worker was also stopped with SIGTERM and killed with SIGKILL while running, and resumed with no missing minute and no jump.

At the default pace a session takes about 25 real minutes, plus one minute of pre-market and 20 seconds closed. Simulated dates therefore run ahead of real ones.

Decisions: D24 to D26 in [DECISIONS.md](DECISIONS.md).

## M6

A test rebuilds every timeframe from the stored minute and daily candles with separate code, then compares each candle with the API at several limits. Other tests cover search, sorting, paging, rankings, indices, the order book, the tape and news.

The order book shows simulated depth. M8 adds users' resting orders to it.

Decisions: D27 to D29 in [DECISIONS.md](DECISIONS.md).

## M7

Market orders work through the API, and the worker fills what is left of large ones. Fees, slippage and profit are checked against hand-worked figures.

The randomised test runs 24 seeds, 20 fixed and 4 new each time, with 120 operations each: orders, bursts of simultaneous orders, repeated requests, price jumps and closes. After every operation it checks 11 money rules in the database, including the profit identity to the paisa. Its seed is in the test name.

The test was itself tested by planting bugs in a copy of the code.

Decisions: D30 to D34 in [DECISIONS.md](DECISIONS.md).

## Known gaps

- There is no password change, password reset or email verification. The spec does not ask for them.
- The API trusts no proxy headers. Behind a proxy, every client would share one address for rate limiting. M17 must set the trusted proxy.
- Redis has no password and listens only on the local machine. A deployment on a shared network needs one.
- The backend has no Dockerfile, so Compose runs only Postgres and Redis. M17 needs one for each backend program as well as the frontend.
- The development machine has Node 20, which is past end of life. Move to a supported LTS release before M12.
- M17 requires `docker compose up --build` to work from a fresh clone, but section 8 requires a missing secret to stop startup. M17 must settle how secrets are generated on first run.
