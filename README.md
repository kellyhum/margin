# margin

wip

a bookmarks reading queue that picks what fits your free time

## architecture

![excalidraw diagram of the client-side, server-side, worldwide-web, and supabase](./docs/architecture.png)

## testing

### misc go

- `go build .`
- `go test -v ./...`
- `go mod tidy`
- `go fmt ./...`

### backend server

in `backend/.env`

- `EMAIL_HMAC_KEY`: make one with `openssl rand -hex 32`. keep it the same, changing it breaks every saved recovery email

in terminal 1

- `docker compose up -d`
- `docker compose ps` (optional, list the ports so that you can confirm it's running )
- `go run .`
- when done:
    - `docker compose down`

in terminal 2

- `curl -i http://localhost:8080/api/healthz`
- `curl -i http://localhost:8080/api/readyz`
- `curl -i -X POST http://localhost:8080/api/links -H "Content-Type: application/json" -d '{"url": "<url>"}'`
- `curl -i http://localhost:8080/api/links`
- `curl -i "http://localhost:8080/api/pick?minutes=<minutes>"`
- `curl -i -X POST http://localhost:8080/api/events -H "Content-Type: application/json" -d '[{"id": "<event id>", "linkId": <link id>, "type": "<started|finished|skipped>", "deviceCreatedAt": "<time>"}]'`
