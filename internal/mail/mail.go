// Package mail takes messages from one session to another and delivers each when its recipient is
// free. A message is accepted at once and waits in the ledger, so it outlasts a restart of the
// daemon and a reboot. Each is typed at most once.
package mail

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	// DefaultLife is how long a message waits unless its sender says otherwise, and MaxLife how
	// long it may.
	DefaultLife = 24 * time.Hour
	MaxLife     = 7 * 24 * time.Hour
	// keepFor is how long it can be asked what became of a message.
	keepFor = 7 * 24 * time.Hour

	passEvery = time.Second
	// A look at a busy session reads its whole transcript. The next one waits for lookPause, and
	// for lookShare times as long as the last one took.
	lookPause = 3 * time.Second
	lookShare = 20
	// maxAtOnce is how many recipients are looked at or typed to at a time.
	maxAtOnce = 4
	// A session that was just started may have its first prompt on the way.
	startSettle = 15 * time.Second
	// goneFor is how long a session has to be seen ended before its messages are given up. The
	// host may be going down, and then it comes back.
	goneFor = 30 * time.Second
	// maxBatch bounds the bodies that are delivered together, in bytes.
	maxBatch = 32 << 10
)

// Why a message waits, besides what the supervisor says of the session.
const (
	holdStarting   = "starting"
	holdRecovering = "recovering"
	holdClosed     = "closed"
	holdEnded      = "ended"
)

// words say it to people. They complete "It waits: " and "Not delivered: ".
var words = map[string]string{
	string(store.RefusedTurn):      "a turn runs",
	string(store.RefusedStopped):   "its last turn was stopped or failed, so someone has to look at it first",
	string(store.RefusedQuestion):  "it asks the user something",
	string(store.RefusedDraft):     "something is typed in its input box",
	string(store.RefusedShellMode): "its input box is in shell mode",
	string(store.RefusedScreen):    "its input box is not in sight: a dialog or a menu is open, or its terminal is scrolled up",
	string(store.RefusedBusy):      "something else is typed into it, or it is being started or stopped",
	string(store.RefusedUnchecked): "it is not known yet whether it is free",
	string(store.RefusedNotFound):  "the session was deleted",
	holdStarting:                   "it is starting",
	holdRecovering:                 "it is being reopened after a reboot",
	holdClosed:                     "a reboot closed it, and nobody has resumed it yet",
	holdEnded:                      "the session has ended",
}

// Words says a reason to people, "" for none.
func Words(reason string) string {
	if said, ok := words[reason]; ok || reason == "" {
		return said
	}
	return reason
}

// Deliver is supervisor.Supervisor's.
type Deliver func(ctx context.Context, id, text string, begin func() error) (store.MessageOutcome, store.MessageRefusal, error)

// Failure is a message that did not arrive, or may not have, and whose sender cannot be told.
type Failure struct {
	Mail store.Mail
	// To is what the user calls the recipient.
	To, Says string
}

// Config is what a Room needs.
type Config struct {
	Store   *store.Store
	Deliver Deliver
	// Ended reports that the agent of a session has ended, though its terminal may be there.
	Ended func(id string) (bool, error)
	// Alert tells the user.
	Alert func(Failure)
	Now   func() time.Time
}

// Room holds the messages that wait. It is safe for concurrent use.
type Room struct {
	cfg  Config
	work sync.WaitGroup

	mu   sync.Mutex
	busy map[string]bool      // the recipients that are looked at now
	next map[string]time.Time // when to look at a recipient again
	gone map[string]time.Time // since when a recipient is seen ended
	// pruned is when old messages were last forgotten.
	pruned time.Time
}

// New returns a Room. It does nothing until Run.
func New(cfg Config) *Room {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Room{cfg: cfg, busy: map[string]bool{}, next: map[string]time.Time{}, gone: map[string]time.Time{}}
}

// Request is a message to accept.
type Request struct {
	// ID is made by the sender; "" makes one. A message whose ID is known is not sent again.
	ID string
	To string
	// From is the sending session, "" for a program outside any.
	From string
	Text string
	Life time.Duration // 0 for DefaultLife
	// Tell has the sender told how it ended.
	Tell bool
}

var (
	// ErrInvalid means the request asks for something that cannot be.
	ErrInvalid = errors.New("invalid message")
	// ErrEnded means the recipient has ended, and does not come back by itself.
	ErrEnded = errors.New("the session has ended: resume it first")
	// ErrIDTaken means the ID belongs to another message.
	ErrIDTaken = errors.New("that id belongs to a message to or from another session")
)

func invalid(why string) error { return fmt.Errorf("%w: %s", ErrInvalid, why) }

// madeUpID is an id that a sender may choose. SessionBay's own notices quote it, so it cannot hold words.
var madeUpID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// Send accepts a message. It fails with store.ErrNotFound when there is no such recipient.
func (r *Room) Send(ctx context.Context, q Request) (store.Mail, error) {
	if q.Life == 0 {
		q.Life = DefaultLife
	}
	switch {
	case q.ID != "" && !madeUpID.MatchString(q.ID):
		return store.Mail{}, invalid("the id can have 100 letters, digits, dots, dashes and underscores, and starts with a letter or digit")
	case strings.TrimSpace(q.Text) == "":
		return store.Mail{}, invalid("it is empty")
	case q.Life < time.Second || q.Life > MaxLife:
		return store.Mail{}, invalid("it can wait between a second and 7 days")
	case q.From != "" && q.From == q.To:
		return store.Mail{}, invalid("a session cannot write to itself")
	}
	if q.ID == "" {
		q.ID = uuid.NewString()
	} else if known, err := r.cfg.Store.Mail(q.ID); err == nil {
		return sameMail(known, q)
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Mail{}, err
	}
	name := ""
	if q.From != "" {
		from, err := r.cfg.Store.GetSession(q.From)
		if errors.Is(err, store.ErrNotFound) {
			return store.Mail{}, invalid("there is no session with the sender's id")
		}
		if err != nil {
			return store.Mail{}, err
		}
		name = overview.Name(from)
	}
	to, err := r.cfg.Store.GetSession(q.To)
	if err != nil {
		return store.Mail{}, err
	}
	if to.Harness.IsShell() {
		return store.Mail{}, invalid("a shell would run it as a command")
	}
	if hold, err := r.standing(ctx, to); err != nil {
		return store.Mail{}, err
	} else if hold == holdEnded {
		return store.Mail{}, ErrEnded
	}
	m, err := r.cfg.Store.AddMail(store.Mail{ID: q.ID, Kind: store.MailMessage, Recipient: q.To, Sender: q.From, SenderName: name,
		Body: q.Text, Tell: q.Tell, ExpiresAt: r.cfg.Now().Add(q.Life)})
	if errors.Is(err, store.ErrMailKnown) { // the same request twice at once
		return sameMail(m, q)
	}
	return m, err
}

func sameMail(known store.Mail, q Request) (store.Mail, error) {
	if known.Kind != store.MailMessage || known.Recipient != q.To || known.Sender != q.From {
		return store.Mail{}, ErrIDTaken
	}
	return known, nil
}

// Cancel takes back a message of which nothing was typed yet. by is the session that asks, "" for
// the user. store.ErrMailMoved means it is too late.
func (r *Room) Cancel(ctx context.Context, id, by string) (store.Mail, error) {
	m, err := r.cfg.Store.Mail(id)
	if err != nil {
		return store.Mail{}, err
	}
	if m.State != store.MailWaiting {
		return store.Mail{}, store.ErrMailMoved
	}
	if by != "" && by == m.Sender {
		m.Tell = false // it knows
	}
	if err := r.end(ctx, []store.Mail{m}, store.MailWaiting, store.MailCancelled, ""); err != nil {
		return store.Mail{}, err
	}
	return r.cfg.Store.Mail(id)
}

// Run delivers until ctx ends. It returns once nothing is being typed any more.
func (r *Room) Run(ctx context.Context) {
	defer r.work.Wait()
	r.cutOff(ctx)
	tick := time.NewTicker(passEvery)
	defer tick.Stop()
	last := ""
	for {
		said := ""
		if err := r.pass(ctx); err != nil && ctx.Err() == nil {
			said = err.Error()
		}
		if said != "" && said != last {
			log.Printf("mail: %s", said)
		}
		last = said
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// cutOff ends what an earlier daemon was typing when it ended. Nobody knows how far it came.
func (r *Room) cutOff(ctx context.Context) {
	open, err := r.cfg.Store.OpenMail()
	if err != nil {
		log.Printf("mail: %v", err)
		return
	}
	for _, m := range open {
		if m.State != store.MailTyping {
			continue
		}
		if err := r.end(ctx, []store.Mail{m}, store.MailTyping, store.MailUnclear, ""); err != nil {
			log.Printf("mail: message %s: %v", m.ID, err)
		}
	}
}

// pass gives up what is overdue and looks at each recipient whose turn it is.
func (r *Room) pass(ctx context.Context) error {
	open, err := r.cfg.Store.OpenMail()
	if err != nil {
		return err
	}
	now := r.cfg.Now()
	var errs []error
	queues, order := map[string][]store.Mail{}, []string{}
	for _, m := range open {
		if m.State != store.MailWaiting {
			continue
		}
		if !now.Before(m.ExpiresAt) {
			// One that was claimed or cancelled a moment ago is somebody else's.
			if err := r.end(ctx, []store.Mail{m}, store.MailWaiting, store.MailExpired, m.Reason); err != nil && !errors.Is(err, store.ErrMailMoved) {
				errs = append(errs, err)
			}
			continue
		}
		if queues[m.Recipient] == nil {
			order = append(order, m.Recipient)
		}
		queues[m.Recipient] = append(queues[m.Recipient], m)
	}
	for _, to := range order {
		if ctx.Err() != nil {
			break
		}
		if !r.begin(to, now) {
			continue
		}
		r.work.Go(func() {
			started := time.Now()
			defer func() { r.finish(to, max(lookPause, lookShare*time.Since(started))) }()
			err := guard.Do("delivering mail", func() error { return r.attend(ctx, to, queues[to]) })
			if err != nil && ctx.Err() == nil {
				log.Printf("mail: to session %s: %v", to, err)
			}
		})
	}
	r.forget(queues)
	if now.Sub(r.pruned) >= time.Hour {
		r.pruned = now
		errs = append(errs, r.cfg.Store.PruneMail(now.Add(-keepFor)))
	}
	return errors.Join(errs...)
}

func (r *Room) begin(to string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy[to] || len(r.busy) >= maxAtOnce || now.Before(r.next[to]) {
		return false
	}
	r.busy[to] = true
	return true
}

func (r *Room) finish(to string, pause time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.busy, to)
	r.next[to] = r.cfg.Now().Add(pause)
}

// forget drops what is known of recipients that nothing waits for.
func (r *Room) forget(queues map[string][]store.Mail) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for to := range r.next {
		if queues[to] == nil && !r.busy[to] {
			delete(r.next, to)
			delete(r.gone, to)
		}
	}
}

// attend delivers the first messages of the queue, or notes why they wait.
func (r *Room) attend(ctx context.Context, to string, queue []store.Mail) error {
	row, err := r.cfg.Store.GetSession(to)
	if errors.Is(err, store.ErrNotFound) {
		return r.end(ctx, queue, store.MailWaiting, store.MailRefused, string(store.RefusedNotFound))
	}
	if err != nil {
		return err
	}
	hold, err := r.standing(ctx, row)
	if err != nil {
		return err
	}
	if r.goneLongEnough(to, hold == holdEnded) {
		return r.end(ctx, queue, store.MailWaiting, store.MailRefused, holdEnded)
	}
	if hold != "" {
		return r.hold(queue, hold)
	}
	batch := firstOf(queue)
	claimed := false
	var outcome store.MessageOutcome
	var why store.MessageRefusal
	err = guard.Do("typing mail", func() (err error) {
		outcome, why, err = r.cfg.Deliver(ctx, to, compose(batch), func() error {
			err := r.cfg.Store.ClaimMail(ids(batch))
			claimed = err == nil
			return err
		})
		return err
	})
	if guard.IsCrash(err) && !claimed {
		why = store.RefusedUnchecked
	}
	switch {
	case errors.Is(err, store.ErrMailMoved):
		return nil // one was cancelled: the rest go next time
	case !claimed && why == store.RefusedWithdrawn:
		return err
	case !claimed:
		if why == store.RefusedDead || why == store.RefusedNotFound {
			why = holdEnded // the next look sees it
		}
		return errors.Join(r.hold(queue, string(why)), notable(why, err))
	case outcome == store.MessageDelivered:
		return r.end(ctx, batch, store.MailTyping, store.MailDelivered, "")
	}
	return errors.Join(err, r.end(ctx, batch, store.MailTyping, store.MailUnclear, ""))
}

// notable drops the error of a check that comes back while a session starts or works.
func notable(why store.MessageRefusal, err error) error {
	if why == store.RefusedUnchecked {
		return nil // it is what the message waits for, and shown there
	}
	return err
}

func (r *Room) hold(queue []store.Mail, why string) error {
	return r.cfg.Store.HoldMail(ids(queue), why)
}

func (r *Room) goneLongEnough(to string, ended bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !ended {
		delete(r.gone, to)
		return false
	}
	if r.gone[to].IsZero() {
		r.gone[to] = r.cfg.Now()
	}
	return r.cfg.Now().Sub(r.gone[to]) >= goneFor
}

// standing is why nothing can be typed into the session, as far as the ledger knows, "" when the
// supervisor has to look.
func (r *Room) standing(ctx context.Context, row store.Session) (string, error) {
	switch row.State {
	case store.StatePending:
		return holdStarting, nil
	case store.StateStopping:
		return holdEnded, nil
	case store.StateDead:
		closed, err := r.cfg.Store.UnopenedRecoveries(ctx)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(closed, func(c store.BootRecovery) bool { return c.SessionID == row.ID })
		switch {
		case i < 0:
			return holdEnded, nil
		case closed[i].State == store.RecoveryWaiting:
			return holdRecovering, nil
		}
		return holdClosed, nil
	}
	if ended, err := r.cfg.Ended(row.ID); err != nil {
		return "", err
	} else if ended {
		return holdEnded, nil
	}
	run, err := r.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return "", err
	}
	if r.cfg.Now().Sub(run.StartedAt) < startSettle {
		return holdStarting, nil
	}
	return "", nil
}

func ids(queue []store.Mail) []string {
	out := make([]string, len(queue))
	for i, m := range queue {
		out[i] = m.ID
	}
	return out
}
