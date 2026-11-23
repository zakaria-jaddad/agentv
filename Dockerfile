FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG TARGETOS
ARG TARGETARCH
RUN mkdir -p /out/state && \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w" -o /out/agentv ./cmd/agentv

FROM timberio/vector:0.60.0-debian

ENV RUNTIME_DIRECTORY=/tmp/agentv \
    STATE_DIRECTORY=/var/lib/agentv
COPY --from=build /out/agentv /usr/local/bin/agentv
COPY --from=build --chown=10001:10001 /out/state/ /var/lib/agentv/
COPY LICENSE /usr/share/doc/agentv/LICENSE

USER 10001:10001
ENTRYPOINT ["/usr/local/bin/agentv"]
