# syntax=docker/dockerfile:1
#
# Ziflo staging image: one process serves the API, the WebSocket and the
# pre-rendered Nuxt SPA on one origin.
#
# Stage 1 builds the frontend (Nuxt generate -> .output/public).
# Stage 2 builds the Go server.
# Stage 3 is a minimal runtime carrying the binary and the static bundle.
#
# Build:  docker build -t ziflo-staging .
# Run:    see docker-compose.staging.yml and docs/STAGING.md

# ---------------------------------------------------------------- frontend ---
FROM node:24-alpine AS frontend
WORKDIR /src

# Install with the lockfile only, so a dependency change busts this layer and
# nothing else.
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY nuxt.config.ts tsconfig.json tailwind.config.ts ./
COPY app ./app
COPY public ./public
COPY tests ./tests
COPY tools ./tools
COPY skills-lock.json ./

# Nuxt generate produces a static SPA in .output/public. One origin means no
# NUXT_PUBLIC_WS_URL: the browser talks to this same server.
ENV NODE_ENV=production
RUN npm run generate

# ------------------------------------------------------------------ backend ---
FROM golang:1.27-alpine AS backend
WORKDIR /src

# go.mod/go.sum first for the module cache layer.
COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend ./
# Static build, no cgo: the runtime image needs no libc toolchain.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ziflo-server ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ziflo-keygen ./cmd/keygen

# ------------------------------------------------------------------ runtime ---
FROM alpine:3.21 AS runtime

# ca-certificates: dialing Gemini over TLS. tzdata: UTC day boundaries for the
# call-quota rows (the server pins the UTC day, but logs should read in UTC).
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S ziflo && adduser -S -G ziflo ziflo

WORKDIR /app
COPY --from=backend /out/ziflo-server /app/ziflo-server
COPY --from=backend /out/ziflo-keygen /app/ziflo-keygen
COPY --from=frontend /src/.output/public /app/static

ENV PORT=8080 \
    ZIFLO_STATIC_DIR=/app/static \
    ZIFLO_ENV=staging

USER ziflo
EXPOSE 8080

# The image is self-checking: /health is DB-free, /ready fails when the DB or
# the KEK is unusable. Compose/orchestrators use /ready to hold traffic.
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1

ENTRYPOINT ["/app/ziflo-server"]
