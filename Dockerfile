# Troy's server (troy serve) in a container: see docs/REMOTE.md.
#
#   docker build -t troy .
#   docker run -e TROY_OWNER_KEY=... -v troy-data:/workspace -p 8080:8080 troy
#
# The database lives in /workspace, which must be a persistent volume.

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# No cgo: one static binary. -s -w drops the symbol tables the server never needs.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/troy ./cmd/troy

FROM alpine:3.22
# alpine rather than an image with no shell, so that `troy backup` and a shell stay at hand
# inside the container for moving a database in or out.
COPY --from=build /out/troy /usr/local/bin/troy
ENV TROY_DB=/workspace/troy.db \
    PORT=8080 \
    GOMEMLIMIT=320MiB
EXPOSE 8080
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/troy", "serve"]
