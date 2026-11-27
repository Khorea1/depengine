FROM archlinux:base

RUN pacman -Sy --noconfirm --needed ca-certificates procps-ng \
 && pacman -Scc --noconfirm

WORKDIR /work
CMD ["bash"]
