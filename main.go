package main

import (
	"log"
	"net/http"
)

func main() {
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/", http.FileServer(http.Dir(".")))
	srv := http.Server{Addr: ":8080", Handler: ServeMux}
	err := srv.ListenAndServe()
	if err != nil {
		log.Fatal(err)
	}
}
