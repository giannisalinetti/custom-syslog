FROM docker.io/library/golang:1.26 AS build
WORKDIR /src
COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /microsyslog . \
    && chmod 0555 /microsyslog

# Keep the runtime image scratch-based while providing /bin/sh for Kubernetes
# exec probes. The musl variant contains a statically linked BusyBox binary, so
# no runtime libraries are needed in the final image.
FROM docker.io/library/busybox:1.37.0-musl AS runtime-tools

FROM scratch
LABEL org.opencontainers.image.title="microsyslog" \
      org.opencontainers.image.description="UDP syslog to stdout for an HAProxy router sidecar"
COPY --from=build --chown=0:0 /microsyslog /microsyslog
COPY --from=runtime-tools --chown=0:0 /bin/busybox /bin/sh
# Numeric fallback UID for local runtimes; OpenShift can assign any non-root UID.
# No writable directories or passwd entry are required by this static binary.
USER 1001:0
EXPOSE 514/udp
STOPSIGNAL SIGTERM
ENTRYPOINT ["/microsyslog"]
