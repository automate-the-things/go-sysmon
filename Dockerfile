# Container image for sysmon-server: the CLI and the embedded web dashboard.
#
# Only the server build is containerised. The desktop build links GTK and
# WebKit for a native window, which is meaningless without a display and would
# add ~120 shared libraries to the image.
#
# See docs/server/container.md for what the container needs from the host. The
# short version: a monitor that cannot see the host is not a monitor, so this
# image is only useful with --pid=host, --network=host and /sys mounted.

# --- frontend ---------------------------------------------------------------
# The dashboard is embedded in the binary via //go:embed, so it has to exist
# before the Go build runs.
FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS frontend

WORKDIR /src/cmd/sysmon/frontend

# package.json and the lockfile first: npm ci only re-runs when deps change,
# not on every source edit.
COPY cmd/sysmon/frontend/package.json cmd/sysmon/frontend/package-lock.json ./
RUN npm ci

COPY cmd/sysmon/frontend/ ./
RUN npm run build

# --- binary -----------------------------------------------------------------
# The image Go version must satisfy the "go" directive in go.mod, or the
# toolchain gets downloaded on every build.
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend /src/cmd/sysmon/frontend/dist ./cmd/sysmon/frontend/dist

ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

# -tags nvml, and therefore CGO_ENABLED=1, because this is a PUBLISHED image.
#
# NVML moved behind a build tag so that consumers embedding pkg/collector can
# build with CGO_ENABLED=0 (#8). The default build reports NVIDIA cards from sysfs
# and leaves memory, utilisation, clocks, power and ECC empty -- correct for a
# library consumer, wrong for the image an operator runs on an NVIDIA host, who
# would get a GPU tab that silently lost half its numbers. The tag has to be named
# here as well as in the Makefile's SERVER_TAGS, since this build does not go
# through make.
#
# No desktop tag, so no GTK or WebKit is linked. go-nvml loads libnvidia-ml.so
# at runtime rather than linking it, so the slim runtime image below needs nothing
# extra: a host without the library reports no NVIDIA GPUs, exactly as before.
ENV CGO_ENABLED=1
RUN go build -trimpath -tags nvml \
      -ldflags "-X main.version=${VERSION} \
                -X main.gitCommit=${GIT_COMMIT} \
                -X main.buildDate=${BUILD_DATE} -s -w" \
      -o /out/sysmon-server ./cmd/sysmon

# --- runtime ----------------------------------------------------------------
# Debian rather than Alpine: CGO means the binary is linked against glibc, and
# a musl base would need a separate toolchain for no real gain.
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS runtime

# apt-get upgrade, not just install: the base layer's packages are as old as
# the pinned digest, and the image scan fails on any with a fix available.
# Upgrading takes each Debian security fix as it is published. Every build
# passes --no-cache-filter runtime, so this layer is never reused from a cache
# (`make check-runtime-uncached`).
RUN apt-get update \
    && apt-get upgrade -y --no-install-recommends \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /out/sysmon-server /usr/local/bin/sysmon-server

# Runs as root by default, which is what SMART ioctls and the SMBIOS table
# require. Drop to an unprivileged user if you do not need those:
#   docker run --user 65534:65534 ...
# `sysmon doctor` reports exactly what the current privileges allow.
USER root

EXPOSE 8080

# No shell form: signals reach the process directly, so docker stop is a clean
# shutdown rather than a 10-second SIGKILL wait.
ENTRYPOINT ["/usr/local/bin/sysmon-server"]

# The listen address is in the environment, not in CMD, because serve and the
# healthcheck both read it from there. The healthcheck runs as a separate
# process and, under --pid=host, cannot read serve's argv: an --addr given
# only to serve is an address the probe never sees. Move the listener with
# -e SYSMON_SERVER_ADDR=... (or server.addr in a mounted config file) and both
# follow.
ENV SYSMON_SERVER_ADDR=:8080
CMD ["serve"]

# Readiness, not liveness: / is the static asset server and answers 200 while
# the collector is stalled, which is the failure worth reporting (#261). The probe is the
# binary itself (`sysmon-server healthcheck`), so the image carries no curl.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/sysmon-server", "healthcheck"]

LABEL org.opencontainers.image.title="go-sysmon" \
      org.opencontainers.image.description="Real-time Linux system monitor with an embedded web dashboard" \
      org.opencontainers.image.source="https://github.com/jeremyhahn/go-sysmon" \
      org.opencontainers.image.licenses="AGPL-3.0-only OR LicenseRef-Commercial"
