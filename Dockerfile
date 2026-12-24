# syntax=docker/dockerfile:1

# --- Frontend build (skipped gracefully until web/package.json exists) ---
FROM node:26-alpine AS web
WORKDIR /src/web
COPY web/ ./
RUN if [ -f package.json ]; then npm ci && npm run build; else echo "no frontend yet, using placeholder dist"; fi

# --- Go build ---
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/shelfie ./cmd/shelfie
# The runtime image has no shell, so create the data dir here. A new named volume
# inherits this ownership; for a bind mount, `chown 65532:65532` the host directory.
RUN mkdir /out/data

# --- Runtime ---
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/shelfie /shelfie
COPY --from=build --chown=65532:65532 /out/data /data
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/shelfie"]
