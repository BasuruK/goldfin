package main

import (
	"io"
	"net/http"
)

const healthPath = "/healthz"

func registerAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc(healthPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
}

// refuseCrossOrigin answers 403 to a browser request from another origin. It lets every GET through,
// so a GET route must not change anything or call a provider.
func refuseCrossOrigin(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"Goldfin refused a request from another website."}`)
	}))
	return protection.Handler(next)
}
