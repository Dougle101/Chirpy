package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/Dougle101/Chirpy/internal/auth"
	"github.com/Dougle101/Chirpy/internal/database"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	queries        *database.Queries
	platform       string
	secret         string
	polka          string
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
	cfg := apiConfig{queries: dbQueries, platform: os.Getenv("PLATFORM"), secret: os.Getenv("SECRET"), polka: os.Getenv("POLKA_KEY")}
	ServeMux := http.NewServeMux()
	ServeMux.Handle("/app/", cfg.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(".")))))
	ServeMux.HandleFunc("GET /api/healthz", handlerHealthz)
	ServeMux.HandleFunc("GET /admin/metrics", cfg.handlerHits)
	ServeMux.HandleFunc("POST /admin/reset", cfg.handlerReset)
	ServeMux.HandleFunc("POST /api/users", cfg.handlerCreateUser)
	ServeMux.HandleFunc("POST /api/chirps", cfg.handlerCreateChirp)
	ServeMux.HandleFunc("GET /api/chirps", cfg.handlerGetChirps)
	ServeMux.HandleFunc("GET /api/chirps/{chirpID}", cfg.handlerChirpID)
	ServeMux.HandleFunc("POST /api/login", cfg.handlerLogin)
	ServeMux.HandleFunc("POST /api/refresh", cfg.handlerRefresh)
	ServeMux.HandleFunc("POST /api/revoke", cfg.handlerRevoke)
	ServeMux.HandleFunc("PUT /api/users", cfg.handlerUpdateUser)
	ServeMux.HandleFunc("DELETE /api/chirps/{chirpID}", cfg.handlerChirpDelete)
	ServeMux.HandleFunc("POST /api/polka/webhooks", cfg.handlerAddRed)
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

func (cfg *apiConfig) handlerAddRed(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Event string `json:"event"`
		Data  struct {
			UserID string `json:"user_id"`
		} `json:"data"`
	}

	/* Confirm sender is Polka */
	sender, err := auth.GetAPIKey(req.Header)
	if err != nil {
		respondWithError(w, 401, "Missing API key", err)
		return
	}

	if sender != cfg.polka {
		respondWithError(w, 401, "Invalid key", fmt.Errorf("Does not match server's key"))
		return
	}

	/* Get event type and ID from request */
	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err = dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to read request body", err)
		return
	}

	/* Indicate success and do nothing for irrelevant events */
	if params.Event != "user.upgraded" {
		respondEmpty(w, 204)
		return
	}

	/* Set is_chirpy_red for specified user */
	userID, err := uuid.Parse(params.Data.UserID)
	if err != nil {
		respondWithError(w, 400, "Could not parse provided user ID", err)
		return
	}
	affected, err := cfg.queries.AddRed(req.Context(), userID)
	if err != nil {
		respondWithError(w, 500, "Failed to query database", err)
		return
	}
	/* Check success by number of affected rows */
	if affected != 1 {
		respondWithError(w, 404, "User not found", sql.ErrNoRows)
		return
	}

	/* Respond with success */
	respondEmpty(w, 204)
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

func (cfg *apiConfig) handlerUpdateUser(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Password string `json:"password"`
		Email    string `json:"email"`
	}

	/* Get and validate Access token from request */
	tkn, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Failed to read request header", err)
		return
	}

	tknID, err := auth.ValidateJWT(tkn, cfg.secret)
	if err != nil {
		respondWithError(w, 401, "Invalid token", err)
		return
	}

	/* Get new email and password from request */
	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err = dec.Decode(&params)
	if err != nil {
		respondWithError(w, 401, "Failed to read request body", err)
		return
	}

	/* Hash provided password */
	hashed, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, 500, "Failed to hash password", err)
		return
	}

	/* Update the user in the database */
	user, err := cfg.queries.ChangeEmailPW(req.Context(), database.ChangeEmailPWParams{ID: tknID, HashedPassword: hashed, Email: params.Email})
	if err != nil {
		respondWithError(w, 500, "Failed to update user", err)
		return
	}

	/* Create and send response body */
	type responseBody struct {
		ID         uuid.UUID `json:"id"`
		Created_at time.Time `json:"created_at"`
		Updated_at time.Time `json:"updated_at"`
		Email      string    `json:"email"`
		Red        bool      `json:"is_chirpy_red"`
	}

	res, err := json.Marshal(responseBody{ID: user.ID, Created_at: user.CreatedAt, Updated_at: user.UpdatedAt, Email: user.Email, Red: user.IsChirpyRed})
	if err != nil {
		respondWithError(w, 500, "Failed to encode response body", err)
		return
	}

	respondWithJSON(w, 200, res)
}

func (cfg *apiConfig) handlerRefresh(w http.ResponseWriter, req *http.Request) {
	/* Check request header for refresh token */
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Failed to validate refresh token", err)
		return
	}

	/* Check database for specified token */
	dbToken, err := cfg.queries.FetchToken(req.Context(), token)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, 401, "Failed to validate refresh token", fmt.Errorf("Token not found in database"))
			return
		}
		respondWithError(w, 401, "Failed to validate refresh token", err)
		return
	}

	/* Check expiry/revoked status */
	if dbToken.ExpiresAt.Before(time.Now().UTC()) {
		respondWithError(w, 401, "Failed to validate refresh token", fmt.Errorf("Token expired"))
		return
	}

	if dbToken.RevokedAt.Valid {
		respondWithError(w, 401, "Failed to validate refresh token", fmt.Errorf("Token has been revoked"))
		return
	}

	/* Create new access token */
	accToken, err := auth.MakeJWT(dbToken.UserID, cfg.secret)
	if err != nil {
		respondWithError(w, 500, "Failed to create access token", err)
		return
	}

	/* Create response body (Access Token) */
	type responseBody struct {
		Token string `json:"token"`
	}
	res, err := json.Marshal(responseBody{Token: accToken})
	if err != nil {
		respondWithError(w, 500, "Failed to create response body", err)
		return
	}

	respondWithJSON(w, 200, res)
}

func (cfg *apiConfig) handlerRevoke(w http.ResponseWriter, req *http.Request) {
	/* Check request header for refresh token */
	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Failed to validate refresh token", err)
		return
	}

	/* Check database for specified token */
	dbToken, err := cfg.queries.FetchToken(req.Context(), token)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, 401, "Failed to validate refresh token", fmt.Errorf("Token not found in database"))
			return
		}
		respondWithError(w, 401, "Failed to validate refresh token", err)
		return
	}

	/* Revoke token in database */
	err = cfg.queries.RevokeRefreshToken(req.Context(), dbToken.Token)
	if err != nil {
		respondWithError(w, 500, "Failed to revoke refresh token", err)
		return
	}

	respondEmpty(w, 204)
}

func (cfg *apiConfig) handlerLogin(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Password string `json:"password"`
		Email    string `json:"email"`
	}

	type responseBody struct {
		ID           uuid.UUID `json:"id"`
		Created_at   time.Time `json:"created_at"`
		Updated_at   time.Time `json:"updated_at"`
		Email        string    `json:"email"`
		Token        string    `json:"token"`
		RefreshToken string    `json:"refresh_token"`
		Red          bool      `json:"is_chirpy_red"`
	}

	/* Decode request body into params struct */
	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err := dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to decode request JSON", err)
		return
	}

	/* Find user from request email */
	user, err := cfg.queries.UserByEmail(req.Context(), params.Email)
	if err != nil {
		respondWithError(w, 401, "Failed to find user", err)
		return
	}

	/*Check provided password matches stored password */
	match, err := auth.CheckPasswordHash(params.Password, user.HashedPassword)
	if err != nil {
		respondWithError(w, 500, "Hash failure", err)
	}

	if match {
		/* Create auth token to maintain authorization */
		token, err := auth.MakeJWT(user.ID, cfg.secret)
		if err != nil {
			respondWithError(w, 500, "Failed to create auth token", err)
			return
		}

		/* Create refresh token to maintain login */
		refToken := auth.MakeRefreshToken()
		_, err = cfg.queries.CreateRefreshToken(req.Context(), database.CreateRefreshTokenParams{Token: refToken, UserID: user.ID, ExpiresAt: time.Now().UTC().Add(time.Second * 3600 * 24 * 60)})
		if err != nil {
			respondWithError(w, 500, "Failed to create refresh token", err)
			return
		}

		/* Create the response body for the request; Details of the logged in user without password */
		res, err := json.Marshal(responseBody{ID: user.ID, Created_at: user.CreatedAt, Updated_at: user.CreatedAt, Email: user.Email, Token: token, RefreshToken: refToken, Red: user.IsChirpyRed})
		if err != nil {
			respondWithError(w, 500, "Error encoding response body", err)
			return
		}
		respondWithJSON(w, 200, res)
		return
	}
	respondWithError(w, 401, "Incorrect password", fmt.Errorf("Password hash does not match"))
}

func (cfg *apiConfig) handlerCreateUser(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Password string `json:"password"`
		Email    string `json:"email"`
	}

	type responseBody struct {
		ID         uuid.UUID `json:"id"`
		Created_at time.Time `json:"created_at"`
		Updated_at time.Time `json:"updated_at"`
		Email      string    `json:"email"`
		Red        bool      `json:"is_chirpy_red"`
	}

	/* Decode request body into params struct */
	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err := dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to decode request JSON", err)
		return
	}

	/* Check email is valid format (minimum length: A@B.C) */
	if len(params.Email) < 5 {
		respondWithError(w, 400, "Please provide valid email address", fmt.Errorf("Format: A@B.C, detected length: %d", len(params.Email)))
		return
	}

	/* Hash provided password to store in DB */
	hashed, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, 500, "Failed parsing password", err)
		return
	}

	/*Create a user in the database with provided Email and Hashed Password */
	user, err := cfg.queries.CreateUser(req.Context(), database.CreateUserParams{HashedPassword: hashed, Email: params.Email})
	if err != nil {
		respondWithError(w, 500, "Failed to create user", err)
		return
	}

	/* Create the response body for the request; Details of the created user without password */
	res, err := json.Marshal(responseBody{ID: user.ID, Created_at: user.CreatedAt, Updated_at: user.CreatedAt, Email: user.Email, Red: user.IsChirpyRed})
	if err != nil {
		respondWithError(w, 500, "Error encoding response body", err)
		return
	}

	/* Send successful response (code 201) */
	respondWithJSON(w, 201, res)
}

func (cfg *apiConfig) handlerChirpDelete(w http.ResponseWriter, req *http.Request) {
	/* Confirm chirp ID passed is valid */
	IDString := req.PathValue("chirpID")
	chirpID, err := uuid.Parse(IDString)
	if err != nil {
		respondWithError(w, 404, "Failed to parse chirp ID", err)
		return
	}

	/* Check chirpID belongs to authorization token's user */
	/* Get token from request */
	tkn, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Failed to validate auth token", err)
		return
	}

	/* Get user ID from token */
	userID, err := auth.ValidateJWT(tkn, cfg.secret)
	if err != nil {
		respondWithError(w, 403, "Failed to validate auth token", err)
		return
	}

	/* Get chirp from request ID */
	chirp, err := cfg.queries.ChirpByID(req.Context(), chirpID)
	if err != nil {
		respondWithError(w, 404, "Failed to find chirp in database", err)
		return
	}

	/* Actual check: Chirp's user ID vs Auth token's ID */
	if chirp.UserID != userID {
		respondWithError(w, 403, "Chirp does not belong to user", fmt.Errorf("Chirp user ID does not match token ID"))
		return
	}

	/* Matching IDs - Delete the specified chirp from the database */
	err = cfg.queries.DeleteByID(req.Context(), chirp.ID)
	if err != nil {
		respondWithError(w, 500, "Failed to delete chirp", err)
		return
	}

	respondEmpty(w, 204)
}

func (cfg *apiConfig) handlerChirpID(w http.ResponseWriter, req *http.Request) {
	type responseBody struct {
		ID        uuid.UUID `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body      string    `json:"body"`
		UserID    uuid.UUID `json:"user_id"`
	}

	IDString := req.PathValue("chirpID")
	chirpID, err := uuid.Parse(IDString)
	if err != nil {
		respondWithError(w, 500, "Failed to parse chirp ID", err)
	}

	chirp, err := cfg.queries.ChirpByID(req.Context(), chirpID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, 404, "Chirp not found", fmt.Errorf("No matching ID in database"))
			return
		}
		respondWithError(w, 500, "Failed to fetch chirp from database", err)
		return
	}

	res, err := json.Marshal(responseBody{ID: chirp.ID, CreatedAt: chirp.CreatedAt, UpdatedAt: chirp.UpdatedAt, Body: chirp.Body, UserID: chirp.UserID})
	if err != nil {
		respondWithError(w, 500, "Failed to encode chirp to JSON", err)
		return
	}

	respondWithJSON(w, 200, res)
}

func (cfg *apiConfig) handlerGetChirps(w http.ResponseWriter, req *http.Request) {
	type responseChirp struct {
		ID        uuid.UUID `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body      string    `json:"body"`
		UserID    uuid.UUID `json:"user_id"`
	}

	chirps, err := cfg.queries.GetChirps(req.Context())
	if err != nil {
		respondWithError(w, 500, "Failed to fetch chirps from database", err)
		return
	}

	res := []responseChirp{}
	for _, chirp := range chirps {
		res = append(res, responseChirp{ID: chirp.ID, CreatedAt: chirp.CreatedAt, UpdatedAt: chirp.UpdatedAt, Body: chirp.Body, UserID: chirp.UserID})
	}

	data, err := json.Marshal(res)
	if err != nil {
		respondWithError(w, 500, "Failed to encode chirps into JSON", err)
		return
	}

	respondWithJSON(w, 200, data)
}

func (cfg *apiConfig) handlerCreateChirp(w http.ResponseWriter, req *http.Request) {
	type parameters struct {
		Body string `json:"body"`
	}

	type responseBody struct {
		ID        uuid.UUID `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Body      string    `json:"body"`
		UserID    uuid.UUID `json:"user_id"`
	}

	dec := json.NewDecoder(req.Body)
	params := parameters{}

	err := dec.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "Failed to decode request JSON.", err)
		return
	}

	token, err := auth.GetBearerToken(req.Header)
	if err != nil {
		respondWithError(w, 401, "Authentication failed", err)
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.secret)
	if err != nil {
		respondWithError(w, 401, "Authentication failed", err)
		return
	}

	if len(params.Body) > 140 {
		respondWithError(w, 400, "Chirp is too long", fmt.Errorf("Length of chirp: %d, maximum 140 characters", len(params.Body)))
		return
	}

	params.Body = censorChirp(params.Body)
	chirp, err := cfg.queries.CreateChirp(req.Context(), database.CreateChirpParams{Body: params.Body, UserID: userID})
	if err != nil {
		respondWithError(w, 500, "Failed to create chirp", err)
		return
	}

	resp, err := json.Marshal(responseBody{ID: chirp.ID, CreatedAt: chirp.CreatedAt, UpdatedAt: chirp.UpdatedAt, Body: chirp.Body, UserID: chirp.UserID})
	if err != nil {
		respondWithError(w, 500, "Error encoding response body", err)
		return
	}

	respondWithJSON(w, 201, resp)
}
