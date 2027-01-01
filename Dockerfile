FROM golang:1.25.0-alpine AS builder

WORKDIR /app

RUN apk add --no-cache \
    curl \
    gcc \
    musl-dev

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Generate templ files, with the version from go.mod
RUN go tool templ generate

# Install Tailwind CSS CLI, TARGETARCH is set by Docker (amd64 or arm64)
ARG TARGETARCH
RUN case "$TARGETARCH" in \
        amd64) TAILWIND_ARCH=x64 ;; \
        arm64) TAILWIND_ARCH=arm64 ;; \
        *) echo "Unsupported architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac \
    && curl -sSfL \
    "https://github.com/tailwindlabs/tailwindcss/releases/download/v3.4.13/tailwindcss-linux-$TAILWIND_ARCH" \
    -o /usr/local/bin/tailwindcss \
    && chmod +x /usr/local/bin/tailwindcss

# Build Tailwind CSS
RUN tailwindcss \
    -i css/input.css \
    -o css/output.css \
    --minify

# Build application
RUN CGO_ENABLED=1 GOOS=linux \
    go build -o app ./cmd


FROM alpine:3.20

WORKDIR /app

COPY --from=builder /app/app .

COPY --from=builder /app/css/output.css ./css/output.css

COPY --from=builder /app/static ./static

CMD ["./app"]