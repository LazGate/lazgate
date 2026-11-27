#!/bin/sh
set -eu
ssh-keygen -A
password=$(cat /lab/root-password)
printf 'root:%s\n' "$password" | chpasswd
agent=${LAZGATE_AGENT_NAME:?}
install -d -o "$agent" -g "$agent" -m 700 "/var/lib/$agent" "/etc/$agent"
if [ ! -f "/etc/$agent/config.yaml" ]; then
    install -o "$agent" -g "$agent" -m 600 /lab/agent.yaml "/etc/$agent/config.yaml"
fi
install -d -m 755 /etc/hysteria
if [ -f /lab/hysteria.yaml ] && [ ! -e /etc/hysteria/config.yaml ]; then
    install -o 10001 -g 10001 -m 640 /lab/hysteria.yaml /etc/hysteria/config.yaml
fi
if [ -f /lab/masque.toml ] && [ ! -e /etc/masque/masque.toml ]; then
    install -d -o root -g masque -m 750 /etc/masque /etc/masque/certs /var/lib/masque
    chown masque:masque /var/lib/masque
    install -o root -g masque -m 640 /lab/masque.toml /etc/masque/masque.toml
    install -o root -g masque -m 640 /lab/tls.crt /etc/masque/certs/server.crt
    install -o root -g masque -m 640 /lab/tls.key /etc/masque/certs/server.key
    install -o root -g masque -m 644 /lab/client-ca.pem /etc/masque/certs/client-ca.pem
fi
if [ -f /lab/masque.toml ]; then
    install -d -o masque -g masque -m 750 /var/lib/masque
    lab-init masque-network /etc/masque/masque.toml > /run/masque-network-install.sh
    sh /run/masque-network-install.sh
    install -m 644 /lab/laz-masque.service /etc/systemd/system/laz-masque.service
    systemctl daemon-reload
    systemctl enable laz-masque
    systemctl start --no-block laz-masque
fi
