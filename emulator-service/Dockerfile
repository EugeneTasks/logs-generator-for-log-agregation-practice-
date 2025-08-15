# Build stage
FROM golang:1.22-bookworm AS build
WORKDIR /src

# Копируем модули и исходники
COPY go.mod ./
COPY main.go ./

# Генерируем/обновляем go.sum и зависимости на основе импортов (в т.ч. github.com/google/uuid)
RUN go mod tidy
# (опционально кэш) RUN --mount=type=cache,target=/go/pkg/mod go mod tidy

# Сборка
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /emulator ./main.go

# Runtime stage
FROM debian:bookworm-slim
WORKDIR /app
COPY --from=build /emulator /app/emulator
COPY static /app/static

# create non-root user
RUN groupadd --system appgroup && useradd --system --gid appgroup appuser && chown -R appuser:appgroup /app

USER appuser

ENV SERVICE_NAME=emulator \
    LISTEN_ADDR=0.0.0.0:8080 \
    GO_BASE_URL=http://go-service:8080 \
    PY_BASE_URL=http://python-service:8080 \
    JAVA_BASE_URL=http://java-service:8080 \
    TZ=UTC

EXPOSE 8080
ENTRYPOINT ["/app/emulator"]