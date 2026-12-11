package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/Dougle101/Chirpy/internal/database"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	queries        *database.Queries
	platform       string
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)
		next.ServeHTTP(w, r)
	})
}

func (cfg *apiConfig) handlerReset(w http.ResponseWriter, r *http.Request) {
	if cfg.platform != "dev" {
		respondWithError(w, 403, "Access Denied", fmt.Errorf("Feature only available in dev environment"))
		return
	}

	err := cfg.queries.ResetUsers(r.Context())
	if err != nil {
		respondWithError(w, 500, "Error resetting users", err)
		return
	}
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
	cfg := apiConfig{queries: dbQueries, platform: os.Getenv("PLATFORM")}
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/app/", cfg.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(".")))))
	ServeMux.HandleFunc("GET /api/healthz", handlerHealthz)
	ServeMux.HandleFunc("GET /admin/metrics", cfg.handlerHits)
	ServeMux.HandleFunc("POST /admin/reset", cfg.handlerReset)
	ServeMux.HandleFunc("POST /api/validate_chirp", handlerValidateChirp)
	ServeMux.HandleFunc("POST /api/users", cfg.handlerCreateUser)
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

func (cfg *apiConfig) handlerCreateUser(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Email string `json:"email"`
	}

	type responseBody struct {
		ID         uuid.UUID `json:"id"`
		Created_at time.Time `json:"created_at"`
		Updated_at time.Time `json:"updated_at"`
		Email      string    `json:"email"`
	}

	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err := dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to decode request JSON", err)
		return
	}

	if len(params.Email) < 5 {
		respondWithError(w, 400, "Please provide valid email address", fmt.Errorf("Format: A@B.C, detected length: %d", len(params.Email)))
		return
	}

	user, err := cfg.queries.CreateUser(req.Context(), params.Email)
	if err != nil {
		respondWithError(w, 500, "Failed to create user", err)
		return
	}

	res, err := json.Marshal(responseBody{ID: user.ID, Created_at: user.CreatedAt, Updated_at: user.CreatedAt, Email: user.Email})
	if err != nil {
		respondWithError(w, 500, "Error encoding response body", err)
		return
	}

	respondWithJSON(w, 201, res)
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
