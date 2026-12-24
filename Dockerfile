# Multi-stage build for pvecli
# Stage 1: Build the application
# Base images are pinned by digest; update tag and digest together.
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

# Install build dependencies
RUN apk add --no-cache git make

# Set working directory
WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./

# Download dependencies
RUN go mod download && go mod verify

# Copy source code
COPY . .

# Build the application
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o pvecli main.go

# Stage 2: Create minimal runtime image
FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

# Install ca-certificates for HTTPS
RUN apk --no-cache add ca-certificates

# Create non-root user
RUN addgroup -g 1000 pvecli && \
    adduser -D -u 1000 -G pvecli pvecli

# Set working directory
WORKDIR /app

# Copy binary from builder
COPY --from=builder /build/pvecli /app/pvecli

# Create config directory
RUN mkdir -p /home/pvecli/.devxo && \
    chmod 700 /home/pvecli/.devxo && \
    chown -R pvecli:pvecli /home/pvecli

# Switch to non-root user
USER pvecli

# Set environment variables
ENV HOME=/home/pvecli

# Default command
ENTRYPOINT ["/app/pvecli"]
CMD ["--help"]
