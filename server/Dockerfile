# The sync service in a container. deploy/compose.yaml runs it behind Caddy;
# docs/self-hosting.md explains both.
#   docker build -t opentodo-server server/

FROM golang:1.27-alpine AS build
# Where the network needs a module proxy:
#   --build-arg GOPROXY=https://goproxy.cn,direct
ARG GOPROXY
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/opentodo-server ./cmd/opentodo-server

FROM alpine:3
# tzdata: the AI relay counts its days in OPENTODO_AI_TZ.
RUN apk add --no-cache ca-certificates tzdata \
	&& addgroup -S -g 8686 opentodo \
	&& adduser -S -D -H -u 8686 -G opentodo opentodo \
	&& install -d -o opentodo -g opentodo -m 0750 /data
COPY --from=build /out/opentodo-server /usr/local/bin/opentodo-server
USER opentodo
# Reachable from other containers, so publish the port only behind a proxy
# with HTTPS. A proxy in another container is trusted to name the client
# only when OPENTODO_TRUSTED_PROXIES has its address.
ENV OPENTODO_ADDR=0.0.0.0:8686 OPENTODO_DB=/data/opentodo.db
VOLUME /data
EXPOSE 8686
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
	CMD wget -q -O /dev/null http://127.0.0.1:8686/v1/health || exit 1
ENTRYPOINT ["opentodo-server"]
