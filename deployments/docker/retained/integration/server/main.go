package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "backend" {
		http.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
			if _, err := os.Stat("/retained-data/hold-backend-readiness"); !os.IsNotExist(err) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		})
		log.Fatal(http.ListenAndServe("127.0.0.1:8086", nil))
	}
	http.HandleFunc("/api/v1/account/profile", func(w http.ResponseWriter, r *http.Request) {
		if _, e := os.Stat("/tmp/allow"); e != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(401)
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8085", nil))
}
