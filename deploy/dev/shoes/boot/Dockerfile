FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends linux-image-arm64 initramfs-tools systemd-sysv dbus python3 iproute2 ethtool procps e2fsprogs udev && rm -rf /var/lib/apt/lists/* && ls /boot
RUN mkdir /guest && tar -C / --exclude=proc --exclude=dev --exclude=sys --exclude=guest --exclude=run -cf - bin sbin lib etc usr var boot root tmp home opt mnt media srv | tar -xf - -C /guest
RUN apt-get update && apt-get install -y --no-install-recommends qemu-system-arm && rm -rf /var/lib/apt/lists/*
