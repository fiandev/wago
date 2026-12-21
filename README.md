<p align="center">
  <img src="https://cdn.fiandev.com/wago/logo.png" alt="Wago" width="240" />
</p>

<h1 align="center">Wago</h1>

<p align="center">
  WhatsApp REST API gateway. Written in Go.
</p>

<p align="center">
  <a href="https://fiandev.github.io/wago/">Docs</a> ·
  <a href="https://fiandev.github.io/wago/docs/api/sessions">API</a> ·
  <a href="https://github.com/fiandev/wago/releases">Releases</a>
</p>

# wago

Lightweight WhatsApp API gateway written in Go.

`wago` provides a multi-session REST API for WhatsApp, supporting both the WhatsApp Web multi-device protocol (via `whatsmeow`) and Meta's official WhatsApp Cloud API behind a unified HTTP+JSON surface.

## Features

- **Multi-Session**: Run multiple WhatsApp accounts concurrently with isolated per-session storage.
- **Dual Provider Support**: Connect via WhatsApp Web (QR code or 8-digit pair code) or WhatsApp Cloud API.
- **Messaging & Media**: Send text, images, videos, audio/voice notes, documents, stickers, locations, contacts, polls, and reactions.
- **Groups, Communities & Newsletters**: Manage groups, participants, communities, channels/newsletters, contacts, presence, and privacy settings.
- **Webhooks**: Real-time event delivery with `X-Webhook-Signature` (HMAC-SHA256 v2), retries, circuit breaker, and dead-letter queue (DLQ) replay.
- **Scheduler & Blast**: Deferred message scheduling (`send_at`) and paced bulk-send jobs.
- **NATS JetStream (Optional)**: Durable event streaming (`WA_EVENTS`) and queue-based outbound sending (`WA_SEND`).
- **Storage**: Embedded SQLite (with FTS5 search) or PostgreSQL via `DATABASE_URL`.
- **Observability & Auth**: Bearer JWT / superadmin token auth, scoped session tokens, `/health`, `/livez`, `/readyz`, and Prometheus `/metrics`.

## Requirements

- **Go 1.27+** (to build from source)
- **SQLite** (bundled, zero external dependencies) or **PostgreSQL**

## Quick Start

```bash
git clone https://github.com/fiandev/wago.git
cd wago
make build
```

Run with SQLite (default):

```bash
./bin/wago --token mysecrettoken
```

Run with PostgreSQL:

```bash
./bin/wago --token mysecrettoken --db postgres://user:pass@localhost:5432/wago --port 3451
```

Or configure via `.env`:

```bash
cp .env.example .env
# edit .env as needed
./bin/wago
```

Verify the server is running:

```bash
curl http://localhost:3451/health
```

## CLI Options

```text
Usage: wago [OPTIONS]

Options:
  -t, --token <TOKEN>    Set superadmin token
  -d, --db <URL>         Set database URL (postgres/sqlite)
  -p, --port <PORT>      Set server port (default: 3451)
      --proxy <URL>      HTTP/HTTPS proxy for outbound WA media/http calls
      --healthcheck      Exit 0 if the local /health answers 200, else 1
  -h, --help             Show this help
```

## Configuration

See [`.env.example`](.env.example) for the full list of environment variables. Common options:

| Variable                | Description                                             | Default                              |
| ----------------------- | ------------------------------------------------------- | ------------------------------------ |
| `DATABASE_URL`          | `sqlite://...` or `postgres://...` connection string    | `sqlite://whatsapp_sessions/wago.db` |
| `SUPERADMIN_TOKEN`      | Admin bearer token (ephemeral token generated if unset) | —                                    |
| `JWT_SECRET`            | Secret for signing scoped JWTs (ephemeral if unset)     | —                                    |
| `WHATSAPP_STORAGE_PATH` | Directory for per-session SQLite device stores          | `./whatsapp_sessions`                |
| `NATS_URL`              | Optional NATS server URL for JetStream integration      | —                                    |
| `PUBLIC_BASE_URL`       | Public URL used in OpenAPI `servers` behind a proxy     | `http://localhost:3451`              |

## Development

```bash
make test        # Run unit and integration tests
make test-race   # Run tests with the race detector
make vet         # Run go vet
make fmt-check   # Check gofmt formatting
make lint        # Run vet and golangci-lint (if installed)
```

## Documentation

Full API guides and reference docs are in [`docs/`](docs/README.md).
