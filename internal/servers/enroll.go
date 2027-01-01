package servers

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"

	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

// ErrEnrollmentBusy limits concurrent SSH setup attempts from the browser.
var ErrEnrollmentBusy = errors.New("another server is being added. Try again once it finishes")

var notPeerName = regexp.MustCompile(`[^0-9A-Za-z._-]+`)

// EnrollmentOptions carries a browser's choices and conversations through one SSH enrollment.
type EnrollmentOptions struct {
	Address, Name, HubName string
	UseOwnSSH              bool
	Prompt                 PromptFunc
	Review                 func(context.Context, EnrollmentReview) error
}

// EnrollmentReview is the exact change offered by the authenticated remote SessionBay.
type EnrollmentReview struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	File      string `json:"file,omitempty"`
	Line      string `json:"line,omitempty"`
	NewFile   bool   `json:"new_file,omitempty"`
	UseOwnSSH bool   `json:"use_own_ssh,omitempty"`
}

// EnrollInteractive asks for authentication as needed, then seeks approval before applying the offer.
func (h *Hub) EnrollInteractive(ctx context.Context, options EnrollmentOptions) (Status, error) {
	if !h.enrolling.TryLock() {
		return Status{}, ErrEnrollmentBusy
	}
	defer h.enrolling.Unlock()
	program, err := exec.LookPath("ssh")
	if err != nil {
		return Status{}, &Problem{Reason: ReasonNotInstalled, Text: "SSH is not installed on this SessionBay's machine"}
	}
	return h.enrollWithOptions(ctx, program, options)
}

func (h *Hub) enrollWithOptions(ctx context.Context, program string, options EnrollmentOptions) (Status, error) {
	if options.Review == nil {
		return Status{}, errors.New("SSH enrollment requires approval")
	}
	var pair Pair
	credential := store.CredentialUserSSH
	if !options.UseOwnSSH {
		var err error
		if pair, err = NewPair(); err != nil {
			return Status{}, err
		}
		credential = store.CredentialOwnKey
	}
	caller := strings.Trim(notPeerName.ReplaceAllString(options.HubName, "-"), "-")
	offer, err := askWithPrompts(ctx, program, options.Address, NewPeerID(), cmp.Or(caller[:min(len(caller), 60)], "sessionbay"), pair.Public, options.Prompt)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = offer.Close() }()
	row := store.Server{
		Key: NewKey(), ServerID: offer.Hello.ServerID, Name: cmp.Or(options.Name, offer.Hello.Name, peer.Plain(options.Address, 60)),
		Transport: store.TransportSSH, Address: options.Address, Credential: credential, BellMark: store.NoBellMark,
	}
	if err := h.checkEnrollment(offer.Hello, row); err != nil {
		return Status{}, err
	}
	review := EnrollmentReview{Name: row.Name, Address: row.Address, UseOwnSSH: options.UseOwnSSH}
	if !options.UseOwnSSH {
		review.File, review.Line, review.NewFile = offer.File, offer.Line, offer.NewFile
	}
	if err := options.Review(ctx, review); err != nil {
		return Status{}, err
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if options.UseOwnSSH {
		err = h.connectWithOwnSSH(ctx, row)
	} else {
		err = h.installEnrollmentKey(ctx, offer, row, pair)
	}
	if err != nil {
		return Status{}, err
	}
	return Status{Key: row.Key, Name: row.Name, Address: row.Address, State: Connecting, OwnSSH: options.UseOwnSSH,
		Alerts: offer.Hello.Alerts, MissingHooks: offer.Hello.MissingHooks}, nil
}

func (h *Hub) connectWithOwnSSH(ctx context.Context, row store.Server) error {
	through, err := h.cfg.Transport(row)
	if err != nil {
		return err
	}
	link, err := verifyEnrollment(ctx, through, row.ServerID)
	if err != nil {
		return err
	}
	defer func() { _ = link.Close() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.Add(row)
}

func (h *Hub) installEnrollmentKey(ctx context.Context, offer *Offer, row store.Server, pair Pair) error {
	if err := pair.Save(h.cfg.DataDir, row.Key); err != nil {
		return err
	}
	recorded, err := h.activateEnrollment(ctx, offer, row)
	if err != nil && !recorded {
		return errors.Join(err, Forget(h.cfg.DataDir, row.Key))
	}
	return err
}

func verifyEnrollment(ctx context.Context, through Transport, serverID string) (*peer.Link, error) {
	link, err := Connect(ctx, through)
	if err != nil {
		return nil, err
	}
	if link.Hello.ServerID != serverID {
		_ = link.Close()
		return nil, &Problem{Reason: ReasonOther, Text: "another SessionBay answered the test connection"}
	}
	return link, nil
}

// checkEnrollment rejects a known conflict before the remote account is changed.
// Add still checks for conflicts with enrollment through the command line.
func (h *Hub) checkEnrollment(hello peer.Hello, row store.Server) error {
	switch {
	case row.ServerID == h.cfg.SelfID:
		return ErrSelf
	case hello.Level != peer.APILevel:
		return ErrVersion
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, member := range h.members {
		if member.ServerID == row.ServerID || strings.EqualFold(member.Name, row.Name) {
			return store.ErrServerKnown
		}
	}
	return nil
}

func (h *Hub) activateEnrollment(ctx context.Context, offer *Offer, row store.Server) (recorded bool, err error) {
	through, err := h.cfg.Transport(row)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var decidingKeep bool
	defer func() {
		// Once Write has been sent, the key may be present even if the acknowledgement
		// never arrived. Ask the accept process to confirm removal when it can.
		if err != nil && !decidingKeep && offer.Undo() != nil {
			err = enrollmentCleanupFailure()
		}
	}()
	if err := offer.Write(); err != nil {
		return false, err
	}
	link, err := verifyEnrollment(ctx, through, row.ServerID)
	if err != nil {
		return false, err
	}
	defer func() { _ = link.Close() }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	h.mu.Lock()
	err = h.cfg.Ledger.AddServer(row)
	h.mu.Unlock()
	if err != nil {
		return false, err
	}
	decidingKeep = true
	return h.commitEnrollment(ctx, offer, row, link)
}

// commitEnrollment leaves a durable row before Keep and publishes it after Keep.
// If Keep was applied but its acknowledgement was lost, the verified bridge can
// revoke the authorization. A row that could not be removed stays visible with its key.
func (h *Hub) commitEnrollment(ctx context.Context, offer *Offer, row store.Server, link *peer.Link) (bool, error) {
	if err := offer.Keep(); err != nil {
		_ = offer.Close()
		revoked := leave(context.WithoutCancel(ctx), link)
		h.mu.Lock()
		removed := h.cfg.Ledger.RemoveServer(row.Key)
		if removed != nil && !errors.Is(removed, store.ErrNotFound) {
			h.publish(row)
			h.mu.Unlock()
			return true, enrollmentCleanupFailure()
		}
		h.mu.Unlock()
		if !revoked {
			return false, enrollmentCleanupFailure()
		}
		return false, err
	}
	h.mu.Lock()
	h.publish(row)
	h.mu.Unlock()
	return true, nil
}

func enrollmentCleanupFailure() error {
	return &Problem{Reason: ReasonEnrollmentCleanup, Text: "the connection failed and SessionBay could not confirm cleanup of the SSH enrollment"}
}
