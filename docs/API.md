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
| `METHOD_NOT_ALLOWED` | 405 | The address exists but not for this method |
| `EMAIL_TAKEN` | 409 | An account with this email exists |
| `BODY_TOO_LARGE` | 413 | The body is over 64 KiB |
| `UNSUPPORTED_MEDIA_TYPE` | 415 | The body is not `application/json` |
| `VALIDATION_FAILED` | 422 | `fields` explains each problem |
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
