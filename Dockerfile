# Tailwind CSS build stage
FROM node:26-slim AS tailwind

WORKDIR /build
COPY package.json* ./
COPY assets ./assets
COPY internal ./internal
RUN npm install -g pnpm@12.21.0 && \
    pnpm add --config.strict-dep-builds=false tailwindcss @tailwindcss/cli && \
    pnpm exec tailwindcss -i ./assets/css/input.css -o ./assets/css/output.css

# Go build stage
FROM golang:1.25 AS builder

ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

WORKDIR /build

# Copy dependency files first for layer caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Generate templ templates
RUN go run github.com/a-h/templ/cmd/templ@v0.3.977 generate

# Copy generated Tailwind CSS from previous stage
COPY --from=tailwind /build/assets/css/output.css ./assets/css/output.css

# Build static binary (modernc.org/sqlite via sqliteshim - no CGO needed)
# Mount Go build cache and module cache for faster rebuilds
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}" \
    -o /glassier ./cmd/glassier

RUN mkdir /data

# Runtime stage
FROM gcr.io/distroless/static-debian13:nonroot

# Data dir for the SQLite database. An empty named volume mounted here inherits
# this ownership, so the non-root user can create the db file.
COPY --from=builder --chown=nonroot:nonroot /data /data

WORKDIR /app

COPY --from=builder /glassier /usr/local/bin/glassier
COPY --from=builder /build/assets ./assets
COPY --from=builder /build/LICENSE /build/NOTICE /build/THIRD_PARTY_NOTICES.md /licenses/

EXPOSE 8080

ENTRYPOINT ["glassier"]
CMD ["serve"]
