package daemon

import (
	"context"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/api"
	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/mail"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/photos"
)

// alerts is where alerts go: the bell in the open page, web push to the devices that
// turned it on, and ntfy. When the configuration asks for push and it cannot be had, off says why.
func (d *Daemon) alerts(c *config.Config) (out []notifier.Transport, push api.Push, off string, err error) {
	if c.Alerts.Browser {
		out = append(out, d.bell)
	}
	// Added last, so that the other transports keep their places in what was announced.
	defer func() {
		if err == nil && c.Alerts.Ntfy.Enabled {
			base, from := config.LinkBase(c.PublicURL, c.AllowedOrigins, d.Addr())
			log.Printf("daemon: ntfy is on, its links take their address from %s", from)
			out = append(out, notifier.NewNtfy(c.Alerts.Ntfy, base))
		}
	}()
	if !c.Alerts.Phone {
		return out, nil, "", nil
	}
	keys, err := notifier.LoadPushKeys(filepath.Join(d.dataDir, "webpush.json"))
	if err != nil {
		return nil, nil, "", err
	}
	// Push services ask for a contact, and a device needs https for push anyway.
	contact := ""
	for _, origin := range c.AllowedOrigins {
		if strings.HasPrefix(strings.ToLower(origin), "https://") {
			contact = origin
			break
		}
	}
	if contact == "" {
		return out, nil, "Push is off: add the https address of this app to allowed_origins.", nil
	}
	web := notifier.NewWebPush(notifier.WebPushConfig{Keys: keys, Contact: contact, Subscriptions: d.store, HideTitles: c.Alerts.HideTitles})
	return append(out, web), web, "", nil
}

// undelivered puts a message that did not arrive on the bell, when its sender cannot be told.
func (d *Daemon) undelivered(bell bool) func(mail.Failure) {
	return func(f mail.Failure) {
		if !bell {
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

func (d *Daemon) photoDir() string { return filepath.Join(d.dataDir, "photos") }

func (d *Daemon) prunePhotos(now time.Time) {
	if _, err := photos.New(d.photoDir()).Prune(now.Add(-photos.KeepFor)); err != nil {
		log.Printf("daemon: old photos: %v", err)
	}
}
