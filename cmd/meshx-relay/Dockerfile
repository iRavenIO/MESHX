# Build stage
FROM golang:1.22-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /src

# Copy go mod files first for better caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-w -s -X main.version=${VERSION:-dev}" \
    -o /meshx-relay ./cmd/meshx-relay

# Runtime stage
FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata

# Create meshx user
RUN addgroup -g 1000 meshx && \
    adduser -u 1000 -G meshx -s /bin/sh -D meshx

# Create directories
RUN mkdir -p /etc/meshx /var/log/meshx /opt/meshx && \
    chown -R meshx:meshx /etc/meshx /var/log/meshx /opt/meshx

COPY --from=builder /meshx-relay /usr/local/bin/meshx-relay

# Default config location
ENV MESHX_CONFIG=/etc/meshx/config.yaml

USER meshx
WORKDIR /opt/meshx

EXPOSE 51820/udp
EXPOSE 8080/tcp

ENTRYPOINT ["/usr/local/bin/meshx-relay"]
CMD ["--config", "/etc/meshx/config.yaml"]
