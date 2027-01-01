#!/bin/bash
# prepare.sh laptop|server, as root in a new container: what a server that SessionBay is installed on has, and
# for the laptop Chromium too. The port of SessionBay is closed to the network before anything can listen there.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
for _ in $(seq 60); do getent hosts deb.debian.org >/dev/null 2>&1 && break; sleep 1; done
apt-get -q update
apt-get -qy install nftables
cat >/etc/nftables.conf <<'N'
#!/usr/sbin/nft -f
flush ruleset
table inet e2e {
    chain input {
        type filter hook input priority 0; policy accept;
        iif "lo" accept
        include "/etc/nftables.d/*.nft"
        tcp dport 7171-7575 drop
    }
}
N
mkdir -p /etc/nftables.d
systemctl enable nftables
systemctl restart nftables
apt-get -qy install tmux curl python3 openssh-server openssh-client sudo polkitd dbus-user-session git iproute2 login passwd
[ "$1" != laptop ] || apt-get -qy install chromium chromium-driver python3-selenium
# One sshd for all the time, also where the system would start one for each connection.
systemctl disable --now ssh.socket 2>/dev/null || true
systemctl enable --now ssh.service

chmod 755 /opt/test/as
for agent in claude codex; do
    printf '#!/bin/sh\nexec /usr/bin/python3 /opt/test/asking.py %s "$@"\n' $agent >/usr/local/bin/$agent
    chmod 755 /usr/local/bin/$agent
done
cat >/etc/systemd/system/e2e-releases.service <<'U'
[Service]
ExecStart=/usr/bin/python3 /opt/test/releases.py
DynamicUser=yes
[Install]
WantedBy=multi-user.target
U
systemctl enable --now e2e-releases
echo SESSIONBAY_RELEASES_URL=http://127.0.0.1:8000 >>/etc/environment
apt-get clean
