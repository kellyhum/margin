# margin

wip

a bookmarks reading queue that picks what fits your free time

## testing

### misc go

- `go build .`
- `go test ./...`
- `go mod tidy`
- `go test -v ./...`

### backend server

in terminal 1

- `go run .`

in terminal 2

- `curl -i http://localhost:8080/api/healthz`
- `curl -i http://localhost:8080/api/readyz`
- `curl -i -X POST http://localhost:8080/api/links -H "Content-Type: application/json" -d '{"url": "<url>"}`

### viewing db logs

- `sqlite3 <path to db>`
- `.mode table` -> format as a table
- `SELECT * FROM links;` -> can add `LIMIT <X>` too
- `.exit`
