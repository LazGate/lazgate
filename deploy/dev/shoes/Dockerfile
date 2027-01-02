FROM lazgate-dev-masque-install-target:latest
RUN apt-get update && apt-get install -y --no-install-recommends ufw nftables && rm -rf /var/lib/apt/lists/*
# The group recovery tests launch /sbin/init directly. Do not register any
# interpreters in the parent Docker VM's shared binfmt_misc filesystem.
RUN systemctl mask systemd-binfmt.service proc-sys-fs-binfmt_misc.automount
