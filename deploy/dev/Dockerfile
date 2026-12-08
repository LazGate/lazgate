ARG GO_IMAGE=golang:1.27.4-bookworm@sha256:4fa7c968ba93f1635670522dbb01a2c78150443e1385746924566079f36570ea
ARG NODE_IMAGE=ubuntu:24.04@sha256:73b999393d07f2bf65a40373778a44dc9a6d54ad7718d29247d8ff9413c4d6a8
FROM node:24-bookworm-slim@sha256:dc26ae92c9fb15cf6b1d63e20f0944b2efe0f115b20e00be48fb23fceb061c54 AS frontend-build
WORKDIR /src/internal/server/common/front
COPY internal/server/common/front/package*.json ./
RUN npm ci
COPY internal/server/common/front ./
COPY internal/server/admin/front /src/internal/server/admin/front
COPY internal/server/client/front /src/internal/server/client/front
COPY internal/common/country/codes.json /src/internal/common/country/codes.json
RUN npm run build

FROM ${GO_IMAGE} AS source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY generated ./generated
COPY deploy/dev/bootstrap ./deploy/dev/bootstrap
COPY deploy/dev/loadtest ./deploy/dev/loadtest
ARG DELVE_VERSION=v1.27.2
RUN go install github.com/go-delve/delve/cmd/dlv@${DELVE_VERSION}

FROM source AS server-build
COPY --from=frontend-build /src/internal/server/common/web/vue ./internal/server/common/web/vue
ARG GO_GCFLAGS=
RUN go build -gcflags="${GO_GCFLAGS}" -o /out/laz ./cmd/laz
RUN go build -o /out/lab-init ./deploy/dev/bootstrap
RUN go build -o /out/loadtest ./deploy/dev/loadtest
RUN go test -c -o /out/server-profile ./cmd/laz

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS bootstrap
COPY --from=server-build /out/lab-init /usr/local/bin/lab-init
ENTRYPOINT ["lab-init"]

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS server
RUN apt-get update && apt-get upgrade -y \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m -u 10001 appuser
COPY --from=server-build /out/laz /usr/local/bin/laz
COPY --from=source /go/bin/dlv /usr/local/bin/dlv
COPY deploy/dev/server-start.sh /usr/local/bin/server-start
RUN chmod 755 /usr/local/bin/server-start
USER appuser
WORKDIR /app
ENTRYPOINT ["server-start"]

FROM source AS hysteria-build
ARG GO_GCFLAGS=
RUN go build -gcflags="${GO_GCFLAGS}" -o /out/agent ./cmd/lazgate-hysteria-agent

FROM source AS amnezia-build
ARG GO_GCFLAGS=
RUN go build -gcflags="${GO_GCFLAGS}" -o /out/agent ./cmd/lazgate-amnezia-agent

FROM source AS masque-build
ARG GO_GCFLAGS=
RUN go build -gcflags="${GO_GCFLAGS}" -o /out/agent ./cmd/lazgate-masque-agent

FROM source AS cascade-build
RUN CGO_ENABLED=0 go build -o /out/lazgate-cascade-utils ./cmd/lazgate-cascade-utils

FROM ${GO_IMAGE} AS awg-runtime-build
ARG AWG_GO_REF=b5928efb6ca19f0153958460c3d141f04abc5c2e
ARG AWG_TOOLS_REF=ee0f0a9aa34ff0a0da4b3433b9512781cfe02843
RUN git init /awg-go && git -C /awg-go remote add origin https://github.com/amnezia-vpn/amneziawg-go.git \
    && git -C /awg-go fetch --depth 1 origin ${AWG_GO_REF} && git -C /awg-go checkout --detach FETCH_HEAD \
    && git init /awg-tools && git -C /awg-tools remote add origin https://github.com/amnezia-vpn/amneziawg-tools.git \
    && git -C /awg-tools fetch --depth 1 origin ${AWG_TOOLS_REF} && git -C /awg-tools checkout --detach FETCH_HEAD
WORKDIR /awg-go
RUN CGO_ENABLED=0 go build -o /out/amneziawg-go . \
    && make -C /awg-tools/src \
    && cp /awg-tools/src/wg /out/awg \
    && cp /awg-tools/src/wg-quick/linux.bash /out/awg-quick

FROM ${NODE_IMAGE} AS node
ENV DEBIAN_FRONTEND=noninteractive container=docker
RUN apt-get update && apt-get upgrade -y && apt-get install -y --no-install-recommends \
    systemd systemd-sysv dbus openssh-server sudo ca-certificates curl iproute2 iptables openssl \
    && rm -rf /var/lib/apt/lists/* \
    && find /etc/ssh -name 'ssh_host_*' -type f -delete \
    && mkdir -p /run/sshd /etc/ssh/sshd_config.d \
    && printf 'PermitRootLogin yes\nPasswordAuthentication yes\n' > /etc/ssh/sshd_config.d/00-lab.conf
COPY --from=source /go/bin/dlv /usr/local/bin/dlv
COPY --from=cascade-build /out/lazgate-cascade-utils /usr/local/bin/lazgate-cascade-utils
COPY deploy/dev/node-prepare.sh /usr/local/sbin/lab-node-prepare
COPY deploy/dev/agent-start.sh /usr/local/bin/agent-start
COPY deploy/dev/systemd/lab-prepare.service /etc/systemd/system/
COPY deploy/dev/systemd/agent.service.in /usr/local/lib/lazgate-dev/agent.service.in
RUN chmod 755 /usr/local/sbin/lab-node-prepare /usr/local/bin/agent-start \
    && systemctl enable ssh lab-prepare
STOPSIGNAL SIGRTMIN+3
ENTRYPOINT ["/sbin/init"]

FROM node AS hysteria
ENV LAZGATE_AGENT_NAME=lazgate-hysteria-agent
RUN groupadd -g 10001 "$LAZGATE_AGENT_NAME" \
    && printf 'LAZGATE_AGENT_NAME=%s\n' "$LAZGATE_AGENT_NAME" > /etc/lazgate-dev.env \
    && useradd -m -u 10001 -g "$LAZGATE_AGENT_NAME" -s /bin/bash "$LAZGATE_AGENT_NAME" \
    && sed "s/@AGENT@/$LAZGATE_AGENT_NAME/g" /usr/local/lib/lazgate-dev/agent.service.in > "/etc/systemd/system/$LAZGATE_AGENT_NAME.service" \
    && systemctl enable "$LAZGATE_AGENT_NAME"
COPY deploy/dev/systemd/hysteria-server.service /etc/systemd/system/
ARG TARGETARCH
ARG HYSTERIA_VERSION=2.0.0+hy.2.14.0
RUN arch="${TARGETARCH:-$(dpkg --print-architecture)}" \
    && curl -fSL --retry 3 "https://github.com/ro-gri/laz-hysteria/releases/download/app/v${HYSTERIA_VERSION}/hysteria-linux-${arch}" -o /usr/local/bin/hysteria \
    && chmod 755 /usr/local/bin/hysteria \
    && systemctl enable hysteria-server \
    && install -d -o root -g root -m 755 /var/lib/lazgate-hysteria-files \
    && printf 'lazgate-hysteria-agent ALL=(root) NOPASSWD: /usr/bin/systemctl *, /usr/bin/journalctl *, /usr/bin/cp *, /usr/bin/install *, /usr/bin/cat /etc/hysteria/*, /usr/bin/cat /lab/tls.crt, /usr/bin/mv -f /etc/hysteria/.lazgate-config-pending /etc/hysteria/config.yaml, /usr/bin/rm -f /etc/hysteria/config.yaml.lazgate-settings-previous, /usr/bin/rm -rf /var/lib/lazgate-hysteria-files/*\n' > /etc/sudoers.d/lazgate-hysteria-agent \
    && chmod 440 /etc/sudoers.d/lazgate-hysteria-agent
COPY --from=hysteria-build /out/agent /usr/local/bin/lazgate-hysteria-agent

FROM node AS amnezia
ENV LAZGATE_AGENT_NAME=lazgate-amnezia-agent
RUN apt-get update && apt-get install -y --no-install-recommends ipset && rm -rf /var/lib/apt/lists/*
COPY deploy/dev/systemd/lab-awg.service /etc/systemd/system/
RUN groupadd -g 10001 "$LAZGATE_AGENT_NAME" \
    && printf 'LAZGATE_AGENT_NAME=%s\n' "$LAZGATE_AGENT_NAME" > /etc/lazgate-dev.env \
    && useradd -m -u 10001 -g "$LAZGATE_AGENT_NAME" -s /bin/bash "$LAZGATE_AGENT_NAME" \
    && mkdir -p /usr/local/lib/lazgate-dev \
    && sed "s/@AGENT@/$LAZGATE_AGENT_NAME/g" /usr/local/lib/lazgate-dev/agent.service.in > "/etc/systemd/system/$LAZGATE_AGENT_NAME.service" \
    && printf 'lazgate-amnezia-agent ALL=(root) NOPASSWD: ALL\n' > /etc/sudoers.d/lazgate-amnezia-agent \
    && chmod 440 /etc/sudoers.d/lazgate-amnezia-agent \
    && systemctl enable lab-awg "$LAZGATE_AGENT_NAME"
COPY deploy/dev/awg-start.sh /usr/local/lib/lazgate-dev/awg-start.sh
COPY --from=awg-runtime-build /out/ /usr/local/bin/
RUN chmod 755 /usr/local/lib/lazgate-dev/awg-start.sh /usr/local/bin/awg-quick
COPY --from=amnezia-build /out/agent /usr/local/bin/lazgate-amnezia-agent

FROM node AS masque
ENV LAZGATE_AGENT_NAME=lazgate-masque-agent
RUN groupadd -g 10001 "$LAZGATE_AGENT_NAME" \
    && useradd -m -u 10001 -g "$LAZGATE_AGENT_NAME" -s /bin/bash "$LAZGATE_AGENT_NAME" \
    && useradd --system --home-dir /var/lib/masque --shell /usr/sbin/nologin masque \
    && usermod -a -G masque "$LAZGATE_AGENT_NAME" \
    && printf 'LAZGATE_AGENT_NAME=%s\n' "$LAZGATE_AGENT_NAME" > /etc/lazgate-dev.env \
    && sed "s/@AGENT@/$LAZGATE_AGENT_NAME/g" /usr/local/lib/lazgate-dev/agent.service.in > "/etc/systemd/system/$LAZGATE_AGENT_NAME.service" \
    && printf 'lazgate-masque-agent ALL=(root) NOPASSWD: ALL\n' > /etc/sudoers.d/lazgate-masque-agent \
    && chmod 440 /etc/sudoers.d/lazgate-masque-agent \
    && systemctl enable "$LAZGATE_AGENT_NAME"
ARG MASQUE_VERSION=v0.1.0+masque.0.15.0
RUN case "$(dpkg --print-architecture)" in amd64) arch=x86_64;; arm64) arch=aarch64;; *) exit 1;; esac \
    && name="laz-masque-server-${MASQUE_VERSION}-linux-$arch" \
    && base="https://github.com/ro-gri/laz-masque-server/releases/download/${MASQUE_VERSION}" \
    && curl -fSL --retry 3 "$base/$name.tar.gz" -o /tmp/masque.tar.gz \
    && curl -fSL --retry 3 "$base/$name.tar.gz.sha256" -o /tmp/masque.sha256 \
    && expected="$(awk 'NR==1 {print $1}' /tmp/masque.sha256)" \
    && printf '%s  /tmp/masque.tar.gz\n' "$expected" | sha256sum -c - \
    && tar -xzf /tmp/masque.tar.gz -C /tmp "$name/bin/laz-masque-server" "$name/bin/laz-masque-probe" \
    && install -m 755 /tmp/"$name"/bin/* /usr/local/bin/ \
    && rm -rf /tmp/masque.* /tmp/"$name"
COPY --from=masque-build /out/agent /usr/local/bin/lazgate-masque-agent
COPY --from=server-build /out/lab-init /usr/local/bin/lab-init

FROM server AS loadtest
USER root
COPY --from=server-build /out/lab-init /usr/local/bin/lab-init
COPY --from=server-build /out/loadtest /usr/local/bin/loadtest
COPY --from=server-build /out/server-profile /usr/local/bin/server-profile
ENTRYPOINT ["loadtest"]

FROM node AS target
RUN systemctl disable lab-prepare
COPY deploy/dev/target-start.sh /usr/local/bin/target-start
RUN chmod 755 /usr/local/bin/target-start
ENTRYPOINT ["target-start"]

FROM python:3.15-alpine@sha256:0f9552bb28711333da16915ec146f5e6bb44a7fdac9ced15dc17c2e0206346dd AS artifacts
WORKDIR /srv
COPY --from=hysteria-build /out/agent ./lazgate-hysteria-agent
COPY --from=amnezia-build /out/agent ./lazgate-amnezia-agent
COPY --from=masque-build /out/agent ./lazgate-masque-agent
COPY --from=cascade-build /out/lazgate-cascade-utils ./lazgate-cascade-utils
RUN case "$(uname -m)" in x86_64) arch=amd64;; aarch64) arch=arm64;; *) exit 1;; esac \
    && for file in lazgate-*; do mv "$file" "$file-linux-$arch"; done \
    && sha256sum lazgate-* > checksums.txt
USER 10001
CMD ["python", "-m", "http.server", "8080", "--bind", "0.0.0.0"]
