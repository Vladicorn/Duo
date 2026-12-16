# Бинарник собирается здесь: готовый duo2 в архиве не нужен.
FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY dist ./dist
RUN CGO_ENABLED=1 GOFLAGS=-trimpath go build -ldflags="-s -w" -o /out/duo .

FROM debian:bookworm-slim AS base
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && useradd -m -u 10001 -s /bin/bash duo
COPY --from=build --chmod=755 /out/duo /usr/local/bin/duo
ENV HOME=/home/duo GOMAXPROCS=2
WORKDIR /home/duo
ENTRYPOINT ["/usr/local/bin/duo"]
USER 10001:10001

FROM base AS git
COPY --chmod=644 deploy/known_hosts /etc/ssh/ssh_known_hosts
USER root
RUN apt-get update && apt-get install -y --no-install-recommends git openssh-client && rm -rf /var/lib/apt/lists/*
USER 10001:10001
CMD ["worker"]

FROM node:22-bookworm-slim AS cli
ARG CLAUDE_VERSION=2.1.348
ARG CODEX_VERSION=0.178.0
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git ripgrep libatomic1 libstdc++6 && rm -rf /var/lib/apt/lists/* && useradd -u 10001 -m -s /bin/bash duo
RUN npm install -g @anthropic-ai/claude-code@${CLAUDE_VERSION} @openai/codex@${CODEX_VERSION} && npm cache clean --force
COPY --from=build --chmod=755 /out/duo /usr/local/bin/duo
ENV HOME=/home/duo GOMAXPROCS=2 DISABLE_AUTOUPDATER=1 GIT_OPTIONAL_LOCKS=0
USER 10001:10001
WORKDIR /home/duo
RUN claude --version && codex --version
ENTRYPOINT ["/usr/local/bin/duo"]
CMD ["worker"]

FROM golang:1.25-bookworm AS test
COPY --from=build --chmod=755 /out/duo /usr/local/bin/duo
ENV HOME=/tmp GOMAXPROCS=2 GOPATH=/tmp/go GOCACHE=/tmp/build
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/duo","worker"]
