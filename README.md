# margin

wip

a bookmarks reading queue that picks what fits your free time

## testing

### misc go

- `go build .`
- `go test -v ./...`
- `go mod tidy`
- `go fmt ./...`

### backend server

in terminal 1

- `go run .`

in terminal 2

- `curl -i http://localhost:8080/api/healthz`
- `curl -i http://localhost:8080/api/readyz`
- `curl -i -X POST http://localhost:8080/api/links -H "Content-Type: application/json" -d '{"url": "<url>"}'`
- `curl -i http://localhost:8080/api/links`
- `curl -i "http://localhost:8080/api/pick?minutes=<minutes>"`
- `curl -i -X POST http://localhost:8080/api/events -H "Content-Type: application/json" -d '[{"id": "<event id>", "linkId": <link id>, "type": "<started|finished|skipped>", "deviceCreatedAt": "<time>"}]'`

### viewing db logs

- `sqlite3 <path to db>`
- `.mode table` -> format as a table
- `SELECT * FROM links;` -> can add `LIMIT <X>` too
- `.exit`
