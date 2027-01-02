# SPDX-License-Identifier: Apache-2.0
# Updraft alone, to serve a plant. docs/guides/container.md says how it is run.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS compiled
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETARCH
RUN version=$(scripts/version.sh) \
  && CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -o /built/updraft-linux-$TARGETARCH -ldflags "-X main.stamped=$version" . \
  && go tool release licenses . > /built/LICENSES.txt

# Files by these names, as scripts/release-image.sh puts those of the release in the place of this stage
FROM scratch AS programs
COPY --from=compiled /built /

# The certificates that TLS to others goes by
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS certs

FROM scratch
ARG TARGETARCH
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=certs /usr/share/doc/ca-certificates/copyright /usr/share/doc/ca-certificates/
COPY --from=programs --chmod=0755 updraft-linux-$TARGETARCH /usr/bin/updraft
# no --chmod, as BuildKit would give the directories that it makes the mode of the file, and then nobody could enter them
COPY --from=programs LICENSES.txt /usr/share/doc/updraft/copyright
COPY examples /usr/share/updraft/
USER 1000:1000
ENTRYPOINT ["/usr/bin/updraft"]
CMD ["serve", "--roost", "/etc/updraft/roost", "site", "--listen", "127.0.0.1:8080"]
