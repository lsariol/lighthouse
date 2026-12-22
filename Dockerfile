# Source, modules and gcc (for -race), shared by the test and build stages.
FROM golang:1.27.5-alpine AS source
RUN apk add --no-cache gcc musl-dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Built before every deploy of Lighthouse: a failure stops it. Database tests skip here, with no Postgres.
FROM source AS test
RUN unformatted="$(gofmt -l .)" && [ -z "$unformatted" ] || { echo "These files need gofmt:"; echo "$unformatted"; exit 1; }
RUN --mount=type=cache,target=/root/.cache/go-build go vet ./...
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=1 go test -race -short -count=1 ./...

# The cache mount keeps Go's compiled packages between builds, so only what changed is compiled.
FROM source AS builder
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o lighthouse ./cmd/lighthouse

# Pinned on purpose; bump it deliberately (e.g. for security fixes).
FROM alpine:3.24
WORKDIR /app

# Runs as root: the Docker socket is root-equivalent anyway.
RUN apk add --no-cache docker-cli docker-cli-compose docker-cli-buildx

COPY --from=builder /app/lighthouse /lighthouse

CMD ["/lighthouse", "serve"]
