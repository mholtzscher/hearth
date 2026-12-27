FROM python:3.12-slim-bookworm@sha256:632b142d1919e68b62ff253ce73cec78dc0ea7ae7809f096f50e36311ac3d0b2 AS base
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PIP_NO_CACHE_DIR=1 \
    PIP_INDEX_URL=https://pypi.org/simple SOURCE_DATE_EPOCH=1704067200

FROM base AS wheels
WORKDIR /build
COPY bootstrap.txt source.txt ./
# aiohomekit requires one source-only distribution. Verify its wheel again below.
RUN python -m venv /tmp/tools && \
    /tmp/tools/bin/pip install --only-binary=:all: --require-hashes -r bootstrap.txt && \
    /tmp/tools/bin/pip wheel --no-deps --no-build-isolation --require-hashes -r source.txt --wheel-dir /tmp/dist
COPY requirements.txt ./
RUN python -m pip download --only-binary=:all: --require-hashes --find-links=/tmp/dist \
    -r requirements.txt --dest /wheels

FROM base AS schema
WORKDIR /build
COPY generate.txt ./
RUN python -m pip install --only-binary=:all: --require-hashes -r generate.txt
# Unmodified adapters/esphome/provider/nativeapi/proto copies from
# https://github.com/esphome/esphome/tree/2026.10.2/esphome/components/api
# Native API 1.19; MIT for non-C++ files under the retained ESPHome LICENSE.
COPY proto/api.proto proto/api_options.proto proto/LICENSE ./proto/
RUN --network=none mkdir /generated && python -m grpc_tools.protoc -Iproto \
    --python_out=/generated proto/api_options.proto proto/api.proto

FROM base
WORKDIR /opt/peers
RUN --network=none --mount=type=bind,from=wheels,source=/wheels,target=/wheels \
    --mount=type=bind,source=requirements.txt,target=/requirements.txt \
    python -m pip install --only-binary=:all: --require-hashes --no-index \
    --find-links=/wheels -r /requirements.txt && python -m pip check
COPY --from=schema /generated/ ./
COPY --from=schema /build/proto/LICENSE ./ESPHome-LICENSE
ENV PYTHONPATH=/opt/peers
# The household startup script uses Bookworm's openssl for its local test CA.
RUN --network=none command -v openssl
USER 65532:65532
RUN --network=none python -c 'from importlib.metadata import version; from aiohomekit.controller.ip.discovery import IpDiscovery; from zeroconf.asyncio import AsyncServiceBrowser, AsyncServiceInfo, AsyncZeroconf; assert version("aiohomekit") == "4.0.1" and version("zeroconf") == "0.154.1"'
RUN --network=none python -c 'from aiohomekit.controller.ip.controller import IpController; from noise.connection import NoiseConnection; import api_pb2, api_options_pb2; assert api_pb2.HelloRequest.DESCRIPTOR.GetOptions().Extensions[api_options_pb2.id] == 1'
