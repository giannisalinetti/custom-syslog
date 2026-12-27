FROM docker.io/library/golang:1.26 AS build
WORKDIR /src
COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /custom-syslog . \
    && chmod 0555 /custom-syslog

FROM scratch
LABEL org.opencontainers.image.title="custom-syslog" \
      org.opencontainers.image.description="UDP syslog to stdout for an HAProxy router sidecar"
COPY --from=build --chown=0:0 /custom-syslog /custom-syslog
# Numeric fallback UID for local runtimes; OpenShift can assign any non-root UID.
# No writable directories or passwd entry are required by this static binary.
USER 1001:0
EXPOSE 514/udp
STOPSIGNAL SIGTERM
ENTRYPOINT ["/custom-syslog"]
