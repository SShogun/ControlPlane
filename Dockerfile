FROM node:22-alpine AS ui
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=ui /src/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/web ./cmd/seed

FROM alpine:3.21
RUN adduser -D -H -u 10001 app
WORKDIR /app
COPY --from=build /out/web /out/seed ./
COPY migrations ./migrations
USER app
EXPOSE 6767
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s CMD wget -q -O /dev/null "http://127.0.0.1:${PORT:-6767}/healthz" || exit 1
CMD ["/app/web"]
