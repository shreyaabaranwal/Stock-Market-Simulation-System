# API

Each endpoint is documented here in the same commit that adds it. The full planned list is in section 7 of [SPEC.md](../SPEC.md).

## Conventions

- Base path: `/api/v1`, except for the health checks
- Success: `{"data": ..., "meta": ...}`
- Failure: `{"error": {"code": "...", "message": "...", "fields": ...}}`
- Money and prices are JSON strings, never numbers.
- Lists accept `limit` and `offset`.
- Unknown JSON fields are rejected.
- Endpoints need `Authorization: Bearer <access token>` unless marked public.
- Every response has an `X-Request-ID` header, which matches `request_id` in the server log.

## Error codes

| Code | Status | Meaning |
|---|---|---|
| `INVALID_JSON` | 400 | The body is malformed, or `fields` names an unknown field or a wrong type |
| `UNAUTHENTICATED` | 401 | The access token is missing, invalid or expired |
| `INVALID_CREDENTIALS` | 401 | Wrong email or password; the two are not distinguished |
| `SESSION_EXPIRED` | 401 | The refresh token is missing, expired, revoked or already used |
| `ORIGIN_NOT_ALLOWED` | 403 | An auth request came from a site that is not in `CORS_ALLOWED_ORIGINS` |
| `NOT_FOUND` | 404 | The address does not exist |
| `STOCK_NOT_FOUND` | 404 | No stock has this symbol |
| `ORDER_NOT_FOUND` | 404 | You have no order with this ID |
| `METHOD_NOT_ALLOWED` | 405 | The address exists but not for this method |
| `EMAIL_TAKEN` | 409 | An account with this email exists |
| `CLIENT_ORDER_ID_REUSED` | 409 | This client order ID belongs to an order with different details |
| `BODY_TOO_LARGE` | 413 | The body is over 64 KiB |
| `UNSUPPORTED_MEDIA_TYPE` | 415 | The body is not `application/json` |
| `VALIDATION_FAILED` | 422 | `fields` explains each problem |
| `INSUFFICIENT_FUNDS` | 422 | Order rejected: not enough available cash |
| `INSUFFICIENT_SHARES` | 422 | Order rejected: not enough available shares |
| `MARKET_CLOSED` | 422 | Market order rejected: the market is not open |
| `PRICE_STALE` | 422 | Market order rejected: prices are not updating |
| `RATE_LIMITED` | 429 | Wait for the seconds given in `Retry-After` |
| `INTERNAL_ERROR` | 500 | Unexpected failure; details appear only in the server log |
| `NOT_READY` | 503 | A required dependency is unavailable |

## Health

### `GET /healthz`

Reports that the process is running. It checks no dependencies.

```json
{"data":{"status":"alive"}}
```

### `GET /readyz`

Reports whether the API can serve requests. Postgres is required and Redis is not.

| Postgres | Redis | Status | Result |
|---|---|---|---|
| up | up | 200 | `ready` |
| up | down | 200 | `degraded` |
| down | any | 503 | `NOT_READY` |

```json
{"data":{"status":"ready","checks":{"postgres":"up","redis":"up"}}}
```

```json
{"error":{"code":"NOT_READY","message":"A required dependency is unavailable.","fields":{"postgres":"down","redis":"up"}}}
```

## Accounts

The auth endpoints are public and limited by client address. All other endpoints are limited by user.

| Endpoint | Body | Success |
|---|---|---|
| `POST /auth/register` | `email`, `password` (at least 10 characters, at most 128 bytes), `display_name` | 201 and a session |
| `POST /auth/login` | `email`, `password` | 200 and a session |
| `POST /auth/refresh` | none, uses the cookie | 200 and a session |
| `POST /auth/logout` | none, uses the cookie | 204 |
| `GET /users/me` | none | 200 and the user |
| `PATCH /users/me` | `display_name` | 200 and the user |

A session looks like this. The access token lasts 15 minutes.

```json
{"data":{"access_token":"...","expires_at":"2026-01-05T10:15:00Z","user":{"id":"...","email":"asha@example.com","display_name":"Asha","created_at":"2026-01-05T10:00:00Z"}}}
```

The refresh token is sent only in the `marketlab_refresh` cookie. Each refresh replaces it, but a login always ends after 14 days. Using an old one ends every session that came from the same login, so a client must never send two refresh requests at once.

Registration also opens a wallet with the virtual capital set in `INITIAL_CAPITAL`.

## Market

All prices, ratios and headlines are simulated. Every response in this section has `"simulated": true` in `meta`. Times are simulated times in IST.

| Endpoint | Query | Returns |
|---|---|---|
| `GET /market/overview` | none | Market status, indices, and how many stocks rose and fell |
| `GET /market/gainers`, `/losers`, `/active` | `limit` (1 to 50, default 5) | Quotes. `active` is ordered by traded value |
| `GET /market/events` | `symbol`, `limit`, `offset` | News, newest first. `symbol` is `null` for market-wide news |
| `GET /stocks` | `search`, `sector`, `sort`, `order`, `limit`, `offset` | Quotes. `meta` also lists the sectors |
| `GET /stocks/:symbol` | none | A quote with fundamentals and related companies |
| `GET /stocks/:symbol/history` | `timeframe`, `limit` (1 to 1000, default 300) | Candles, oldest first |
| `GET /stocks/:symbol/orderbook` | none | Ten price levels a side; empty when the market is not open |
| `GET /stocks/:symbol/trades` | `limit` (1 to 100, default 30) | Recent trades, newest first |

- `sort` is `symbol`, `name`, `sector`, `price`, `change`, `volume` or `market_cap`. `order` is `asc` or `desc`.
- `timeframe` is `1m`, `5m`, `15m`, `1h`, `1d`, `1w` or `1M`. The last candle may still be forming.
- In the overview, `status.phase` is `PRE_MARKET`, `OPEN` or `CLOSED`. `status.live` is `false` when the worker has missed its next tick by more than ten seconds.

```json
{"data":{"symbol":"TCS","name":"Tata Consultancy Services","sector":"Information Technology","price":"3480.40","previous_close":"3471.00","change":"9.40","change_percent":"0.27","open":"3472.00","high":"3490.15","low":"3465.05","volume":2103311,"market_cap":"12592087200000.00"},"meta":{"simulated":true}}
```

## Orders

| Endpoint | Input | Success |
|---|---|---|
| `POST /orders` | An order | 201 and the order, or 200 if it was already placed |
| `POST /orders/estimate` | An order without `client_order_id` | 200 and the expected price, fee, total and reservation. Nothing is stored |
| `GET /orders` | `status`, `symbol`, `limit`, `offset` | Orders, newest first |
| `GET /orders/:id` | none | An order with its trades |
| `GET /trades` | `symbol`, `limit`, `offset` | Your trades, newest first |

```json
{"client_order_id":"3f1c","symbol":"TCS","side":"BUY","type":"MARKET","quantity":10}
```

- `client_order_id` is 1 to 64 letters, digits, hyphens or underscores. Send the same ID again to retry safely.
- `quantity` is a whole number up to 1,000,000.
- A market order fills at the current price plus slippage, up to the shares on offer in the current tick. The rest keeps filling until the market closes.
- The `status` filter is `all`, `open`, `completed`, `stopped` (cancelled or expired) or `rejected`.
- `waiting_for` explains why an active order has not finished.
- A rejected order is stored. The response is an error with the codes above, and `fields.order_id` names the order.
- The fee is 0.1% of the traded value, rounded down to the paisa.
