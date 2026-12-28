# microsyslog

A small, dependency-free Go UDP syslog receiver for a custom HAProxy router
sidecar on OpenShift. It listens on **127.0.0.1:514** by default and writes
received messages directly to **stdout**, preserving syslog headers and adding
a trailing newline when missing. Empty datagrams are ignored. Service errors
and CLI help also go to stdout. No log files or external forwarding are used.

## Run

```sh
go build -o bin/microsyslog .
./bin/microsyslog -port=1514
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

## Publish to Quay

The [image workflow](.github/workflows/image.yml) runs Go race tests, builds the
Containerfile and checks that the image starts as an arbitrary UID. Pull requests
only run these checks. Pushes to `main` and manual runs on `main` also publish
`quay.io/giannisalinetti/microsyslog` with both `sha-<full-commit-SHA>` and
`latest` tags when credentials are configured.

1. Create the `giannisalinetti/microsyslog` repository on Quay if needed.
   Grant a Quay robot account Write access to this repository.
2. Add `QUAY_USERNAME` (the full robot username, including the `+`) and
   `QUAY_TOKEN` (the robot token) as [GitHub Actions repository secrets](https://github.com/giannisalinetti/microsyslog/settings/secrets/actions).
3. In GitHub Actions, select **Container image** and **Run workflow** on
   `main` to publish immediately. Missing credentials produce a warning and
   skip publishing. Confirm both tags in Quay before deploying the examples.

The OpenShift examples use `latest`. For a private repository, configure a
Quay pull secret for the workload's service account.

## Container and OpenShift sidecar

To build and push manually with an authenticated Podman session, run

```sh
podman build -f Containerfile -t quay.io/giannisalinetti/microsyslog:latest .
podman push quay.io/giannisalinetti/microsyslog:latest
```

Use the complete [HAProxy router example](examples/haproxy-router.yaml). It
includes a ConfigMap, a router Deployment with the syslog sidecar, an HTTP
Service, and a demo backend Deployment and Service.

```sh
oc apply -f examples/haproxy-router.yaml
oc rollout status deployment/demo-backend
oc rollout status deployment/haproxy-router
oc port-forward service/haproxy-router 8080:80
```

In another terminal, generate a request and inspect the sidecar's stdout:

```sh
curl http://127.0.0.1:8080/
oc logs deployment/haproxy-router -c syslog --tail=20
```

The response is `Hello through HAProxy!`. Traffic flows from the router's HTTP
Service to HAProxy on TCP 8080, then to the demo backend. HAProxy sends access
logs to the sidecar at **127.0.0.1:514 over UDP**. Syslog needs no published
host port or Service. Router health checks use a separate endpoint on port 8404;
they check the router process, not backend availability or syslog delivery.

This is a standalone, statically configured HAProxy router. It does not discover
OpenShift Route objects or replace the Ingress Operator's managed router.
To route to your application, change `demo-backend:8080` in the ConfigMap to
your application's Service and port. Restart the router after configuration
changes with `oc rollout restart deployment/haproxy-router`.
Both router containers start independently, so early UDP logs can be lost before
the sidecar binds its socket.

The example uses OpenShift-assigned UIDs and needs no host networking, privileged
containers, or fixed `runAsUser`. Apply it in your chosen project with an SCC
that allows `NET_BIND_SERVICE`. To remove the example:

```sh
oc delete -f examples/haproxy-router.yaml
```

For an existing Deployment, copy the `- name: syslog` container entry from
[the HAProxy example](examples/haproxy-router.yaml) into
`spec.template.spec.containers` alongside your application container.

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
  quay.io/giannisalinetti/microsyslog:latest -help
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

## Standalone OpenShift Deployment

Use [examples/standalone.yaml](examples/standalone.yaml) to receive logs from
other pods. The Deployment maintains one replica. The logger listens on
`0.0.0.0:514` and requests `NET_BIND_SERVICE`.
The ClusterIP Service exposes UDP 514 inside the cluster.

```sh
oc apply -f examples/standalone.yaml
oc rollout status deployment/microsyslog --timeout=90s
oc logs -f deployment/microsyslog
```

In a Python shell in another pod in the same project, send a test message.

```python
import socket

with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
    sock.sendto(b"<134>Test from Python", ("microsyslog", 514))
```

For HAProxy in the same project, use `log microsyslog:514 local0` in
`global` and keep `log global` in `defaults`. From another project, use
`microsyslog.<logger-project>.svc` and ensure network policies allow UDP 514.

Remove the Deployment and Service with `oc delete -f examples/standalone.yaml`.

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
