# Comparative probe image: a real dpkg/apt manager that leaves its own package
# entry behind after a failed configure step.
#
# metapac 0.10.3 is copied from the 035 probe image so this probe does not need
# a second crates.io build. Build that image first:
#   docker build -t depengine-probe-035 docs/research/alternative-partial-failure-035
FROM debian:12

RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates dpkg-dev \
 && rm -rf /var/lib/apt/lists/*

COPY --from=depengine-probe-035:latest /usr/local/cargo/bin/metapac /usr/local/bin/metapac

WORKDIR /work
CMD ["bash"]
