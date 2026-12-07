# syntax=docker/dockerfile:1

# The frontend is built with Bun and copied into the Go embed directory, so the
# final image needs neither Node nor Bun.
FROM oven/bun:1 AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./internal/server/webui/dist
ARG VERSION=dev
ARG COMMIT=
ARG DATE=
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}" \
      -o /out/bangzi ./cmd/bangzi

# distroless static carries ca-certificates and tzdata, which the TLS and
# timezone handling need, and nothing else.
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /
COPY --from=build /out/bangzi /bangzi
ENV BANGZI_DATA_DIR=/data \
    BANGZI_HTTP_ADDR=:8080
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/bangzi", "healthcheck"]
ENTRYPOINT ["/bangzi"]
