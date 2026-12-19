# Dockerfile — the minimal serve image: multi-stage Go build → distroless/static.
#
#   docker build -t belay .
#   docker run --rm --network host -v "$PWD/key:/run/secrets/belay-secrets-passphrase:ro" \
#     belay serve --listen 127.0.0.1:8080 --secrets-key-file /run/secrets/belay-secrets-passphrase
#
# Honest caveats — state, not aspiration:
#
# (a) `belay serve` binds LOOPBACK ONLY in v1 (--listen refuses a wildcard
#     host by design: the listener is deployment transport, and the policy
#     grant does not choose an address). Docker's -p port publishing forwards
#     to the container's own interface, not its loopback — so the honest way
#     to reach a containerized belay serve is `--network host` on a Linux
#     host, binding the host's loopback. A socat sidecar forwarding
#     0.0.0.0:PORT → 127.0.0.1:8080 works but runs OUTSIDE the Landlock
#     confinement, which is a trade to document, not to hide.
# (b) The image runs as the nonroot user; a mounted key file must be readable
#     by uid 65532 and owner-only per the flag's contract (0600/0400 — a
#     passphrase readable beyond its owner is refused, not used).
# (c) The served program must be in the container or mounted: the store and
#     .belay-audit/.belay-policy walk up from the source's directory, so
#     mount the deployment's source root at a fixed path and pass it as the
#     final CMD args.

FROM golang:1.27-alpine AS build
WORKDIR /src
# Cache the module layer independently of the source tree.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o /out/belay ./cmd/belay

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/belay /belay
# Where a deployment mounts its source root (program + .belay-audit +
# .belay-policy + the .belay-secrets store all resolve from here).
WORKDIR /srv/app
EXPOSE 8080
ENTRYPOINT ["/belay"]
# Loopback bind is the v1 contract (see caveat (a)); reach it with --network host.
CMD ["serve", "--listen", "127.0.0.1:8080"]
