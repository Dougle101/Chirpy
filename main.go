package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"

	"github.com/Dougle101/Chirpy/internal/database"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	queries        *database.Queries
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
	err := godotenv.Load()
	if err != nil {
		log.Fatalf("Error loading .env file: %s", err)
	}

	dbURL := os.Getenv("DB_URL")
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatalf("Error accessing database: %s", err)
	}

	dbQueries := database.New(db)
	cfg := apiConfig{queries: dbQueries}
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/app/", cfg.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(".")))))
	ServeMux.HandleFunc("GET /api/healthz", handlerHealthz)
	ServeMux.HandleFunc("GET /admin/metrics", cfg.handlerHits)
	ServeMux.HandleFunc("POST /admin/reset", cfg.handlerReset)
	ServeMux.HandleFunc("POST /api/validate_chirp", handlerValidateChirp)
	srv := http.Server{Addr: ":8080", Handler: ServeMux}
	err = srv.ListenAndServe()
	if err != nil {
		log.Fatalf("Error during Listen and Serve: %s", err)
	}
}

func handlerHealthz(wrt http.ResponseWriter, req *http.Request) {
	wrt.Header().Set("Content-Type", "text/plain; charset=utf-8")
	wrt.WriteHeader(200)
	wrt.Write([]byte("OK"))
}

func (cfg *apiConfig) handlerHits(wrt http.ResponseWriter, req *http.Request) {
	wrt.Header().Set("Content-Type", "text/html; charset-utf-8")
	wrt.WriteHeader(200)
	wrt.Write(fmt.Appendf(nil, `<html>
  <body>
    <h1>Welcome, Chirpy Admin</h1>
    <p>Chirpy has been visited %d times!</p>
  </body>
</html>`, cfg.fileserverHits.Load()))
}

func handlerValidateChirp(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Body string `json:"body"`
	}

	type responseBody struct {
		Body string `json:"cleaned_body"`
	}

	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err := dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to decode request JSON.", err)
		return
	}

	if len(params.Body) > 140 {
		respondWithError(w, 400, "Chirp is too long", fmt.Errorf("Length of chirp: %d, maximum 140 characters", len(params.Body)))
		return
	}

	resp, err := json.Marshal(responseBody{Body: censorChirp(params.Body)})
	if err != nil {
		respondWithError(w, 500, "Error encoding response body", err)
		return
	}

	respondWithJSON(w, 200, resp)
}
