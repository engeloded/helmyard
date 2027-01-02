package daemon

import (
	"net"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/notifier"
)

func TestNtfyIsATransportOnlyWhenTurnedOn(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := &Daemon{dataDir: t.TempDir(), listeners: []net.Listener{l}}
	c := &config.Config{}
	if out, _, err := d.alerts(c, nil); err != nil || len(out) != 0 {
		t.Fatal(out, err)
	}
	c.Alerts.Ntfy = config.Ntfy{Enabled: true, Server: "http://127.0.0.1:1", Topic: "t", TokenEnv: "TEST_NTFY_TOKEN"}
	c.PublicURL = "https://yard.example"
	// With web push too, ntfy comes last.
	for _, phone := range []bool{false, true} {
		c.Alerts.Phone = phone
		out, _, err := d.alerts(c, nil)
		if err != nil || (len(out) == 2) != phone {
			t.Fatal(out, err)
		}
		if _, ok := out[len(out)-1].(*notifier.Ntfy); !ok {
			t.Fatalf("%T", out[0])
		}
	}
	// Also while ntfy is off: the variable is there all the same.
	c.Alerts.Ntfy.Enabled = false
	if names := c.Withheld(); len(names) != 1 || names[0] != "TEST_NTFY_TOKEN" {
		t.Fatal(names)
	}
}
