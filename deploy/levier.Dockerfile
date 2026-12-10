# Levier — control-plane image.
# Copyright 2026 The Levier Authors.

# Build the console first. The Go stage embeds internal/console/dist through the
# consoleembed build tag, so the published image serves the real SPA.
FROM node:22-alpine AS console

WORKDIR /src
COPY console/package.json console/package-lock.json ./console/
RUN cd console && npm ci --no-audit --no-fund
COPY console ./console
RUN cd console && npm run build

FROM golang:1.26-alpine AS build

# Allow builds behind a module proxy mirror.
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=console /src/internal/console/dist ./internal/console/dist
RUN CGO_ENABLED=0 go build -tags consoleembed -trimpath \
      -ldflags "-X github.com/fluffyTighnari/levier/internal/platform/version.Version=$VERSION -X github.com/fluffyTighnari/levier/internal/platform/version.Commit=$COMMIT -X github.com/fluffyTighnari/levier/internal/platform/version.Built=$BUILD_TIME" \
      -o /out/levier ./cmd/levier \
 && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/migrate

FROM alpine:3.21

RUN apk add --no-cache ca-certificates
WORKDIR /app
ENV PATH="/app:${PATH}"
COPY --from=build /out/levier /app/levier
COPY --from=build /out/migrate /app/migrate
COPY levier.example.yaml /app/levier.example.yaml
COPY deploy/levier-entrypoint.sh /app/entrypoint.sh
RUN chmod 0755 /app/entrypoint.sh

EXPOSE 3000 8080 9090
ENTRYPOINT ["/app/entrypoint.sh"]
