package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxSoundBytes = 50 << 20 // 50 MiB
	maxJSONBytes  = 1 << 20
	maxNameLen    = 80
	maxNotesLen   = 2000
	defaultColor  = "#6d5bd0"
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// NewServer returns the HTTP handler for the API and the web UI.
func NewServer(store *Store, web fs.FS) http.Handler {
	h := &handlers{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/buttons", h.list)
	mux.HandleFunc("POST /api/buttons", h.create)
	mux.HandleFunc("PUT /api/order", h.reorder)
	mux.HandleFunc("PATCH /api/buttons/{id}", h.update)
	mux.HandleFunc("DELETE /api/buttons/{id}", h.delete)
	mux.HandleFunc("PUT /api/buttons/{id}/sound", h.putSound)
	mux.HandleFunc("GET /api/buttons/{id}/sound", h.getSound)
	mux.Handle("GET /", http.FileServerFS(web))
	return mux
}

type handlers struct {
	store *Store
}

// buttonJSON is what the API sends: the stored button plus a URL for its sound.
type buttonJSON struct {
	Button
	SoundURL string `json:"soundUrl,omitempty"`
}

func present(b Button) buttonJSON {
	out := buttonJSON{Button: b}
	if b.HasSound() {
		// The file name changes with every new take, so it doubles as a cache buster.
		out.SoundURL = "/api/buttons/" + b.ID + "/sound?v=" + b.SoundFile
	}
	return out
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	buttons := h.store.List()
	out := make([]buttonJSON, len(buttons))
	for i, b := range buttons {
		out[i] = present(b)
	}
	writeJSON(w, http.StatusOK, out)
}

type buttonInput struct {
	Name  string `json:"name"`
	Notes string `json:"notes"`
	Color string `json:"color"`
}

func (in *buttonInput) clean() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Notes = strings.TrimSpace(in.Notes)
	switch {
	case in.Name == "":
		return errors.New("name is required")
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		return errors.New("name is too long")
	case utf8.RuneCountInString(in.Notes) > maxNotesLen:
		return errors.New("notes are too long")
	}
	if in.Color == "" {
		in.Color = defaultColor
	}
	if !colorPattern.MatchString(in.Color) {
		return errors.New("color must look like #rrggbb")
	}
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in buttonInput
	if !readJSON(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := h.store.Create(in.Name, in.Notes, in.Color)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, present(b))
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in buttonInput
	if !readJSON(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := h.store.Update(r.PathValue("id"), in.Name, in.Notes, in.Color)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, present(b))
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Delete(r.PathValue("id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) reorder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := h.store.Reorder(in.IDs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putSound accepts a multipart form with the audio in a field named "sound".
func (h *handlers) putSound(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSoundBytes+1<<20)
	file, header, err := r.FormFile("sound")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "sound file is larger than 50 MB")
			return
		}
		writeError(w, http.StatusBadRequest, "expected an audio file in the form field \"sound\"")
		return
	}
	defer file.Close()
	b, err := h.store.SetSound(r.PathValue("id"), header.Header.Get("Content-Type"), header.Filename, file)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, present(b))
}

func (h *handlers) getSound(w http.ResponseWriter, r *http.Request) {
	f, b, err := h.store.OpenSound(r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", b.SoundType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	// ServeContent handles Range requests, which browsers use to seek audio.
	http.ServeContent(w, r, b.SoundFile, b.Updated, f)
}

func (h *handlers) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrUnsupportedType):
		writeError(w, http.StatusUnsupportedMediaType, "that file doesn't look like audio")
	default:
		log.Printf("error: %v", err)
		writeError(w, http.StatusInternalServerError, "something went wrong on the server")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
