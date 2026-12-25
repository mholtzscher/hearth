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
    && apt-get install -y --no-install-recommends libcurl4-openssl-dev libmosquitto-dev libssl-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src/blood
# Require the committed lock even on a clean build.
COPY blood/workspace.blood blood/package.lock ./
COPY blood/sdk/ sdk/
COPY blood/settings/ settings/
COPY blood/transport/ transport/
COPY blood/mqtt/ mqtt/
COPY blood/telemetry/ telemetry/
COPY blood/companion/ companion/
COPY blood/adapters/ adapters/
RUN test -s package.lock && sha256sum package.lock > /tmp/lock.sha256 \
    && blood pkg fetch && sha256sum -c /tmp/lock.sha256
RUN --network=none mkdir /out \
    && blood build --release whatsapp.main -o /out/whatsapp \
    && blood build --release discord.main -o /out/discord \
    && blood build --release accuweather.main -o /out/accuweather \
    && blood build --release ecowitt.main -o /out/ecowitt \
    && sha256sum -c /tmp/lock.sha256

FROM build AS verify
RUN --network=none blood test --engine native && blood check && blood lint \
    && sha256sum -c /tmp/lock.sha256

FROM debian:trixie-slim AS runtime-files
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libcurl4t64 libnats3.10 \
    && rm -rf /var/lib/apt/lists/*

# Resolve the non-MQTT executables on the target architecture. Keep loader paths
# as well as their multiarch destinations, even when ldd prints both on one line.
RUN --network=none --mount=type=bind,from=build,source=/out,target=/out <<'EOF'
set -eu
export LC_ALL=C
mkdir /rootfs
for binary in /out/whatsapp /out/discord /out/accuweather; do
    ldd "$binary" > /tmp/dependencies
    awk '
        /not found/ { print > "/dev/stderr"; exit 1 }
        { for (i = 1; i <= NF; i++) if ($i ~ /^\//) print $i }
    ' /tmp/dependencies > /tmp/paths
    test -s /tmp/paths
    while read -r path; do
        cp -L --parents "$path" /rootfs
    done < /tmp/paths
done

# NSS and OpenSSL also load files outside the ELF dependency graph.
cp -L --parents /usr/lib/*/libnss_dns.so.2 /usr/lib/*/libnss_files.so.2 \
    /etc/nsswitch.conf /etc/ssl/openssl.cnf /etc/ssl/certs/ca-certificates.crt \
    /usr/share/doc/*/copyright /usr/share/common-licenses/* /rootfs
mkdir -p /rootfs/usr/lib/ssl
cp -P /usr/lib/ssl/openssl.cnf /usr/lib/ssl/cert.pem /usr/lib/ssl/certs /rootfs/usr/lib/ssl/
mkdir -m 1777 /rootfs/tmp
# Keep the shared layer reproducible across independent target builds.
find /rootfs -exec touch -h -d @0 {} +
EOF

# Only Ecowitt needs MQTT. Verify its entire dependency graph against the
# shared scratch filesystem plus the files supplied by this overlay.
FROM runtime-files AS ecowitt-files
RUN apt-get update \
    && apt-get install -y --no-install-recommends libmosquitto1 \
    && rm -rf /var/lib/apt/lists/*
RUN --network=none --mount=type=bind,from=build,source=/out,target=/out <<'EOF'
set -eu
export LC_ALL=C
mkdir /overlay
ldd /out/ecowitt > /tmp/dependencies
awk '
    /not found/ { print > "/dev/stderr"; exit 1 }
    { for (i = 1; i <= NF; i++) if ($i ~ /^\//) print $i }
' /tmp/dependencies > /tmp/paths
grep -q '/libmosquitto\.so\.' /tmp/paths
while read -r path; do
    if ! test -f "/rootfs$path"; then
        cp -L --parents "$path" /overlay
    fi
done < /tmp/paths
cp -L --parents /usr/share/doc/libmosquitto1/copyright /overlay
find /overlay -exec touch -h -d @0 {} +
EOF

FROM scratch AS runtime
COPY --from=runtime-files /rootfs/ /
USER 65532:65532

FROM runtime AS ecowitt
COPY --from=ecowitt-files /overlay/ /
COPY --from=build /out/ecowitt /usr/local/bin/ecowitt
ENTRYPOINT ["/usr/local/bin/ecowitt"]

FROM runtime AS whatsapp
COPY --from=build /out/whatsapp /usr/local/bin/whatsapp
ENTRYPOINT ["/usr/local/bin/whatsapp"]

FROM runtime AS discord
COPY --from=build /out/discord /usr/local/bin/discord
ENTRYPOINT ["/usr/local/bin/discord"]

FROM runtime AS accuweather
COPY --from=build /out/accuweather /usr/local/bin/accuweather
ENTRYPOINT ["/usr/local/bin/accuweather"]
