package notifier

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	pushTimeout = 10 * time.Second
	// pushTTL is how long a push service keeps an alert for a device that is off. An older
	// question is stale.
	pushTTL = 24 * 60 * 60
	// maxTitle and maxFolder bound, with maxPrompt, a pop-up's text in runes: a push service
	// takes 4096 bytes, and JSON can make six of one.
	maxTitle  = 100
	maxFolder = 150
)

// Subscriptions are the devices that asked for alerts; the ledger keeps them.
type Subscriptions interface {
	PushSubscriptions() ([]store.PushSubscription, error)
	DropPushSubscription(endpoint string) error
}

// PushKeys identify this installation to the push services (VAPID).
type PushKeys struct {
	Public  string `json:"public_key"`
	Private string `json:"private_key"`
}

// LoadPushKeys reads the keys from path, and makes them when there are none. New keys end all
// subscriptions, so a file that cannot be read is an error and is not replaced.
func LoadPushKeys(path string) (PushKeys, error) {
	var keys PushKeys
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(raw, &keys); err != nil || keys.Public == "" || keys.Private == "" {
			return PushKeys{}, fmt.Errorf("notifier: %s holds no push keys", filepath.Base(path))
		}
		return keys, os.Chmod(path, 0o600)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return keys, fmt.Errorf("notifier: push keys: %w", err)
	}
	if keys.Private, keys.Public, err = webpush.GenerateVAPIDKeys(); err != nil {
		return keys, fmt.Errorf("notifier: push keys: %w", err)
	}
	if raw, err = json.Marshal(keys); err != nil {
		return keys, fmt.Errorf("notifier: push keys: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".webpush-*") // mode 0600
	if err != nil {
		return keys, fmt.Errorf("notifier: push keys: %w", err)
	}
	defer os.Remove(temp.Name()) // finds nothing once the file has its name
	_, err = temp.Write(raw)
	if err = errors.Join(err, temp.Close()); err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		return keys, fmt.Errorf("notifier: push keys: %w", err)
	}
	return keys, nil
}

// WebPushConfig is what a WebPush needs.
type WebPushConfig struct {
	Keys PushKeys
	// Contact is the https address that push services can ask.
	Contact       string
	Subscriptions Subscriptions
	// HideTitles keeps what the session and the user wrote out of the alert.
	HideTitles bool
	// Client is set by tests only. The zero value refuses addresses that are not public.
	Client *http.Client
}

// WebPush is the Transport to the devices that subscribed.
type WebPush struct {
	cfg WebPushConfig
	// failed is why the last alert to a destination did not arrive. A restart forgets it.
	failed *sync.Map
}

// NewWebPush returns the transport.
func NewWebPush(cfg WebPushConfig) *WebPush {
	if cfg.Client == nil {
		cfg.Client = publicClient()
	}
	return &WebPush{cfg: cfg, failed: &sync.Map{}}
}

// PublicKey is what a browser subscribes with.
func (w *WebPush) PublicKey() string { return w.cfg.Keys.Public }

// Contact is whom the push services are told to ask.
func (w *WebPush) Contact() string { return w.cfg.Contact }

// destination names a device without telling its endpoint, which is a secret.
func destination(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:8])
}

// Destinations lists the subscribed devices.
func (w *WebPush) Destinations() []string {
	subs, err := w.cfg.Subscriptions.PushSubscriptions()
	if err != nil {
		// One that is not there stands for the list, so that the alert is tried again.
		return []string{""}
	}
	out := make([]string, len(subs))
	for i, sub := range subs {
		out[i] = destination(sub.Endpoint)
	}
	return out
}

// Send pushes ev to every device.
func (w *WebPush) Send(ctx context.Context, ev Event) error {
	var errs []error
	for _, d := range w.Destinations() {
		errs = append(errs, w.SendTo(ctx, d, ev))
	}
	return errors.Join(errs...)
}

// SendTo pushes ev to one device. One that unsubscribed, or that the push service reports
// gone, needs no retry. No error names the endpoint.
func (w *WebPush) SendTo(ctx context.Context, to string, ev Event) error {
	if to == "" {
		return errors.New("push: the devices cannot be read")
	}
	subs, err := w.cfg.Subscriptions.PushSubscriptions()
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if destination(sub.Endpoint) == to {
			return w.push(ctx, sub, ev)
		}
	}
	return nil
}

// Test sends a test alert to the device that subscribed with endpoint. No error names it.
func (w *WebPush) Test(ctx context.Context, endpoint string) error {
	subs, err := w.cfg.Subscriptions.PushSubscriptions()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(subs, func(s store.PushSubscription) bool { return s.Endpoint == endpoint })
	if i < 0 {
		return errors.New("this device is not subscribed: turn push off and on again")
	}
	// The words are ours, so there is nothing to hide.
	plain := *w
	plain.cfg.HideTitles = false
	if err := plain.push(ctx, subs[i], Event{Title: "SessionBay", Message: "Push works on this device."}); err != nil {
		return err
	}
	// The service says that a device is gone by dropping it, which push does not report.
	if !slices.Contains(w.Destinations(), destination(endpoint)) {
		return errors.New("the push service no longer knows this device: turn push off and on again")
	}
	return nil
}

// LastError says why the last alert to endpoint did not arrive, "" when it did or none was sent.
func (w *WebPush) LastError(endpoint string) string {
	why, _ := w.failed.Load(destination(endpoint))
	text, _ := why.(string)
	return text
}

// reasonWord is the one word in which a push service says what it refused. Anything longer
// could quote the endpoint.
var reasonWord = regexp.MustCompile(`^[A-Za-z]{1,40}$`)

func refusal(answer *http.Response) string {
	said := fmt.Sprintf("the push service answered %d", answer.StatusCode)
	var body struct {
		Reason string `json:"reason"`
	}
	if json.NewDecoder(io.LimitReader(answer.Body, 1024)).Decode(&body) == nil && reasonWord.MatchString(body.Reason) {
		said += " (" + body.Reason + ")"
	}
	return said
}

// sessionRef is what the pages call the event's session.
func sessionRef(ev Event) string {
	if ev.LedgerID == "" || ev.Server == "" {
		return ev.LedgerID
	}
	return ev.Server + "~" + ev.LedgerID
}

// titleOf is the title in one line, with the name of another server at its end, which is not cut off.
func titleOf(ev Event) string {
	end := ""
	if ev.ServerName != "" {
		end = " · " + Plain(ev.ServerName, maxTitle/2)
	}
	return Plain(ev.Title, maxTitle-len([]rune(end))) + end
}

// deepLink is the path of the alert's session or of the list of devices, "" for one the app has no page of.
func deepLink(ev Event) string {
	if ev.Page != "" {
		return ev.Page
	}
	if ev.Asks == NewDevice {
		return devicePage
	}
	if ev.LedgerID == "" {
		return ""
	}
	link := "/sessions/" + url.PathEscape(sessionRef(ev))
	if ev.Asks != marker.Message && ev.Asks != Limited && !ev.InTerminal {
		link += "?view=chat"
	}
	return link
}

// oneLine is text in one line of at most limit runes.
func oneLine(text string, limit int) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	if len(line) > limit {
		return string(line[:limit]) + "…"
	}
	return string(line)
}

// payload is what the service worker shows: what the bell's entry shows, the folder under it.
func (w *WebPush) payload(ev Event) ([]byte, error) {
	if w.cfg.HideTitles {
		ev = ev.Public()
	}
	link := cmp.Or(deepLink(ev), "/")
	body := oneLine(cmp.Or(ev.Prompt, ev.Message), maxPrompt)
	if folder := []rune(ev.Cwd); len(folder) > maxFolder {
		body += "\n…" + string(folder[len(folder)-maxFolder:]) // its end names it
	} else if len(folder) > 0 {
		body += "\n" + ev.Cwd
	}
	said := map[string]string{
		"title": titleOf(ev), "body": body, "edge": ev.edge(), "ledger_id": sessionRef(ev),
		"session_id": ev.SessionID, "deep_link": link,
	}
	// Without a session the service worker would let every such alert replace the one before.
	if ev.About != "" {
		said["tag"] = ev.About
	}
	if ev.Asks == NewDevice {
		said["tag"] = ev.Key // one must not take the place of another
	}
	return json.Marshal(said)
}

func (w *WebPush) push(ctx context.Context, sub store.PushSubscription, ev Event) (failure error) {
	defer func() {
		if failure == nil {
			w.failed.Delete(destination(sub.Endpoint))
		} else {
			w.failed.Store(destination(sub.Endpoint), strings.TrimPrefix(failure.Error(), "push: "))
		}
	}()
	body, err := w.payload(ev)
	if err != nil {
		return fmt.Errorf("push: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	answer, err := webpush.SendNotificationWithContext(ctx, body,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{
			HTTPClient: w.cfg.Client, Subscriber: w.cfg.Contact, TTL: pushTTL, Urgency: webpush.UrgencyHigh,
			VAPIDPublicKey: w.cfg.Keys.Public, VAPIDPrivateKey: w.cfg.Keys.Private,
		})
	if err != nil {
		return errors.New("push: " + cause(err))
	}
	defer answer.Body.Close()
	switch {
	case answer.StatusCode >= 200 && answer.StatusCode < 300:
		return nil
	case answer.StatusCode == http.StatusGone || answer.StatusCode == http.StatusNotFound:
		return w.cfg.Subscriptions.DropPushSubscription(sub.Endpoint)
	}
	return errors.New("push: " + refusal(answer))
}

// cause says why a send failed, in fixed words: the client's own errors quote the endpoint.
func cause(err error) string {
	var sent *url.Error
	switch {
	case errors.Is(err, ErrPrivateAddress):
		return "the endpoint's address is not a public one"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &sent) && sent.Timeout():
		return "the push service did not answer in time"
	case errors.As(err, &sent):
		return "the push service cannot be reached"
	}
	return "the subscription's keys or endpoint cannot be used"
}
