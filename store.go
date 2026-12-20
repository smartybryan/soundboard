package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is returned when a button id does not exist.
var ErrNotFound = errors.New("button not found")

// ErrUnsupportedType is returned when an uploaded file is not audio.
var ErrUnsupportedType = errors.New("unsupported sound type")

// Button is one tile on the board: a character voice and its reference sound.
type Button struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Notes     string    `json:"notes"`
	Color     string    `json:"color"`
	SoundFile string    `json:"soundFile,omitempty"`
	SoundType string    `json:"soundType,omitempty"`
	Updated   time.Time `json:"updated"`
}

// HasSound reports whether a sound has been recorded or uploaded for the button.
func (b Button) HasSound() bool { return b.SoundFile != "" }

// Store keeps the board in a JSON file and the sounds in a folder beside it.
type Store struct {
	mu      sync.Mutex
	dir     string
	buttons []Button
}

const boardFile = "board.json"
const soundsDir = "sounds"

// OpenStore loads (or creates) a board in dir.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, soundsDir), 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	data, err := os.ReadFile(filepath.Join(dir, boardFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(data, &s.buttons); err != nil {
		return nil, fmt.Errorf("reading %s: %w", boardFile, err)
	}
	return s, nil
}

// List returns the buttons in board order.
func (s *Store) List() []Button {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.buttons)
}

// Get returns one button.
func (s *Store) Get(id string) (Button, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return Button{}, ErrNotFound
	}
	return s.buttons[i], nil
}

// Create adds a button to the end of the board.
func (s *Store) Create(name, notes, color string) (Button, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := Button{ID: newID(), Name: name, Notes: notes, Color: color, Updated: time.Now().UTC()}
	s.buttons = append(s.buttons, b)
	if err := s.save(); err != nil {
		s.buttons = s.buttons[:len(s.buttons)-1]
		return Button{}, err
	}
	return b, nil
}

// Update changes a button's name, notes and color.
func (s *Store) Update(id, name, notes, color string) (Button, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return Button{}, ErrNotFound
	}
	old := s.buttons[i]
	s.buttons[i].Name, s.buttons[i].Notes, s.buttons[i].Color = name, notes, color
	s.buttons[i].Updated = time.Now().UTC()
	if err := s.save(); err != nil {
		s.buttons[i] = old
		return Button{}, err
	}
	return s.buttons[i], nil
}

// Delete removes a button and its sound.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return ErrNotFound
	}
	b := s.buttons[i]
	s.buttons = slices.Delete(s.buttons, i, i+1)
	if err := s.save(); err != nil {
		s.buttons = slices.Insert(s.buttons, i, b)
		return err
	}
	if b.HasSound() {
		_ = os.Remove(s.soundPath(b.SoundFile))
	}
	return nil
}

// Reorder puts the buttons in the order of ids. Every button must be named exactly once.
func (s *Store) Reorder(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) != len(s.buttons) {
		return fmt.Errorf("order must list all %d buttons", len(s.buttons))
	}
	ordered := make([]Button, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		i := s.index(id)
		if i < 0 || seen[id] {
			return fmt.Errorf("bad or repeated id %q", id)
		}
		seen[id] = true
		ordered = append(ordered, s.buttons[i])
	}
	old := s.buttons
	s.buttons = ordered
	if err := s.save(); err != nil {
		s.buttons = old
		return err
	}
	return nil
}

// SetSound stores a new sound for the button, replacing any earlier one.
// contentType is the MIME type the client sent; filename is used as a fallback for the extension.
func (s *Store) SetSound(id, contentType, filename string, r io.Reader) (Button, error) {
	if _, err := s.Get(id); err != nil {
		return Button{}, err
	}

	// Write the upload to a temp file without holding the lock.
	tmp, err := os.CreateTemp(filepath.Join(s.dir, soundsDir), ".upload-*")
	if err != nil {
		return Button{}, err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return Button{}, err
	}
	if err := tmp.Close(); err != nil {
		return Button{}, err
	}

	contentType, err = resolveType(contentType, filename, tmp.Name())
	if err != nil {
		return Button{}, err
	}
	ext := extensionFor(contentType, filename)

	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return Button{}, ErrNotFound
	}
	// A fresh name each time so browsers never play a cached old take.
	name := id + "-" + newID()[:6] + ext
	if err := os.Rename(tmp.Name(), s.soundPath(name)); err != nil {
		return Button{}, err
	}
	old := s.buttons[i]
	s.buttons[i].SoundFile = name
	s.buttons[i].SoundType = contentType
	s.buttons[i].Updated = time.Now().UTC()
	if err := s.save(); err != nil {
		s.buttons[i] = old
		_ = os.Remove(s.soundPath(name))
		return Button{}, err
	}
	if old.HasSound() {
		_ = os.Remove(s.soundPath(old.SoundFile))
	}
	return s.buttons[i], nil
}

// OpenSound opens the button's sound file.
func (s *Store) OpenSound(id string) (*os.File, Button, error) {
	b, err := s.Get(id)
	if err != nil {
		return nil, Button{}, err
	}
	if !b.HasSound() {
		return nil, Button{}, ErrNotFound
	}
	f, err := os.Open(s.soundPath(b.SoundFile))
	if err != nil {
		return nil, Button{}, err
	}
	return f, b, nil
}

func (s *Store) index(id string) int {
	return slices.IndexFunc(s.buttons, func(b Button) bool { return b.ID == id })
}

func (s *Store) soundPath(name string) string {
	return filepath.Join(s.dir, soundsDir, filepath.Base(name))
}

// save writes board.json atomically. Callers hold s.mu.
func (s *Store) save() error {
	data, err := json.MarshalIndent(s.buttons, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, boardFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, boardFile))
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// resolveType returns the audio MIME type of the file: the client's type when it
// names audio, else what the bytes look like, else what the file name says.
func resolveType(contentType, filename, path string) (string, error) {
	if mt, _, err := mime.ParseMediaType(contentType); err == nil && isAudio(mt) {
		return mt, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if mt, _, err := mime.ParseMediaType(sniff(head[:n])); err == nil && isAudio(mt) {
		return mt, nil
	}
	if mt, ok := typesByExtension[strings.ToLower(filepath.Ext(filename))]; ok {
		return mt, nil
	}
	return "", ErrUnsupportedType
}

func sniff(head []byte) string {
	// http.DetectContentType misses m4a/mp4 audio; check the ftyp box first.
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		return "audio/mp4"
	}
	// AIFF-C (what macOS `say` and some recorders write) isn't known to http.DetectContentType.
	if len(head) >= 12 && string(head[:4]) == "FORM" && string(head[8:12]) == "AIFC" {
		return "audio/aiff"
	}
	return http.DetectContentType(head)
}

func isAudio(mt string) bool {
	switch {
	case strings.HasPrefix(mt, "audio/"):
		return true
	case mt == "video/webm", mt == "video/mp4", mt == "application/ogg":
		// Browsers and sniffers label audio-only recordings in these containers this way.
		return true
	}
	return false
}

var extensions = map[string]string{
	"audio/webm":      ".webm",
	"video/webm":      ".webm",
	"audio/ogg":       ".ogg",
	"application/ogg": ".ogg",
	"audio/mpeg":      ".mp3",
	"audio/mp3":       ".mp3",
	"audio/mp4":       ".m4a",
	"video/mp4":       ".m4a",
	"audio/x-m4a":     ".m4a",
	"audio/aac":       ".aac",
	"audio/wav":       ".wav",
	"audio/wave":      ".wav",
	"audio/x-wav":     ".wav",
	"audio/flac":      ".flac",
	"audio/x-flac":    ".flac",
	"audio/aiff":      ".aiff",
	"audio/x-aiff":    ".aiff",
}

var typesByExtension = map[string]string{
	".webm": "audio/webm",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".wav":  "audio/wav",
	".flac": "audio/flac",
	".aif":  "audio/aiff",
	".aiff": "audio/aiff",
	".aifc": "audio/aiff",
}

func extensionFor(contentType, filename string) string {
	if ext, ok := extensions[contentType]; ok {
		return ext
	}
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" && len(ext) <= 6 {
		return ext
	}
	return ".audio"
}
