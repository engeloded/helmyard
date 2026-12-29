package servers

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"

	"github.com/engeloded/helmyard/internal/peer"
	"github.com/engeloded/helmyard/internal/store"
)

// ErrEnrollmentBusy limits concurrent SSH setup attempts from the browser.
var ErrEnrollmentBusy = errors.New("another server is being added. Try again once it finishes")

var notPeerName = regexp.MustCompile(`[^0-9A-Za-z._-]+`)

// Enroll adds a server after the browser has approved installing a restricted key there.
// An optional password is used for the first login only. The ongoing link uses its own key.
func (h *Hub) Enroll(ctx context.Context, address, name, hubName string, password []byte) (Status, error) {
	if !h.enrolling.TryLock() {
		return Status{}, ErrEnrollmentBusy
	}
	defer h.enrolling.Unlock()
	program, err := exec.LookPath("ssh")
	if err != nil {
		return Status{}, &Problem{Reason: ReasonNotInstalled, Text: "SSH is not installed on this Helmyard's machine"}
	}
	return h.enroll(ctx, program, address, name, hubName, password)
}

func (h *Hub) enroll(ctx context.Context, program, address, name, hubName string, password []byte) (Status, error) {
	pair, err := NewPair()
	if err != nil {
		return Status{}, err
	}
	caller := strings.Trim(notPeerName.ReplaceAllString(hubName, "-"), "-")
	offer, err := askInBackground(ctx, program, address, NewPeerID(), cmp.Or(caller[:min(len(caller), 60)], "helmyard"), pair.Public, password)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = offer.Close() }()
	row := store.Server{
		Key: NewKey(), ServerID: offer.Hello.ServerID, Name: cmp.Or(name, offer.Hello.Name, peer.Plain(address, 60)),
		Transport: store.TransportSSH, Address: address, Credential: store.CredentialOwnKey, BellMark: store.NoBellMark,
	}
	if err := h.checkEnrollment(offer.Hello, row); err != nil {
		return Status{}, err
	}
	if err := pair.Save(h.cfg.DataDir, row.Key); err != nil {
		return Status{}, err
	}
	recorded, err := h.activateEnrollment(ctx, offer, row)
	if err != nil {
		if !recorded {
			err = errors.Join(err, Forget(h.cfg.DataDir, row.Key))
		}
		return Status{}, err
	}
	return Status{Key: row.Key, Name: row.Name, Address: row.Address, State: Connecting}, nil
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
	link, err := Connect(ctx, through)
	if err != nil {
		return false, err
	}
	defer func() { _ = link.Close() }()
	if link.Hello.ServerID != row.ServerID {
		return false, &Problem{Reason: ReasonOther, Text: "another Helmyard answered the test connection"}
	}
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
	return &Problem{Reason: ReasonEnrollmentCleanup, Text: "the connection failed and Helmyard could not confirm cleanup of the SSH enrollment"}
}
