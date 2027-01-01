# Updraft in a container

A release has an image with updraft alone, for Linux on amd64 and arm64. It runs
[`updraft serve`](../reference/cli.md#updraft-serve) as user 1000, writes nothing, and takes a read-only root file system:

```sh
docker run --rm --read-only --volume "$PWD/roost:/etc/updraft/roost:ro" ghcr.io/sineferro/updraft:vX.Y.Z
```

`vX.Y.Z` is the release. To try the newest, `latest` in its place is the image of the latest one. That name moves, so in a file
write a release, or better its digest, which `docker buildx imagetools inspect ghcr.io/sineferro/updraft:vX.Y.Z` prints.
`gh attestation verify oci://ghcr.io/sineferro/updraft:vX.Y.Z --repo sineferro/updraft` says which workflow made it, and of
which commit. To build the image yourself, by [the Dockerfile](../../Dockerfile): `docker build --tag updraft .`, or nerdctl.

Without arguments it serves the plant `site`, that is `plants/site.yaml`, of the roost at `/etc/updraft/roost`, at
`127.0.0.1:8080` of the container, and makes a token that is in the line on stdout. That reaches only what shares the
container's network, such as a sidecar in the same pod. The example roost and its scenarios are in `/usr/share/updraft`. Any
other command of updraft works too.

## Serving others

An address that other computers can reach needs a certificate, its key and a file of the token. Give them all as arguments:

```
serve --roost /etc/updraft/roost site --listen 0.0.0.0:8443 --token-file /etc/updraft-secret/token
  --cert /etc/updraft-secret/tls.crt --key /etc/updraft-secret/tls.key
```

Every request needs the token, as `Authorization: Bearer TOKEN`. It has at least 16 characters. The files of the token and the
key must be closed to others: mode 0600 and of user 1000, or root's with a group that the program has and may read them.

## In Kubernetes

Updraft runs there by itself, as one replica: its state is in memory, and a new pod begins at rest again.

- **Port**: the one that `--listen` names, 8443 above.
- **Roost**: a volume with its directories, mounted at `/etc/updraft/roost`, or an image of your own that has it.
- **Token and certificate**: from a Secret, mounted at `/etc/updraft-secret`, with `defaultMode: 0440`, and an `fsGroup` in the
  pod's `securityContext`. The files are then root's and the group may read them.
- **Security context**: `runAsNonRoot: true` and `readOnlyRootFilesystem: true` work as the image is. It needs no volume to write
  to and no capability.
- **Probes**: `tcpSocket` on the port, which needs no token. The port opens once the plant is read and the plant has its
  start. An `httpGet` probe fails, as without a token every answer is 401. A probe reaches the address of the pod, so with the
  default loopback address there is none.
- **Stopping**: SIGTERM ends it with code 0.

A plant that is wrong ends the program at the start with code 2, and stderr says where. A changed roost is read at the next
start.

## If you give the image to others

It has updraft and the Go modules in it, which are Apache-2.0, BSD, MIT and similar. Their texts are in
`/usr/share/doc/updraft/copyright`. There is nothing else in the image.
