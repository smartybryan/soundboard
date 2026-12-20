package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

// RequirePassword guards next with HTTP Basic auth. Any user name is accepted;
// only the password is checked. Browsers show their own sign-in prompt and
// remember it for the session, including for the <audio> requests.
func RequirePassword(password string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, got, ok := r.BasicAuth()
		gotSum := sha256.Sum256([]byte(got))
		if !ok || subtle.ConstantTimeCompare(gotSum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Voice Board", charset="UTF-8"`)
			http.Error(w, "password required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
