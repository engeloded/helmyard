package api

import (
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/engeloded/helmyard/internal/photos"
)

// maxPhotoBytes bounds an upload, apart from maxBody. The web client checks it first
// (MAX_PHOTO_BYTES), because a browser that is still sending may not show the answer.
const maxPhotoBytes = 20 << 20

// PhotoStore keeps a photo and returns its absolute path. It refuses with photos.ErrNotPhoto.
type PhotoStore interface {
	Save(io.Reader) (string, error)
	// Path is that of a stored photo, by its name, or photos.ErrNoPhoto.
	Path(name string) (string, error)
}

// photoPath is where a stored photo is, by its name, or photos.ErrNoPhoto.
func (s *Server) photoPath(name string) (string, error) {
	if s.cfg.Photos == nil {
		return "", errNoPhotos
	}
	return s.cfg.Photos.Path(name)
}

var errLoginEnded = errors.New("api: the login ended during the upload")

// photoBody fails at its end when the login has ended by then, so that nothing is kept of it.
type photoBody struct {
	io.Reader
	hasEnded func() bool
}

func (b *photoBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if errors.Is(err, io.EOF) && b.hasEnded() {
		return 0, errLoginEnded
	}
	return n, err
}

// savePhoto stores the picture that is the request's body, or says why not.
func (s *Server) savePhoto(w http.ResponseWriter, r *http.Request) (path string, ok bool) {
	if s.cfg.Photos == nil {
		writeError(w, r, errNoPhotos)
		return "", false
	}
	path, err := s.cfg.Photos.Save(&photoBody{http.MaxBytesReader(w, r.Body, maxPhotoBytes), func() bool { return s.hasEnded(r) }})
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		writeJSON(w, http.StatusRequestEntityTooLarge, apiError{Error: "The photo is larger than 20 MB."})
	case errors.Is(err, errLoginEnded):
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
	case errors.Is(err, photos.ErrNotPhoto):
		writeJSON(w, http.StatusUnsupportedMediaType, apiError{Error: "The file is not a PNG, JPEG, GIF or WebP picture."})
	case err != nil:
		log.Printf("api: photo: %v", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "The photo could not be stored."})
	}
	return path, err == nil
}

var errNoPhotos = errors.New("api: no store of photos")

// terminalPhoto takes one picture as the body and pastes the stored file's path into the
// terminal, without Enter: agents attach it from there. The daemon does that and not the
// page, since the user may have left the session's page before the upload ends.
func (s *Server) terminalPhoto(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Asked first, so that no photo is stored for a terminal that is not there.
	if err := s.cfg.Supervisor.CheckTerminal(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	path, ok := s.savePhoto(w, r)
	if !ok {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	// The space keeps the path apart from what the user types next.
	if err := s.cfg.Supervisor.PasteText(ctx, id, path+" "); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}
