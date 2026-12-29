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

## D12. The database proves that the ledger matches the wallet

- Choice: each ledger entry stores the balance after it, a trigger rejects a gap, and a deferred trigger compares the wallet with the last entry at commit. Entries must match their trade, and each trade must be fully booked and counted in its order.
- Reason: by induction the entries always sum to the balance, and each check reads one row instead of the whole ledger.
- Alternative: check the sum only in tests, which would not stop a bug in production.

## D13. A buy or sell writes two ledger entries

- Choice: one entry for the traded value and one for the fee, both linked to the trade. A fee that rounds to zero writes no entry.
- Reason: users can see what they paid in fees, and a unique key stops the same trade from being booked twice.
- Alternative: one net entry, which hides the fee.

## D14. Market orders are `DAY` orders with a protection price

- Choice: a market order reserves cash at a protection price a little above the market. Any part that does not fill at once keeps filling on later ticks up to that price, until the market closes.
- Reason: liquidity per tick is limited, so a large order needs more than one tick, and it must never spend more than it reserved.
- Alternative: fill everything at once, which ignores limited liquidity.

## D15. Shares are whole numbers and enumerations are checked text

- Choice: `bigint` quantities and `CHECK (... IN ...)` instead of Postgres enum types.
- Reason: whole shares keep every trade value exact to the paisa, and a check is easier to change in a migration.
- Alternative: fractional shares and enum types.

## D16. Two packages were added to the layout

- Choice: `internal/server` builds the router and `internal/ratelimit` holds the limiters.
- Reason: integration tests need the same router as `cmd/api`, and a `main` package cannot be imported.
- Alternative: keep the router in `cmd/api`, which leaves the integration tests with a copy.

## D17. Auth rate limiting falls back to memory

- Choice: when Redis fails, each API process limits by itself and tries Redis again after five seconds.
- Reason: the limit must never switch off. Limits are per process during an outage, so they are looser with several copies.
- Alternative: refuse every login while Redis is down.

## D18. Refresh token reuse has no grace period

- Choice: a second use of a token always revokes the whole family, even when two requests arrive together.
- Reason: the spec asks for it, and a grace period also helps a thief.
- Alternative: accept a repeat within a few seconds, which is kinder when a response is lost.

## D19. Every market endpoint needs a login

- Choice: only health checks and auth routes are public.
- Reason: the spec limits requests by user everywhere except the auth routes, which needs a user.
- Alternative: public market data limited by address.

## D20. Each simulation step has its own random generator

- Choice: seed the generator with the market seed and the step number.
- Reason: a restart needs only the saved state and step, and gives exactly the prices that an uninterrupted run would give.
- Alternative: save the internal state of one long-lived generator.

## D21. A tick is 15 simulated seconds

- Choice: four ticks for each simulated minute, 1,500 for each session. The first is at 09:15:00 and the last at 15:29:45.
- Reason: a minute candle needs several prices to have a body and wicks.
- Alternative: one tick per minute, which gives flat minute candles.

## D22. Prices do not gap overnight

- Choice: each session continues from the last price of the session before.
- Reason: closed periods are skipped, so nothing happens in them.
- Alternative: a random opening gap, which is more realistic but looks like a fault in a short simulation.

## D23. News is part of each stock's configured volatility

- Choice: the variance that news adds is taken out of the random part of the price.
- Reason: a stock then moves as much as its configured volatility says. Tests check this over 3,000 sessions.
- Alternative: add news on top, which makes every stock wilder than configured.

## D24. The history is generated by the live price model

- Choice: `cmd/migrate` runs the same model over 252 past sessions, the last five tick by tick, and stores the state it ends in.
- Reason: daily and minute candles agree by construction, and the live market continues from the last seeded price.
- Alternative: ship fixed data files, which would be large and would need joining to the live prices.

## D25. The worker writes ticks on the connection that holds its lock

- Choice: one Postgres connection holds the advisory lock and saves every tick. Each tick also checks that the clock has not moved since it was read.
- Reason: if the connection is lost, the lock and the right to write are lost together.
- Alternative: hold the lock on one connection and write on others, which allows two workers for a moment.

## D26. Minute candles are kept for 45 days

- Choice: the worker deletes older minute candles at the start of each session. Daily candles are kept for good.
- Reason: a session lasts about 26 real minutes, so minute candles would grow without limit.
- Alternative: keep everything.

## D27. The worker announces when its next tick is due

- Choice: each tick stores the time of the next one. A feed is stale when that time passed more than ten seconds ago.
- Reason: the pace is configurable and the closed period is longer than a tick, so no fixed age fits both.
- Alternative: a fixed limit on the age of the last tick.

## D28. Order book depth is computed, not stored

- Choice: ten levels a side are derived from the last tick's liquidity with a seeded generator.
- Reason: every API copy shows the same book for the same tick without storing hundreds of rows a second.
- Alternative: store the depth on each tick.

## D29. Indices are built from the listed stocks

- Choice: the MarketLab Index weighs all stocks by market value. Sectors with three or more stocks also get an index. Each starts near 10,000 at the start of the history.
- Reason: real index names and values would suggest real data.
- Alternative: imitate NIFTY and SENSEX.

## D30. The fee is 0.1% of the traded value

- Choice: one flat rate for buys and sells, rounded down to the paisa.
- Reason: it is easy to check by hand and close to the total cost of a real delivery trade.
- Alternative: model brokerage, taxes and exchange charges separately.

## D31. Slippage and protection limits

- Choice: slippage is 0.02% plus a tenth of the order's share of average daily volume, at most 1.5%. A market order never trades more than 3% from the price when it was placed.
- Reason: small orders pay almost nothing, large ones visibly move the price against the trader, and the reservation always covers the fill.
- Alternative: walk the simulated order book level by level.

## D32. A rejected order is stored and returned as an error

- Choice: `POST /orders` answers 422 with a code such as `INSUFFICIENT_FUNDS` and the ID of the stored order.
- Reason: the spec asks both for a stored `REJECTED` status and for stable error codes. A retry gets the same answer.
- Alternative: answer 201 with status `REJECTED`, which clients can mistake for success.

## D33. `POST /orders/estimate` was added

- Choice: an endpoint that prices an order with the same code that places it.
- Reason: section 9 needs estimated cost and fees from the server, and section 7 has no endpoint for them.
- Alternative: calculate in the browser, which section 4 forbids.

## D34. The quote row is locked last

- Choice: a fill locks the wallet, the order, the holding and then the quote that holds the remaining liquidity.
- Reason: liquidity is shared between users, so it needs a lock. The worker's tick locks only quotes, so no cycle can form.
- Alternative: let only the worker fill orders, which delays every market order by a tick.
