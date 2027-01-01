package daemon

import (
	"context"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/photos"
	"github.com/engeloded/sessionbay/internal/remote"
)

// alerts is where alerts go: the bell in the open page, web push to the devices that
// turned it on, and ntfy. record is that of the remote access, nil for none.
func (d *Daemon) alerts(c *config.Config, record *remote.Record) (out []notifier.Transport, push api.Push, err error) {
	if c.Alerts.Browser {
		out = append(out, d.bell)
	}
	// Added last, so that the other transports keep their places in what was announced.
	defer func() {
		if err == nil && c.Alerts.Ntfy.Enabled {
			address := ""
			if record != nil {
				address = record.Origin
			}
			base := func() (string, string) {
				return config.LinkBase(c.PublicURL, c.AllowedOrigins, address, d.Addr(), d.WaitsFor())
			}
			link, from := base()
			log.Printf("daemon: ntfy is on, its links take their address from %s", from)
			if config.LeadsTo(link, d.WaitsFor()) {
				log.Printf("daemon: warning: this machine does not have that address now, and there is no other for the links of ntfy: they do not open until it is there")
			}
			out = append(out, notifier.NewNtfyAt(c.Alerts.Ntfy, func() string {
				link, _ := base()
				return link
			}))
		}
	}()
	if !c.Alerts.Phone {
		return out, nil, nil
	}
	keys, err := notifier.LoadPushKeys(filepath.Join(d.dataDir, "webpush.json"))
	if err != nil {
		return nil, nil, err
	}
	web := notifier.NewWebPush(d.webPush(c, record, keys))
	return append(out, web), web, nil
}

func (d *Daemon) webPush(c *config.Config, record *remote.Record, keys notifier.PushKeys) notifier.WebPushConfig {
	return notifier.WebPushConfig{Keys: keys, Contact: contact(remote.Origins(c.AllowedOrigins, record)), Subscriptions: d.store, HideTitles: c.Alerts.HideTitles}
}

// publicContact is who push services can ask about an installation that has no https address.
const publicContact = "https://github.com/engeloded/sessionbay"

// contact is the address that the push services are told: the app's https address, else the
// project's. They want an https or mailto address, and it plays no part in delivery.
func contact(origins []string) string {
	for _, origin := range origins {
		if strings.HasPrefix(strings.ToLower(origin), "https://") {
			return origin
		}
	}
	return publicContact
}

// undelivered puts a message that did not arrive on the bell, when its sender cannot be told.
func (d *Daemon) undelivered(bell bool) func(mail.Failure) {
	return func(f mail.Failure) {
		if !bell || !d.switches.Wants(marker.Message, "") {
			return
		}
		from := f.Mail.SenderName
		if from == "" {
			from = "a program"
		}
		ev := notifier.Event{Key: "mail|" + f.Mail.ID, Title: "A message to " + f.To + " did not arrive", Name: f.To, LedgerID: f.Mail.Recipient, Asks: marker.Message,
			Message: "The message from " + from + ": " + f.Says}
		if err := d.bell.Send(context.Background(), ev); err != nil {
			log.Printf("daemon: bell: %v", err)
		}
	}
}

// tell sends an alert that is about no session. The bell keeps each, also when it is not to alert: a
// device that logged in must leave a trace there.
func (d *Daemon) tell(bell bool) func(notifier.Event) {
	return func(ev notifier.Event) {
		if !bell {
			if err := d.bell.Send(context.Background(), ev); err != nil {
				log.Printf("daemon: bell: %v", err)
			}
		}
		d.notifier.Tell(ev)
	}
}

func (d *Daemon) photoDir() string { return filepath.Join(d.dataDir, "photos") }

func (d *Daemon) prunePhotos(now time.Time) {
	if _, err := photos.New(d.photoDir()).Prune(now.Add(-photos.KeepFor)); err != nil {
		log.Printf("daemon: old photos: %v", err)
	}
}
