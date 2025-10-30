# Multi-stage Dockerfile
# Stage 1: Build Linux x64 (amd64) Go binary
FROM docker.1ms.run/golang:1.24 AS builder

WORKDIR /app

# Configure Go module proxy for China to speed up downloads
ENV GOPROXY=https://goproxy.cn,direct
ENV GOSUMDB=sum.golang.google.cn

# Enable Go modules and cache dependencies first
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build static Linux/amd64 binary
RUN set -eux; \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/code-reviewer .


# Stage 2: Runtime - Node.js 25.0.0, then global npm installs
FROM docker.1ms.run/node:25.0.0

# Optionally configure npm mirrors for CN users
# RUN npm config set registry https://registry.npmmirror.com && \
#     npm config set fund false && \
#     npm config set audit false

# Install global npm CLIs and ripgrep
RUN set -eux; \
    npm install -g @openai/codex @anthropic-ai/claude-code; \
    apt-get update; \
    apt-get install -y --no-install-recommends ripgrep; \
    rm -rf /var/lib/apt/lists/*

# Copy the compiled Go binary from the build stage
COPY --from=builder /out/code-reviewer /usr/local/bin/code-reviewer


# Prepare a non-root user environment and writable work directory
RUN set -eux; \
    mkdir -p /work; \
    chmod +x /usr/local/bin/code-reviewer; \
    chown -R node:node /work

# Switch to the non-root 'node' user provided by the base image
USER node

# Default working directory
WORKDIR /work

# Run the binary by default
ENTRYPOINT ["code-reviewer"]
