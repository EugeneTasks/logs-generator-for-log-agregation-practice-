# --- builder ---
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY . .
ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/app

# --- runtime ---
FROM scratch
ENV SERVICE_NAME=go-service \
    LISTEN_ADDR=:8080
EXPOSE 8080
COPY --from=builder /out/app /app
ENTRYPOINT ["/app"]