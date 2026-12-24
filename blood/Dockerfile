# syntax=docker/dockerfile:1
FROM debian:trixie-slim AS tools
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates clang curl git libc6-dev libnats-dev \
    && rm -rf /var/lib/apt/lists/*

ARG TARGETARCH
ENV PATH="/opt/blood:${PATH}" BLOOD_CC=clang BLOOD_CPU=generic
# Pinned from the release's SHA256SUMS.txt. Keep std-store beside the compiler.
RUN set -eu; \
    version=0.0.22; \
    case "$TARGETARCH" in \
        amd64) host=linux-x86_64; sha=f2189452575967f00d754e8a9c67dc6a915f9d8e8110b65514dcf52547e20b7b ;; \
        arm64) host=linux-arm64; sha=2a40114ff137097ea3910351f8859762712af567d5d4387ccf92ed15071da468 ;; \
        *) echo "Unsupported architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    curl -fsSL "https://github.com/anomalyco/blood/releases/download/v$version/blood-$version-$host.tar.gz" -o /tmp/blood.tar.gz; \
    echo "$sha  /tmp/blood.tar.gz" | sha256sum -c -; \
    mkdir -p /opt/blood; \
    tar -xzf /tmp/blood.tar.gz -C /opt/blood; \
    rm /tmp/blood.tar.gz; \
    test -s /opt/blood/std-store/sysroot.k2; \
    blood --version

FROM tools AS standalone
WORKDIR /src/sdk
COPY blood/sdk/ ./
RUN --network=none blood test --engine native && blood check && blood lint

FROM tools AS build
RUN apt-get update \
    && apt-get install -y --no-install-recommends libcurl4-openssl-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src/blood
# Require the committed lock even on a clean build.
COPY blood/workspace.blood blood/package.lock ./
COPY blood/sdk/ sdk/
COPY blood/settings/ settings/
COPY blood/transport/ transport/
COPY blood/telemetry/ telemetry/
COPY blood/companion/ companion/
COPY blood/adapters/ adapters/
RUN test -s package.lock && sha256sum package.lock > /tmp/lock.sha256 \
    && blood pkg fetch && sha256sum -c /tmp/lock.sha256
RUN --network=none mkdir /out \
    && blood build --release whatsapp.main -o /out/whatsapp \
    && blood build --release accuweather.main -o /out/accuweather \
    && sha256sum -c /tmp/lock.sha256

FROM build AS verify
RUN --network=none blood test --engine native && blood check && blood lint \
    && sha256sum -c /tmp/lock.sha256

FROM debian:trixie-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libcurl4t64 libnats3.10 \
    && rm -rf /var/lib/apt/lists/*
USER 65532:65532

FROM runtime AS whatsapp
COPY --from=build /out/whatsapp /usr/local/bin/whatsapp
ENTRYPOINT ["/usr/local/bin/whatsapp"]

FROM runtime AS accuweather
COPY --from=build /out/accuweather /usr/local/bin/accuweather
ENTRYPOINT ["/usr/local/bin/accuweather"]
