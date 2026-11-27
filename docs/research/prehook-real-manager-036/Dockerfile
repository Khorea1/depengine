# Real npm 9.2.0 (node 18) for the before-hook + adapter-failure probe.
FROM node:18-bookworm

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates procps \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /work
CMD ["bash"]
