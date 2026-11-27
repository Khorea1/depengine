# Comparative probe image: depengine vs metapac on one disposable Linux host.
# Debian node/npm (npm 9) plus metapac built from its pinned crates.io release.
FROM rust:1-bookworm

RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      nodejs npm python3-pip pipx python3-venv ca-certificates procps \
 && rm -rf /var/lib/apt/lists/*

RUN cargo install metapac --version 0.10.3 --locked

WORKDIR /work
CMD ["bash"]
