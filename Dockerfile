# Один Dockerfile для всех Go-сервисов: docker build --build-arg SERVICE=catalog .
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
# Повторы: при нестабильной сети загрузка модулей иногда обрывается.
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    for i in 1 2 3 4 5; do go mod download && exit 0; echo "retry $i"; sleep 3; done; exit 1
COPY pkg ./pkg
COPY services ./services
ARG SERVICE
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./services/${SERVICE}

FROM alpine:3.20
ARG SERVICE
RUN for i in 1 2 3 4 5; do \
      apk add --no-cache ca-certificates tzdata wget \
      && { [ "$SERVICE" != "transcoder" ] || apk add --no-cache ffmpeg; } && exit 0; \
      echo "retry $i"; sleep 3; \
    done; exit 1
COPY --from=build /out/app /app
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=20s --retries=12 \
  CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/app"]
