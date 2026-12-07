package main

import (
	"log"
	"net/http"
)

func main() {
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/app/", http.StripPrefix("/app/", http.FileServer(http.Dir("."))))
	ServeMux.HandleFunc("/healthz", handlerHealthz)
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
