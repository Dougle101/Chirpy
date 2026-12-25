package main

import (
	"log"
	"net/http"
	"strings"
)

func respondWithError(w http.ResponseWriter, code int, msg string, err error) {
	log.Printf("%s: %s", msg, err)
	w.Header().Add("error", msg)
	w.WriteHeader(code)
}

func respondWithJSON(w http.ResponseWriter, code int, payload []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(payload)
}

func respondEmpty(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func censorChirp(msg string) string {
	profanities := []string{"kerfuffle", "sharbert", "fornax"}
	words := strings.Split(msg, " ")
	for i, word := range words {
		for _, profanity := range profanities {
			if strings.ToLower(word) == profanity {
				words[i] = "****"
			}
		}
	}
	msg = strings.Join(words, " ")
	return msg
}
