package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	web := fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html><title>Voice Board</title>")}}
	srv := httptest.NewServer(NewServer(store, web))
	t.Cleanup(srv.Close)
	return srv, dir
}

func do(t *testing.T, method, url string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func decode[T any](t *testing.T, res *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func uploadSound(t *testing.T, url, contentType, filename string, data []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="sound"; filename="`+filename+`"`)
	h.Set("Content-Type", contentType)
	part, _ := mw.CreatePart(h)
	part.Write(data)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPut, url, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func expectStatus(t *testing.T, res *http.Response, want int) {
	t.Helper()
	if res.StatusCode != want {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("%s %s: status %d, want %d: %s", res.Request.Method, res.Request.URL.Path, res.StatusCode, want, body)
	}
}

func TestButtonLifecycle(t *testing.T) {
	srv, dir := newTestServer(t)

	res := do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": "  Captain Rourke ", "notes": "gravelly"})
	expectStatus(t, res, http.StatusCreated)
	b := decode[buttonJSON](t, res)
	if b.Name != "Captain Rourke" || b.Color != defaultColor || b.SoundURL != "" {
		t.Fatalf("unexpected button: %+v", b)
	}

	res = do(t, "PATCH", srv.URL+"/api/buttons/"+b.ID, map[string]string{"name": "Rourke", "notes": "slow", "color": "#2b6cb0"})
	expectStatus(t, res, http.StatusOK)
	if got := decode[buttonJSON](t, res); got.Name != "Rourke" || got.Color != "#2b6cb0" {
		t.Fatalf("update not applied: %+v", got)
	}

	// Recorded in the browser: type with codec parameters.
	sound := []byte("fake opus data")
	res = uploadSound(t, srv.URL+"/api/buttons/"+b.ID+"/sound", "audio/webm;codecs=opus", "recording.webm", sound)
	expectStatus(t, res, http.StatusOK)
	withSound := decode[buttonJSON](t, res)
	if withSound.SoundURL == "" || withSound.SoundType != "audio/webm" || !strings.HasSuffix(withSound.SoundFile, ".webm") {
		t.Fatalf("sound not recorded: %+v", withSound)
	}

	res = do(t, "GET", srv.URL+withSound.SoundURL, nil)
	expectStatus(t, res, http.StatusOK)
	if ct := res.Header.Get("Content-Type"); ct != "audio/webm" {
		t.Fatalf("content type %q", ct)
	}
	if got, _ := io.ReadAll(res.Body); !bytes.Equal(got, sound) {
		t.Fatalf("served %q", got)
	}

	// Replacing the sound removes the old file.
	res = uploadSound(t, srv.URL+"/api/buttons/"+b.ID+"/sound", "audio/mpeg", "take2.mp3", []byte("ID3 fake mp3"))
	expectStatus(t, res, http.StatusOK)
	replaced := decode[buttonJSON](t, res)
	if _, err := os.Stat(filepath.Join(dir, soundsDir, withSound.SoundFile)); !os.IsNotExist(err) {
		t.Fatalf("old sound still on disk: %v", err)
	}
	if replaced.SoundURL == withSound.SoundURL {
		t.Fatal("sound URL should change so browsers don't play a cached take")
	}

	// The board survives a restart.
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if list := store.List(); len(list) != 1 || list[0].Name != "Rourke" || list[0].SoundType != "audio/mpeg" {
		t.Fatalf("reloaded board: %+v", list)
	}

	res = do(t, "DELETE", srv.URL+"/api/buttons/"+b.ID, nil)
	expectStatus(t, res, http.StatusNoContent)
	entries, _ := os.ReadDir(filepath.Join(dir, soundsDir))
	if len(entries) != 0 {
		t.Fatalf("sounds left after delete: %v", entries)
	}
	res = do(t, "GET", srv.URL+"/api/buttons", nil)
	if list := decode[[]buttonJSON](t, res); len(list) != 0 {
		t.Fatalf("board not empty: %+v", list)
	}
}

func TestUploadSniffsTypeWhenClientDoesNotSay(t *testing.T) {
	srv, _ := newTestServer(t)
	b := decode[buttonJSON](t, do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": "Wren"}))

	m4a := append([]byte{0, 0, 0, 0x20}, []byte("ftypM4A rest of file")...)
	res := uploadSound(t, srv.URL+"/api/buttons/"+b.ID+"/sound", "application/octet-stream", "wren.m4a", m4a)
	expectStatus(t, res, http.StatusOK)
	if got := decode[buttonJSON](t, res); got.SoundType != "audio/mp4" || !strings.HasSuffix(got.SoundFile, ".m4a") {
		t.Fatalf("sniffed wrong: %+v", got)
	}

	res = uploadSound(t, srv.URL+"/api/buttons/"+b.ID+"/sound", "text/plain", "notes.txt", []byte("hello"))
	expectStatus(t, res, http.StatusUnsupportedMediaType)
}

func TestReorder(t *testing.T) {
	srv, _ := newTestServer(t)
	var ids []string
	for _, name := range []string{"A", "B", "C"} {
		ids = append(ids, decode[buttonJSON](t, do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": name})).ID)
	}
	expectStatus(t, do(t, "PUT", srv.URL+"/api/order", map[string][]string{"ids": {ids[2], ids[0], ids[1]}}), http.StatusNoContent)
	list := decode[[]buttonJSON](t, do(t, "GET", srv.URL+"/api/buttons", nil))
	if list[0].Name != "C" || list[1].Name != "A" || list[2].Name != "B" {
		t.Fatalf("order: %v %v %v", list[0].Name, list[1].Name, list[2].Name)
	}
	expectStatus(t, do(t, "PUT", srv.URL+"/api/order", map[string][]string{"ids": {ids[0], ids[0], ids[1]}}), http.StatusBadRequest)
	expectStatus(t, do(t, "PUT", srv.URL+"/api/order", map[string][]string{"ids": {ids[0]}}), http.StatusBadRequest)
}

func TestValidation(t *testing.T) {
	srv, _ := newTestServer(t)
	expectStatus(t, do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": "  "}), http.StatusBadRequest)
	expectStatus(t, do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": "X", "color": "red"}), http.StatusBadRequest)
	expectStatus(t, do(t, "PATCH", srv.URL+"/api/buttons/nope", map[string]string{"name": "X"}), http.StatusNotFound)
	expectStatus(t, do(t, "GET", srv.URL+"/api/buttons/nope/sound", nil), http.StatusNotFound)
	expectStatus(t, do(t, "GET", srv.URL+"/", nil), http.StatusOK)
}

func TestUploadFallsBackToFileExtension(t *testing.T) {
	srv, _ := newTestServer(t)
	b := decode[buttonJSON](t, do(t, "POST", srv.URL+"/api/buttons", map[string]string{"name": "Narrator"}))
	res := uploadSound(t, srv.URL+"/api/buttons/"+b.ID+"/sound", "application/octet-stream", "narrator.FLAC", []byte("not sniffable"))
	expectStatus(t, res, http.StatusOK)
	if got := decode[buttonJSON](t, res); got.SoundType != "audio/flac" || !strings.HasSuffix(got.SoundFile, ".flac") {
		t.Fatalf("got %+v", got)
	}
}

func TestRequirePassword(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := httptest.NewServer(RequirePassword("s3cret", ok))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		name, password string
		auth           bool
		want           int
	}{
		{"no credentials", "", false, http.StatusUnauthorized},
		{"wrong password", "nope", true, http.StatusUnauthorized},
		{"right password", "s3cret", true, http.StatusOK},
	} {
		req, _ := http.NewRequest("GET", srv.URL+"/api/buttons", nil)
		if tc.auth {
			req.SetBasicAuth("anyone", tc.password)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, res.StatusCode, tc.want)
		}
		if tc.want == http.StatusUnauthorized && res.Header.Get("WWW-Authenticate") == "" {
			t.Errorf("%s: missing WWW-Authenticate", tc.name)
		}
	}
}
