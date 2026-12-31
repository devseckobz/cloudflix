FROM node:22-bookworm-slim AS node
FROM golang:1.27.5-trixie AS tools
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm && \
    apt-get update && apt-get install -y --no-install-recommends \
    ffmpeg sqlite3 musl-tools nasm pkg-config xz-utils bzip2 iproute2 && \
    rm -rf /var/lib/apt/lists/* && useradd -m tester
WORKDIR /work
RUN chown tester:tester /work
ENV GOPATH=/home/tester/go
USER tester
FROM tools AS media
COPY --chown=tester:tester scripts/build-media-tools.sh scripts/
RUN bash scripts/build-media-tools.sh
FROM tools AS dependencies
COPY --chown=tester:tester go.mod go.sum ./
RUN go mod download && go mod verify
COPY --chown=tester:tester frontend/package.json frontend/package-lock.json ./frontend/
RUN npm ci --prefix frontend --no-fund --no-audit
FROM dependencies AS source
COPY --chown=tester:tester cmd ./cmd
COPY --chown=tester:tester internal ./internal
COPY --chown=tester:tester static ./static
COPY --chown=tester:tester frontend ./frontend
COPY --chown=tester:tester installer ./installer
COPY --chown=tester:tester scripts ./scripts
FROM source AS test
COPY --from=media --chown=tester:tester /work/internal/mediatools/payload/ ./internal/mediatools/payload/
COPY --from=media --chown=tester:tester /work/tmp/cloudflix-media-sources.tar.gz ./tmp/cloudflix-media-sources.tar.gz
RUN mkdir -p /home/tester/.cache/go-build
CMD ["bash","scripts/test-container.sh"]

# Opt-in integration tests run the official Prowlarr .NET binary. Keep ICU
# out of the normal Cloudflix build and release layers.
FROM test AS prowlarr-test
USER root
RUN apt-get update && apt-get install -y --no-install-recommends libicu76 && rm -rf /var/lib/apt/lists/*
USER tester

FROM test AS default-test
