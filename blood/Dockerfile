# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS assets
RUN apt-get update \
    && apt-get install -y --no-install-recommends python3 \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY scripts/blood-assets scripts/
COPY blood/hearthd/native/assets.c blood/hearthd/native/
COPY blood/hearthd/assets/ blood/hearthd/assets/
RUN --network=none python3 scripts/blood-assets --output /assets.c \
    && test -s /assets.c

FROM rust:1.100.1-slim-trixie@sha256:ad7ede69a91f2774ba938f9beeb7971568f056854f269b7be7b27cfb4d72062e AS hap
RUN apt-get update \
    && apt-get install -y --no-install-recommends patch curl ca-certificates \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY scripts/blood-hap scripts/
COPY blood/hap/native/ blood/hap/native/
ARG HEARTH_HAP_TEST=0
RUN scripts/blood-hap /opt/hap

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS tools
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates clang cmake curl git libc6-dev make pkgconf libsodium-dev \
        libsqlite3-dev libevent-dev libcurl4-openssl-dev libssl-dev libmosquitto-dev \
    && rm -rf /var/lib/apt/lists/*

ARG TARGETARCH
ENV PATH="/opt/blood:${PATH}" BLOOD_CPU=generic BLOOD_PKG_CACHE=/opt/blood/pkg-cache
# Pinned from the release's SHA256SUMS.txt. Keep std-store beside the compiler.
RUN set -eu; \
    version=0.0.23; \
    case "$TARGETARCH" in \
        amd64) host=linux-x86_64; sha=22bc7b4896607dfc0d69dab91db54416b94367b81646e77d12054f682866ec9a ;; \
        arm64) host=linux-arm64; sha=d91624e00ac7560d213b17b6e0e44bd147710971a15a4fbd6985bf6efb506d7e ;; \
        *) echo "Unsupported architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    curl -fsSL "https://github.com/anomalyco/blood/releases/download/v$version/blood-$version-$host.tar.gz" -o /tmp/blood.tar.gz; \
    echo "$sha  /tmp/blood.tar.gz" | sha256sum -c -; \
    mkdir -p /opt/blood; \
    tar -xzf /tmp/blood.tar.gz -C /opt/blood; \
    rm /tmp/blood.tar.gz; \
    test -s /opt/blood/std-store/sysroot.k2; \
    blood --version

COPY scripts/blood-llhttp /opt/blood-llhttp
RUN CC=clang /opt/blood-llhttp /opt/llhttp
COPY scripts/blood-noise /opt/blood-noise
RUN CC=clang /opt/blood-noise /opt/noise
COPY --from=hap /opt/hap/lib/libhearth_hap.a /opt/hap/lib/
# Blood clears compiler search paths before invoking BLOOD_CC.
COPY --chmod=755 <<'CCWRAPPER' /opt/blood-cc
#!/bin/sh
export CPATH="/opt/llhttp/include:/opt/noise/include${CPATH:+:$CPATH}"
export LIBRARY_PATH="/opt/llhttp/lib:/opt/noise/lib:/opt/hap/lib${LIBRARY_PATH:+:$LIBRARY_PATH}"
exec /usr/bin/clang "$@"
CCWRAPPER
ENV BLOOD_CC=/opt/blood-cc

WORKDIR /src/blood
COPY blood/workspace.blood blood/package.lock ./
COPY --exclude=native/src --exclude=native/Cargo.* --exclude=native/*.patch blood/hap/ hap/
COPY blood/providerid/ providerid/
COPY blood/mqtt/ mqtt/
COPY blood/zones/ zones/
COPY blood/sdk/ sdk/
COPY blood/hearthd/package.blood hearthd/
COPY blood/hearthd/src/ hearthd/src/
COPY blood/hearthd/native/ hearthd/native/
COPY blood/transport/ transport/
COPY blood/adapters/ adapters/
RUN test -s package.lock && sha256sum package.lock > /tmp/lock.sha256 \
    && mkdir -p /opt/blood/pkg-cache \
    && blood pkg fetch && sha256sum -c /tmp/lock.sha256
COPY --from=assets /assets.c hearthd/native/assets.c
RUN --network=none blood build --release hearthd.main -o /usr/local/bin/hearthd \
    && sha256sum -c /tmp/lock.sha256

FROM tools AS check-tools
# Keep only the compiler, native libraries and locked package cache from tools;
# CI tests a fresh Git archive in /work instead of the tools source or store.
RUN rm -rf /src /usr/local/bin/hearthd \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        python3 jq tzdata \
    && rm -rf /var/lib/apt/lists/*
ENV BLOOD_CC=/opt/blood-cc \
    BLOOD_OFFLINE=1 \
    MISE_OFFLINE=1 \
    MISE_AUTO_INSTALL=false \
    MISE_TRUSTED_CONFIG_PATHS=/work
WORKDIR /work

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS fixture
RUN apt-get update \
    && apt-get install -y --no-install-recommends python3 openssl mosquitto mosquitto-clients \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /fixture
COPY blood/tests/provider_case.py blood/tests/providers.py blood/tests/household.py blood/tests/provider_journeys.py ./
COPY blood/tests/*_peer.py blood/tests/*_journey.py ./
RUN <<'EOF'
cat > /fixture/start <<'SH'
#!/bin/sh
set -eu
chmod 700 /case
chown 65532:65532 /case
# The shared symlink resolves only inside this fixture's filesystem.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=Household test CA' \
    -addext 'basicConstraints=critical,CA:TRUE' -keyout ca.key -out /case/ca.pem
openssl req -new -newkey rsa:2048 -nodes -subj '/CN=dataservice.accuweather.com' \
    -keyout server.key -out server.csr
python3 -B provider_case.py > extensions
echo 'extendedKeyUsage=serverAuth' >> extensions
openssl x509 -req -in server.csr -CA /case/ca.pem -CAkey ca.key -set_serial 1 \
    -days 1 -extfile extensions -out /case/server.pem
rm ca.key
ln -s /fixture/server.key /case/server.key
if [ "$#" -eq 0 ]; then exec python3 -u household.py; fi
exec python3 -u provider_journeys.py "$@"
SH
EOF
ENTRYPOINT ["/bin/sh", "/fixture/start"]

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS runtime
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates tzdata libsqlite3-0 libevent-core-2.1-7t64 libcurl4t64 libmosquitto1 libsodium23 \
    && rm -rf /var/lib/apt/lists/* \
    && test -s /usr/share/doc/libmosquitto1/copyright \
    && test -s /usr/share/doc/libsodium23/copyright \
    && groupadd --gid 65532 hearthd \
    && useradd --uid 65532 --gid hearthd --no-create-home hearthd
COPY --from=tools /usr/local/bin/hearthd /usr/local/bin/hearthd
COPY --from=tools /opt/llhttp/share/licenses/llhttp/ /usr/share/doc/llhttp/
COPY --from=tools /opt/noise/share/licenses/noise-c/ /usr/share/doc/noise-c/
COPY --from=hap /opt/hap/share/licenses/ /usr/share/doc/
USER hearthd
ENTRYPOINT ["/usr/local/bin/hearthd"]
