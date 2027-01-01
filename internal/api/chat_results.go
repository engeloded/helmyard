package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/supervisor"
)

// keepResults is how long a result waits for a page that never came back.
const keepResults = 7 * 24 * time.Hour

// chatResults keeps what came of taking messages back until the page has it: they are in no
// queue any more, and a page can lose its connection before the answer. It is a private directory
// with one file for each request, which is there before the first key is pressed.
type chatResults struct {
	dir     string
	mu      sync.Mutex
	running map[string]chan struct{}
}

// errBegun says that the daemon ended before it knew what came of the request.
var errBegun = errors.New("api: the request was begun, and its result is not known")

func (c *chatResults) path(sessionID, id string) string {
	sum := sha256.Sum256([]byte(sessionID + "\x00" + id))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".json")
}

// once does what the request asks for, unless that was done, and returns its result. act learns
// whether that can be kept.
func (c *chatResults) once(ctx context.Context, sessionID, id string, act func(kept bool) (map[string]any, error)) ([]byte, error) {
	path := c.path(sessionID, id)
	c.mu.Lock()
	if _, busy := c.running[path]; busy {
		c.mu.Unlock()
		return c.wait(ctx, sessionID, id)
	}
	result, err := readResult(path)
	if err == nil || errors.Is(err, errBegun) {
		c.mu.Unlock()
		return result, err
	}
	kept := errors.Is(err, fs.ErrNotExist)
	done := make(chan struct{})
	if c.running == nil {
		c.running = map[string]chan struct{}{}
	}
	c.running[path] = done
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.running, path)
		c.mu.Unlock()
		close(done)
	}()

	c.prune(time.Now().Add(-keepResults))
	if kept {
		err = c.write(path, nil)
		kept = err == nil
	}
	if !kept {
		log.Printf("chat: the result of a request cannot be stored: %v", err)
	}
	body, err := act(kept)
	if err == nil {
		result, err = json.Marshal(body)
	}
	if err != nil {
		return nil, errors.Join(err, c.forget(sessionID, id))
	}
	if !kept {
		return result, nil
	}
	if err := c.write(path, result); err != nil {
		log.Printf("chat: the result of a request was not stored: %v", err) // this answer still has it
	}
	return result, nil
}

// wait returns the result of a request, fs.ErrNotExist when there was none.
func (c *chatResults) wait(ctx context.Context, sessionID, id string) ([]byte, error) {
	path := c.path(sessionID, id)
	c.mu.Lock()
	done := c.running[path]
	c.mu.Unlock()
	if done != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
	return readResult(path)
}

func (c *chatResults) forget(sessionID, id string) error {
	if err := os.Remove(c.path(sessionID, id)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func readResult(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) == 0 {
		return nil, errBegun
	}
	return raw, err
}

// write puts the whole result at the path, or changes nothing.
func (c *chatResults) write(path string, result []byte) error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return fmt.Errorf("api: chat results: %w", err)
	}
	temp, err := os.CreateTemp(c.dir, ".result-*") // mode 0600
	if err != nil {
		return fmt.Errorf("api: chat results: %w", err)
	}
	defer os.Remove(temp.Name()) // finds nothing once the file has its name
	_, err = temp.Write(result)
	if err = errors.Join(err, temp.Close()); err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("api: chat results: %w", err)
	}
	return nil
}

func (c *chatResults) prune(before time.Time) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return // there is none yet
	}
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.ModTime().Before(before) {
			if err := os.Remove(filepath.Join(c.dir, entry.Name())); err != nil {
				log.Printf("chat: an old result was not deleted: %v", err)
			}
		}
	}
}

// answerOnce answers a request with its result, also one that comes again.
func (s *Server) answerOnce(w http.ResponseWriter, r *http.Request, id string, act func(kept bool) (map[string]any, error)) {
	result, err := s.results.once(r.Context(), r.PathValue("id"), id, act)
	s.writeResult(w, result, err)
}

func (s *Server) writeResult(w http.ResponseWriter, result []byte, err error) {
	switch {
	case errors.Is(err, errBegun):
		writeJSON(w, http.StatusOK, map[string]any{"outcome": "unconfirmed", "returned": []chatMessage{}, "lost": true})
	case err != nil:
		writeWriterError(w, err)
	default:
		writeJSON(w, http.StatusOK, json.RawMessage(result))
	}
}

// chatResult answers GET /sessions/{id}/chat/results/{request}.
func (s *Server) chatResult(w http.ResponseWriter, r *http.Request) {
	result, err := s.results.wait(r.Context(), r.PathValue("id"), r.PathValue("request"))
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, http.StatusNotFound, apiError{Error: "no such request"})
		return
	}
	s.writeResult(w, result, err)
}

// chatResultSeen answers DELETE /sessions/{id}/chat/results/{request}: the page has it.
func (s *Server) chatResultSeen(w http.ResponseWriter, r *http.Request) {
	if err := s.results.forget(r.PathValue("id"), r.PathValue("request")); err != nil {
		writeWriterError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func sentBody(sent supervisor.Sent) map[string]any {
	body := map[string]any{"id": sent.ID, "outcome": sent.Outcome}
	if sent.Reason != "" {
		body["reason"] = sent.Reason
	}
	if sent.Detail != "" {
		body["detail"] = sent.Detail
	}
	if sent.OpenedMenu {
		body["opened_menu"] = true
	}
	if sent.Queued {
		body["queued"] = true
	}
	return body
}

// chatSent answers GET /sessions/{id}/chat/messages/{message}, for a page that lost the
// answer to a send.
func (s *Server) chatSent(w http.ResponseWriter, r *http.Request) {
	m, err := s.cfg.Supervisor.SentFromChat(r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sentBody(supervisor.Sent{SessionMessage: m}))
}
