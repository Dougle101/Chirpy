package main

import (
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
)

type apiConfig struct {
	fileserverHits atomic.Int32
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)
		next.ServeHTTP(w, r)
	})
}

func (cfg *apiConfig) handlerReset(w http.ResponseWriter, r *http.Request) {
	cfg.fileserverHits.Store(0)
	w.WriteHeader(200)
}

func main() {
	cfg := apiConfig{}
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/app/", cfg.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(".")))))
	ServeMux.HandleFunc("/healthz", handlerHealthz)
	ServeMux.HandleFunc("/metrics", cfg.handlerHits)
	ServeMux.HandleFunc("/reset", cfg.handlerReset)
	srv := http.Server{Addr: ":8080", Handler: ServeMux}
	err := srv.ListenAndServe()
	if err != nil {
		log.Fatal(err)
	}
}

func handlerHealthz(wrt http.ResponseWriter, req *http.Request) {
	wrt.Header().Set("Content-Type", "text/plain; charset=utf-8")
	wrt.WriteHeader(200)
	wrt.Write([]byte("OK"))
}

func (cfg *apiConfig) handlerHits(wrt http.ResponseWriter, req *http.Request) {
	wrt.Header().Set("Content-Type", "text/plain; charset-utf-8")
	wrt.WriteHeader(200)
	wrt.Write(fmt.Appendf(nil, "Hits: %d", cfg.fileserverHits.Load()))
}
