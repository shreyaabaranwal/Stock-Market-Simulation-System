# MarketLab build spec

You are the lead engineer on MarketLab, a stock market simulator that uses only virtual money. This file is the source of truth for the project. It lives in the root of an already cloned Git repository.

Tagline: Learn. Trade. Analyse. Master the Markets.

## 1. How to work

The owner builds this gradually and pushes each piece herself. Follow this loop exactly.

1. Read this file and `docs/PROGRESS.md`. If `docs/PROGRESS.md` does not exist, start at milestone M0.
2. Run `git status` and `git log --oneline -10`, and look at the existing files. Never overwrite work you did not create. If the working tree has uncommitted changes that you did not make, stop and ask.
3. Work on **one milestone only**: the first unfinished one, or the one the owner names.
4. Before coding, state in at most 10 lines what you will build, which files you will touch, and how you will prove that it works. Then start without waiting for approval.
5. Build it. Run formatting, linting, tests and the build. Fix what fails.
6. Update `docs/PROGRESS.md`: milestone status, decisions made, known gaps, and the exact command that proves it works.
7. Stop and report in this format:
   - **Built:** what now works, in 3 to 5 lines
   - **Proof:** commands you ran and their real results
   - **Not done or not verified:** be specific, or write "nothing"
   - **Try it:** how the owner can see it herself
   - **Commits:** 2 to 5 small commits in order, each with its `git add <paths>` and `git commit -m "..."` commands
   - **Next:** the next milestone in one line

Git rules:

- Never run `git push`, `git commit`, `git reset`, `git rebase` or force anything unless the owner asks in that session. Suggest the commands instead.
- Use one branch per milestone, named `feat/m03-auth`. Use Conventional Commits, such as `feat(auth): rotate refresh tokens`.
- Every suggested commit must compile on its own. Keep tests in the same commit as the code they cover.
- Never stage `.env`, secrets, `node_modules`, build output or database files. Keep `.gitignore` correct from M0.

Honesty rules:

- Never say something works unless you ran it in this session and saw the result.
- If Docker, Postgres, Redis or the network is unavailable, say so and list what stayed unverified. Do not replace a failed check with a mock and call it passed.
- Do not weaken, skip or delete a test to make it pass.
- If a requirement is ambiguous, choose the sensible option, record it in `docs/DECISIONS.md` in 3 lines (choice, reason, alternative), and continue. Ask only when the choice is costly to undo.

## 2. Stack

Look up the latest stable versions when you install, then pin them. Do not rely on versions you remember.

| Layer | Use |
|---|---|
| Backend | Go, Gin, pgx v5 (no ORM), PostgreSQL, Redis, `log/slog`, `shopspring/decimal`, JWT |
| Frontend | React, TypeScript strict mode, Vite, Tailwind CSS, shadcn/ui, Lightweight Charts, TanStack Query, Zustand, React Router |
| Real time | Native WebSocket on both sides. Do not use Socket.IO: its protocol is not plain WebSocket, and Go server support is weak |
| Tests | Go `testing` with the race detector, a real Postgres for integration tests, Vitest, Testing Library, Playwright |
| Infrastructure | Docker Compose, GitHub Actions |

## 3. Architecture

Three Go binaries share one codebase:

- `cmd/migrate` applies migrations and seeds data, then exits. It is safe to run repeatedly.
- `cmd/worker` runs the market engine, limit-order matching, order expiry and portfolio snapshots. Exactly one worker is active, enforced with a Postgres advisory lock.
- `cmd/api` serves REST and WebSocket. It can run as several copies.

The worker publishes events to Redis Pub/Sub after a database commit. Each API process forwards them to its WebSocket clients. Postgres is the only source of truth. Losing Redis must never lose or corrupt money.

```
marketlab/
  backend/
    cmd/{api,worker,migrate}
    internal/{config,database,apperr,httpx,middleware,auth,users,market,simulation,
              matching,orders,portfolio,watchlist,analytics,websocket,events}
    migrations/
    tests/
  frontend/src/{app,components,features,hooks,services,stores,types,utils,styles}
  infrastructure/docker/
  docs/{PROGRESS.md,DECISIONS.md,API.md}
  docker-compose.yml  .env.example  Makefile  README.md
```

Boundaries:

- Handlers parse input, call a service and write the response. They hold no business rules and no SQL.
- `matching`, `simulation` and portfolio accounting are pure packages: no database, network or clock access. Pass time and the random source in.
- Add an interface only where there are two implementations or a test needs one.

## 4. Money rules

These rules outrank every other requirement.

1. Store money and prices as `NUMERIC`, use decimals in Go, and send them as JSON strings. Floats are allowed only inside the price model, and are rounded to the tick size before they leave it.
2. Every change to cash, holdings or orders happens in one database transaction. Lock the user's wallet row first with `SELECT ... FOR UPDATE`, then the order, then the holding. This order is the same everywhere, including the worker.
3. A limit buy reserves its cost plus maximum fees when placed. A limit sell reserves its shares. Cancel, expiry and fills release what is no longer needed.
4. `CHECK` constraints back up the code: `balance >= 0`, `reserved BETWEEN 0 AND balance`, `reserved_quantity BETWEEN 0 AND quantity`, `filled_quantity <= quantity`.
5. Each order has a client order ID, unique per user. Repeating the same request returns the original order. The same ID with different details returns `409`.
6. Each trade is unique by `(order_id, execution_sequence)`.
7. `wallet_transactions` is an append-only ledger. A trigger rejects updates and deletes. The sum of a user's entries always equals the wallet balance.
8. Buy fees are part of cost basis, and sell fees reduce realised profit. This identity must hold to the paisa at all times:

   `cash + market value of holdings - initial capital = realised P&L + unrealised P&L`

9. Round fees down to the paisa, so several partial fills never cost more than the amount reserved.
10. The server calculates every figure. Never accept a price, fee, balance or P&L from the client.

## 5. Market engine

- **Price model:** Geometric Brownian Motion with one shared market factor and one stock-specific factor, so stocks move together in line with their beta. Add slowly changing volatility and three regimes (bullish, bearish, sideways) that switch with set probabilities.
- **Events:** random company and market-wide headlines. Each one moves the price over several minutes, not in one jump. Store every event.
- **Volume:** higher near the open and close, and higher on large moves.
- **Session clock:** a simulated clock with `PRE_MARKET` 09:00, `OPEN` 09:15 and `CLOSED` 15:30 IST on weekdays. Real seconds per simulated minute is configurable. Closed periods are shortened, not waited out.
- **Candles:** store `1m` and `1d`. Derive `5m`, `15m` and `1h` from `1m`, and `1w` and `1M` from `1d`, with one shared function. Intraday buckets start at 09:15.
- **Restart:** the worker resumes from the saved price, clock and current candle, with no gap or jump.
- **Determinism:** the same seed and inputs give exactly the same prices, events and volumes.
- **Seed data:** RELIANCE, TCS, INFY, HDFCBANK, ICICIBANK, SBIN, ITC, WIPRO, BHARTIARTL, TATAMOTORS and at least five more, with a year of daily history and five days of minute history that agree with each other. Every price and ratio is simulated, and both the API and the UI say so.

## 6. Orders

- **Types:** market and limit. **Time in force:** `GTC` (default) and `DAY`.
- **Statuses:** `OPEN`, `PARTIALLY_FILLED`, `FILLED`, `CANCELLED`, `EXPIRED`, `REJECTED`. Store a readable reason for each of the last three.
- **Market orders** fill at the current simulated price plus slippage: a base amount and a part that grows with order size against average daily volume. They are rejected when the market is not open or the price feed is stale.
- **Limit orders** rest until the price reaches them, then fill at the market price or better. Sort by best price, then oldest first.
- **Limited liquidity:** each tick offers only a share of its volume, so large orders fill in parts.
- **Order book:** show simulated depth with users' resting orders merged in, plus a tape of recent trades. Users trade against simulated liquidity, not against each other.

Each edge case below needs an automated test and a clear state in the UI:

| Case | Expected result |
|---|---|
| Sell order placed, nobody buys | Stays `OPEN`, shares stay reserved, UI says it is waiting for a buyer |
| Only part of the order fills | `PARTIALLY_FILLED`, the rest keeps waiting |
| Still unfilled when the market closes | `DAY` becomes `EXPIRED` and the reservation is released. `GTC` stays |
| Cancel arrives while the order is filling | Exactly one wins. Cash and shares stay correct |
| Order sent twice, or retried after a timeout | One order, one execution |
| 50 orders at once, cash for only some | No overspending, and the identity in section 4 holds |
| Not enough cash or shares | `REJECTED` with a reason, no money moves |
| Worker crashes between ticks | On restart, no order is filled twice or lost |
| Price jumps past the limit | Fills at the better price, extra reserved cash is released |

## 7. API

Base path `/api/v1`. Success returns `{"data": ..., "meta": ...}`. Failure returns `{"error": {"code", "message", "fields"}}`, with stable codes such as `INSUFFICIENT_FUNDS`. Lists use `limit` and `offset`. Reject unknown JSON fields.

```
POST   /auth/register  /auth/login  /auth/refresh  /auth/logout
GET    /users/me                         PATCH /users/me
GET    /market/overview  /market/gainers  /market/losers  /market/active  /market/events
GET    /stocks                           search, sector, sort, order
GET    /stocks/:symbol  /stocks/:symbol/history  /stocks/:symbol/orderbook  /stocks/:symbol/trades
POST   /orders   GET /orders   GET /orders/:id   DELETE /orders/:id   GET /trades
GET    /portfolio  /portfolio/holdings  /portfolio/performance  /wallet/transactions
GET    /watchlists   POST /watchlists   PATCH /watchlists/:id   DELETE /watchlists/:id
POST   /watchlists/:id/stocks            DELETE /watchlists/:id/stocks/:symbol
GET    /analytics/portfolio  /analytics/performance
GET    /ws       GET /healthz       GET /readyz
```

- `docs/API.md` changes in the same commit as the endpoint it describes.
- WebSocket: the client sends its access token as the first message, never in the URL. It subscribes to prices and to candles by symbol. Order and portfolio messages go only to their owner. Slow clients are disconnected instead of blocking others.
- After a reconnect, the client refetches from REST, because missed messages are not replayed.

## 8. Security

- Hash passwords with Argon2id. Give the same login error and similar timing for an unknown email and a wrong password.
- Access token: JWT, 15 minutes, kept in memory only. Accept only the expected algorithm.
- Refresh token: random, stored hashed, sent in an `HttpOnly`, `SameSite=Strict` cookie, and `Secure` in production. Rotate it on each use. Reuse of an old token revokes the whole family.
- Another user's order or watchlist returns `404`, not `403`.
- Rate limit by IP on auth routes and by user elsewhere, using Redis. Use a CORS allowlist, a request size limit, timeouts and parameterised SQL.
- Refuse to start if a required secret is missing or too short. Never log tokens, passwords or full request bodies.

## 9. Frontend

- Dark by default with an optional light theme: deep charcoal surfaces, thin borders, tabular numbers, one accent colour. Density should feel like Kite or TradingView, not a generic dashboard. No gradients, oversized cards or decorative motion.
- Never show gain or loss by colour alone. Add a sign or arrow.
- One typed API client, with decimals kept as strings. TanStack Query holds server data, Zustand holds only UI and session state.
- The access token refreshes once for many failed requests, not once each.
- Socket messages update the query cache. Batch price updates so that rendering stays smooth with all stocks moving.
- No optimistic updates for orders or balances. They are fine for watchlists.
- Each view has loading, empty, error and disconnected states. Show a "Simulated data" label throughout the app.
- Works at 375, 768 and 1440 px. Fully usable by keyboard, with visible focus and labelled fields.

| Page | Must include |
|---|---|
| Sign up, log in, profile | Field errors, protected routes, log out |
| Dashboard | Portfolio value, cash, today's and overall P&L, allocation, indices, gainers, losers, most active, watchlist, recent trades, market status |
| Market explorer | Search, sector filter, sorting, add to watchlist |
| Stock details | Candles in 7 timeframes, volume, OHLC readout, order book, recent trades, fundamentals, related companies, order ticket |
| Trading | Order ticket with estimated cost and fees from the server, live order status and the reason it is waiting |
| Portfolio | Holdings, average price, realised and unrealised P&L, performance chart |
| Orders | Open, completed, cancelled or expired, rejected, trade history, cancel button |
| Watchlists | Several lists, add, remove, live prices |
| Learn | Fundamental and technical analysis, candlestick patterns, support and resistance, moving averages, RSI, MACD, risk management, psychology. Use charts drawn from the app's own simulated data and link each lesson to a practice task in the simulator |
| Analytics | Return, drawdown, win rate, fees paid, sector exposure |

## 10. Code rules

- No comments in source code: no inline, block, TODO or commented-out code. The only exceptions are compiler or tool directives such as `//go:embed`, and generated files. Explanations go in `docs/`.
- Clear names, focused files, no duplicated business rules, no unused dependencies.
- No placeholders, fake buttons, mock responses in production code or hardcoded financial figures.
- Pass `context.Context` through every database and network call. Shut down cleanly on SIGTERM.

## 11. Tests

- Each milestone ships with its tests. `go test -race ./...` and the frontend tests must pass before you report.
- Integration tests use a real Postgres and a fresh database, not a mock.
- Add a randomised test that runs many orders, cancels, expiries and price moves, and checks every rule in section 4 after each step. Print the seed on failure.
- One end-to-end test covers: register, log in, receive virtual cash, find a stock, buy, check wallet and holding, sell, check balance and history.

## 12. Milestones

Do one per session. Each leaves the repository working and ready to push.

| # | Milestone | Done when |
|---|---|---|
| M0 | Repository audit, folder structure, `.gitignore`, `.env.example`, Makefile, README skeleton, progress and decision files | Structure is in place and existing work is untouched |
| M1 | Config, logging, database pool, migration runner, health checks, Compose with Postgres and Redis | `/readyz` is healthy, and fails when Postgres stops |
| M2 | Full schema with constraints and ledger trigger | Migrations run twice safely, tests prove that bad rows are refused |
| M3 | Auth, profile, wallet creation, rate limiting | Token rotation and reuse detection are tested |
| M4 | Price model, session clock, candle aggregator, as pure packages | Same seed gives the same output, statistics are within set limits |
| M5 | Seed data, worker, persistence, restart recovery | Worker runs, stops and resumes without a price jump |
| M6 | Market and stock endpoints | Every timeframe agrees with the stored candles |
| M7 | Accounting package, market orders, idempotency | Concurrent and randomised tests hold the money rules |
| M8 | Limit orders, partial fills, cancel, expiry, order book | Every edge case in section 6 is tested |
| M9 | Portfolio, snapshots, watchlists, analytics | Figures match a hand-worked example in the tests |
| M10 | Redis events and WebSocket | Two users connected, each sees only their own orders |
| M11 | GitHub Actions for lint, tests and build | Workflow is valid and each step passes locally |
| M12 | Frontend foundation: theme, routing, API client, auth, layout | Sign up, log in, refresh and log out work against the real API |
| M13 | Market explorer, stock details, live charts | Charts show backend candles and update live |
| M14 | Order ticket, orders page, portfolio | Buy, wait, partly fill, cancel and sell all work in the browser |
| M15 | Dashboard, watchlists, analytics | All figures come from the API |
| M16 | Learn section | Every topic is complete and linked to practice |
| M17 | Frontend Dockerfile, full Compose, end-to-end test, final README with real screenshots | `docker compose up --build` works from a fresh clone |

Optional after M17: orders matched between users, Prometheus metrics with a Grafana dashboard, OpenTelemetry tracing, Kubernetes manifests, a load test with published results.

If a milestone is too large for one session, split it into parts such as M8a and M8b, record that in `docs/PROGRESS.md`, and stop at a working point.

## 13. Final check

The project is complete when M0 to M17 are marked done in `docs/PROGRESS.md`, each with a command that proves it, and a fresh clone starts with one command, passes all tests and keeps orders, trades and watchlists after a restart.
