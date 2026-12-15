# Levier — control-plane image.
# Copyright 2026 The Levier Authors.

# Build the console first. The Go stage embeds internal/console/dist through the
# consoleembed build tag, so the published image serves the real SPA.
FROM node:22-alpine AS console

# Allow builds behind a package registry mirror.
ARG NPM_REGISTRY=https://registry.npmjs.org

WORKDIR /src
COPY console/package.json console/package-lock.json ./console/
RUN cd console && npm ci --no-audit --no-fund --registry=${NPM_REGISTRY}
COPY console ./console
RUN cd console && npm run build

FROM golang:1.26-alpine AS build

# Allow builds behind a module proxy mirror.
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}

ARG VERSION=v1.0.0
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

# Copy the CA bundle from the builder instead of fetching packages at runtime;
# this keeps the image reproducible on networks without an Alpine mirror.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
WORKDIR /app
ENV PATH="/app:${PATH}"
COPY --from=build /out/levier /app/levier
COPY --from=build /out/migrate /app/migrate
COPY levier.example.yaml /app/levier.example.yaml
COPY deploy/levier-entrypoint.sh /app/entrypoint.sh
RUN chmod 0755 /app/entrypoint.sh

EXPOSE 3520 3521 3522
ENTRYPOINT ["/app/entrypoint.sh"]
