#!/bin/sh
# Inside the machine, as root: a proxy with https in front of SessionBay at the port $1, as a user would run one.
# sessionbay.test leads there, and two names do not as they should: hidden.test hides the name of the host, and
# other.test is something else.
set -eu
echo '127.0.0.1 sessionbay.test hidden.test other.test' >>/etc/hosts
cat >/etc/caddy/Caddyfile <<END
{
	local_certs
}
sessionbay.test {
	reverse_proxy 127.0.0.1:$1
}
hidden.test {
	reverse_proxy 127.0.0.1:$1 {
		header_up Host localhost:$1
	}
}
other.test {
	respond "something else"
}
END
systemctl restart caddy
# The certificates are of an authority of Caddy's own, which this machine has to trust as the world would another.
for _ in $(seq 30); do
	[ -s /var/lib/caddy/.local/share/caddy/pki/authorities/local/root.crt ] && break
	sleep 1
done
cp /var/lib/caddy/.local/share/caddy/pki/authorities/local/root.crt /usr/local/share/ca-certificates/caddy-test.crt
update-ca-certificates >/dev/null
curl -fsS -o /dev/null https://other.test/
