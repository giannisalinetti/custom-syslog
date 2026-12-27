# custom-syslog

A small, dependency-free Go UDP syslog receiver for a custom HAProxy router
sidecar on OpenShift. It listens on **127.0.0.1:514** by default and writes
received messages directly to **stdout**, preserving syslog headers and adding
a trailing newline when missing. Empty datagrams are ignored. Service errors
and CLI help also go to stdout. No log files or external forwarding are used.

## Run

```sh
go build -o bin/custom-syslog .
./bin/custom-syslog -port=1514
```

| Flag | Default | Description |
| --- | --- | --- |
| `-port` | `514` | UDP listening port, 1–65535 |
| `-address` | `127.0.0.1` | Listening IP; use `0.0.0.0` to accept external IPv4 traffic |

Port 514 may require `NET_BIND_SERVICE` on Linux. Use a higher port, such as
1514, when that capability is unavailable. SIGTERM and SIGINT close the listener
and exit cleanly. UDP is best effort: messages may be lost during startup,
shutdown, or overload. There is no persistence, parsing, filtering, TCP, or TLS.
Slow stdout consumers can cause UDP receive-buffer overflow.

## Container and OpenShift sidecar

```sh
podman build -f Containerfile -t quay.io/YOUR_ORG/custom-syslog:latest .
podman push quay.io/YOUR_ORG/custom-syslog:latest
```

Add the container entry in [examples/sidecar.yaml](examples/sidecar.yaml) to
your custom router Deployment's `spec.template.spec.containers` list. This file
is a fragment, not a standalone Kubernetes resource. Set your built image name.
The scratch image runs as non-root, supports an OpenShift-assigned arbitrary
UID, and needs no writable filesystem or volumes.

The image uses `USER 1001:0` as a local fallback; the pod deliberately does not
set `runAsUser`, allowing OpenShift to assign a UID from the namespace's range.
The executable is owned by root with mode `0555`, so arbitrary UIDs can run it
without being able to modify it. No writable home directory or `/etc/passwd`
entry is needed. This follows OpenShift's
[arbitrary UID image guidance](https://docs.redhat.com/en/documentation/openshift_container_platform/4.21/html/images/creating-images).
The static binary needs no runtime libraries, so the final image uses `scratch`.

To smoke-test an arbitrary UID with a read-only filesystem locally:

```sh
podman run --rm --read-only --user 12345:0 --cap-drop=ALL \
  --security-opt=no-new-privileges \
  quay.io/YOUR_ORG/custom-syslog:latest -help
```

This checks execution under an arbitrary UID; it does not test UDP delivery or
OpenShift admission.

The example explicitly requests `NET_BIND_SERVICE` for port 514; OpenShift's
[restricted-v2 SCC permits this capability](https://docs.redhat.com/en/documentation/openshift_container_platform/4.19/html/authentication_and_authorization/managing-pod-security-policies).
Admission still depends on the SCC assigned to your router service account.
For port 1514, update `args`, `containerPort`, and HAProxy's destination, then
remove `capabilities.add`.

Containers in the same pod share networking, so no Service is required.
For a router using host networking, the listener shares the node's network;
choose a port that does not conflict with a host syslog daemon or other router pods.
Apply changes through the configuration source that manages your custom router;
an operator may overwrite direct Deployment edits.

Configure your HAProxy configuration or router template with:

```haproxy
global
    log 127.0.0.1:514 local0

defaults
    log global
    option httplog
```

Merge these directives into your existing sections. Use `option tcplog` for TCP
frontends instead. See [HAProxy logging configuration](https://cdn.haproxy.com/blog/introduction-to-haproxy-logging).

Read the sidecar output with:

```sh
oc logs <router-pod> -c syslog
```

## Verify

```sh
go test -race ./...
go vet ./...
```

With the service running locally on port 1514, send a sample datagram:

```sh
printf '<134>Dec 28 12:00:00 router haproxy[1]: example request\n' > /dev/udp/127.0.0.1/1514
```

This example uses Bash's `/dev/udp` support.
