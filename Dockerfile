# syntax=docker/dockerfile:1

FROM golang:1.22-bookworm AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/agent-controller .

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    git \
    openssh-client \
    bash \
    procps \
    jq \
 && rm -rf /var/lib/apt/lists/*

ENV HOME=/root \
    PATH="/root/.local/bin:/usr/local/bin:/usr/bin:/bin" \
    CONTAINER=docker \
    AGENT_WORKSPACE=/workspace

RUN curl -fsSL https://antigravity.google/cli/install.sh | bash \
 && /root/.local/bin/agy --version

COPY --from=builder /out/agent-controller /usr/local/bin/agent-controller

RUN mkdir -p /workspace \
 && git config --global --add safe.directory '*'

WORKDIR /workspace

ENTRYPOINT ["/usr/local/bin/agent-controller"]
