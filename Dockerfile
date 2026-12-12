# syntax=docker/dockerfile:1

# The image carries a binary, it does not build one. GoReleaser cross-compiles
# every target already and hands the docker pipe a context that holds those
# artifacts under $TARGETPLATFORM and nothing else — no source, no go.mod — so a
# build stage here could not find its inputs. Both paths that use this file lay out
# the same context: a release lets GoReleaser stage it, and `make image` stages it
# the same way, with docker/data an extra file in both.
#
# Building the SPA with Bun used to happen in this file too. It now happens
# before the Go build, because the binary embeds webui/dist (see Makefile's
# embed target), so the image inherits whatever the binary carries.
#
# The base is an argument so a machine that cannot reach gcr.io can point it at a
# mirror without editing the file. All it needs from the base is ca-certificates, for
# the outbound TLS; nothing has to feed timezone data, since no code path calls
# time.LoadLocation and the timezone setting is a string the console interprets.
ARG BASE_IMAGE=gcr.io/distroless/static-debian13:nonroot
FROM ${BASE_IMAGE}
WORKDIR /
ARG TARGETPLATFORM
COPY --chown=65532:65532 --link ${TARGETPLATFORM}/bangzi /bangzi
COPY --chown=65532:65532 --link ${TARGETPLATFORM}/bangzi-worker /bangzi-worker
# /data has to belong to the image user and it has to exist in the image. A bare
# `docker run` gets an anonymous volume initialized from this directory, so a
# missing or root-owned /data would leave the server unable to create its
# database. A bind mount still needs the host directory chowned, as
# docker-compose.yml says.
COPY --chown=65532:65532 --link docker/data /data
ENV BANGZI_DATA_DIR=/data \
    BANGZI_HTTP_ADDR=:8080
VOLUME ["/data"]
EXPOSE 8080
# The numeric id, not the name: BASE_IMAGE is overridable, and only distroless
# guarantees a user called nonroot. 65532 is what that user is anyway.
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/bangzi", "healthcheck"]
ENTRYPOINT ["/bangzi"]
