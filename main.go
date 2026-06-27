package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"sync/atomic"
	"time"

	"github.com/bny068j0/Chirpy.git/internal/auth"
	"github.com/bny068j0/Chirpy.git/internal/database"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	fileServerHits atomic.Int32
	db             *database.Queries
	secretKey      string
	polkaKey       string
}

func (c *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.fileServerHits.Add(1)
		next.ServeHTTP(w, r)
	})
}

func respondWithError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	w.Write([]byte(fmt.Sprintf(`{"error": "%s"}`, message)))
}

func respondWithJSON(w http.ResponseWriter, statusCode int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	jsonData, err := json.Marshal(payload)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Failed to marshal JSON response")
		return
	}
	w.Write(jsonData)
}

type User struct {
	ID           uuid.UUID `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Email        string    `json:"email"`
	Token        string    `json:"token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IsChirpy     bool      `json:"is_chirpy_red"`
}

type Chirp struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func main() {
	godotenv.Load()

	dbURL := os.Getenv("DB_URL")

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatal("Error connecting to database: ", err)
	}
	defer db.Close()

	dbQueries := database.New(db)

	const filepathRoot = "."
	const port = "8080"
	secretKey := os.Getenv("SECRET_KEY")
	polkaKey := os.Getenv("POLKA_KEY")
	apiCfg := apiConfig{db: dbQueries, secretKey: secretKey, polkaKey: polkaKey}

	mux := http.NewServeMux()
	mux.Handle("/app/", apiCfg.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(filepathRoot)))))

	mux.HandleFunc("GET /admin/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(fmt.Sprintf(`<html>
			<body>
				<h1>Welcome, Chirpy Admin</h1>
				<p>Chirpy has been visited %d times!</p>
			</body>
		</html>`, apiCfg.fileServerHits.Load())))
	})

	mux.HandleFunc("POST /admin/reset", func(w http.ResponseWriter, r *http.Request) {
		apiCfg.fileServerHits.Store(0)

		platform := os.Getenv("PLATFORM")
		if platform == "dev" {
			err := apiCfg.db.DeleteUsers(r.Context())
			if err != nil {
				log.Println("Error resetting chirps:", err)
				respondWithError(w, http.StatusInternalServerError, "Failed to reset chirps")
				return
			}
		} else {
			respondWithError(w, http.StatusForbidden, "Resetting chirps is not allowed in production")
			return
		}
	})

	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// mux.HandleFunc("POST /api/validate_chirp", func(w http.ResponseWriter, r *http.Request) {
	// 	decoder := json.NewDecoder(r.Body)
	// 	var chirp struct {
	// 		Body string `json:"body"`
	// 	}
	// 	if err := decoder.Decode(&chirp); err != nil {
	// 		respondWithError(w, http.StatusBadRequest, "Something went wrong")
	// 		return
	// 	}

	// 	if len(chirp.Body) > 140 {
	// 		respondWithError(w, http.StatusBadRequest, "Chirp is too long")
	// 		return
	// 	}

	// 	formatChirp := strings.Split(chirp.Body, " ")

	// 	for i, word := range formatChirp {
	// 		word = strings.ToLower(word)
	// 		if word == "kerfuffle" || word == "sharbert" || word == "fornax" {
	// 			formatChirp[i] = "****"
	// 		}
	// 	}

	// 	respondWithJSON(w, http.StatusOK, map[string]interface{}{"cleaned_body": strings.Join(formatChirp, " ")})
	// })

	// mux.HandleFunc("POST /api/users", func(w http.ResponseWriter, r *http.Request) {
	// 	decoder := json.NewDecoder(r.Body)
	// 	var user struct {
	// 		Email string `json:"email"`
	// 	}
	// 	if err := decoder.Decode(&user); err != nil {
	// 		respondWithError(w, http.StatusBadRequest, "Something went wrong")
	// 		return
	// 	}

	// 	newUser, err := apiCfg.db.CreateUser(r.Context(), user.Email)
	// 	if err != nil {
	// 		log.Println("Error creating user:", err)
	// 		respondWithError(w, http.StatusInternalServerError, "Failed to create user")
	// 		return
	// 	}

	// 	formatUser := User{
	// 		ID:        newUser.ID,
	// 		CreatedAt: newUser.CreatedAt.Time,
	// 		UpdatedAt: newUser.UpdatedAt.Time,
	// 		Email:     newUser.Email,
	// 	}

	// 	respondWithJSON(w, 201, formatUser)
	// })

	mux.HandleFunc("POST /api/chirps", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(r.Body)

		var chirp struct {
			Body string `json:"body"`
		}

		if err := decoder.Decode(&chirp); err != nil {
			respondWithJSON(w, 201, chirp)
			return
		}

		token, err := auth.GetBearerToken(r.Header)

		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Missing or invalid Authorization header")
			return
		}

		UserID, err := auth.ValidateJWT(token, apiCfg.secretKey)

		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		newChirp, err := apiCfg.db.CreateChirp(r.Context(), database.CreateChirpParams{
			Body:   chirp.Body,
			UserID: UserID,
		})

		if err != nil {
			log.Println("Error creating chirp:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to create chirp")
			return
		}

		formatChirp := Chirp{
			ID:        newChirp.ID,
			UserID:    newChirp.UserID,
			Body:      newChirp.Body,
			CreatedAt: newChirp.CreatedAt.Time,
			UpdatedAt: newChirp.UpdatedAt.Time,
		}

		respondWithJSON(w, 201, formatChirp)
	})

	mux.HandleFunc("GET /api/chirps", func(w http.ResponseWriter, r *http.Request) {
		userID := r.URL.Query().Get("author_id")
		sortOrder := r.URL.Query().Get("sort")

		var (
			chirps []database.Chirp
			err    error
		)

		if userID == "" {
			chirps, err = apiCfg.db.GetChirps(r.Context())
		} else {
			userUUID, parseErr := uuid.Parse(userID)
			if parseErr != nil {
				respondWithError(w, http.StatusBadRequest, "Invalid user ID")
				return
			}

			chirps, err = apiCfg.db.GetChirpsByUser(r.Context(), userUUID)
		}

		if err != nil {
			log.Println("Error getting chirps:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to get chirps")
			return
		}

		if sortOrder == "desc" {
			// for i, j := 0, len(chirps)-1; i < j; i, j = i+1, j-1 {
			// 	chirps[i], chirps[j] = chirps[j], chirps[i]
			// }
			sort.Slice(chirps, func(i, j int) bool {
				return chirps[i].CreatedAt.Time.After(chirps[j].CreatedAt.Time)
			})
		}

		var formatChirps []Chirp
		for _, chirp := range chirps {
			formatChirps = append(formatChirps, Chirp{
				ID:        chirp.ID,
				UserID:    chirp.UserID,
				Body:      chirp.Body,
				CreatedAt: chirp.CreatedAt.Time,
				UpdatedAt: chirp.UpdatedAt.Time,
			})
		}
		respondWithJSON(w, 200, formatChirps)
	})

	mux.HandleFunc("GET /api/chirps/{chirpID}", func(w http.ResponseWriter, r *http.Request) {
		chirpID := r.PathValue("chirpID")

		chirpUUID, err := uuid.Parse(chirpID)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid chirp ID")
			return
		}

		chirp, err := apiCfg.db.GetChirp(r.Context(), chirpUUID)
		if err != nil {
			log.Println("Error getting chirp:", err)
			respondWithError(w, http.StatusNotFound, "Failed to get chirp")
			return
		}

		formatChirp := Chirp{
			ID:        chirp.ID,
			UserID:    chirp.UserID,
			Body:      chirp.Body,
			CreatedAt: chirp.CreatedAt.Time,
			UpdatedAt: chirp.UpdatedAt.Time,
		}
		respondWithJSON(w, 200, formatChirp)
	})

	mux.HandleFunc("POST /api/users", func(w http.ResponseWriter, r *http.Request) {
		type request struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}

		decoder := json.NewDecoder(r.Body)
		var req request
		if err := decoder.Decode(&req); err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		hashedPassword, err := auth.HashPassword(req.Password)
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Failed to hash password")
			return
		}

		newUser, err := apiCfg.db.CreateUserWithPassword(r.Context(), database.CreateUserWithPasswordParams{
			Email:          req.Email,
			HashedPassword: hashedPassword,
		})

		if err != nil {
			log.Println("Error creating user:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to create user")
			return
		}

		formatUser := User{
			ID:        newUser.ID,
			CreatedAt: newUser.CreatedAt.Time,
			UpdatedAt: newUser.UpdatedAt.Time,
			Email:     newUser.Email,
		}

		respondWithJSON(w, 201, formatUser)
	})

	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		type request struct {
			Email     string `json:"email"`
			Password  string `json:"password"`
			ExpiresIn *int   `json:"expires_in_seconds"`
		}

		decoder := json.NewDecoder(r.Body)
		var req request
		if err := decoder.Decode(&req); err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		user, err := apiCfg.db.GetUserByEmail(r.Context(), req.Email)

		if err != nil {
			log.Println("Error getting user:", err)
			respondWithError(w, http.StatusUnauthorized, "Invalid email or password")
			return
		}

		if !auth.CheckPasswordHash(req.Password, user.HashedPassword) {
			respondWithError(w, http.StatusUnauthorized, "Invalid email or password")
			return
		}

		expiresIn := time.Hour
		if req.ExpiresIn != nil && *req.ExpiresIn > 0 {
			expiresIn = time.Duration(*req.ExpiresIn) * time.Second
		}

		token, err := auth.MakeJWT(user.ID, apiCfg.secretKey, expiresIn)

		if err != nil {
			log.Println("Error creating JWT:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to create token")
			return
		}

		refreshToken := auth.MakeRefreshToken()

		newRefreshToken, err := apiCfg.db.CreateRefreshToken(r.Context(), database.CreateRefreshTokenParams{
			UserID:    user.ID,
			Token:     refreshToken,
			ExpiresAt: time.Now().Add(7 * 24 * time.Hour), // Refresh token valid for 7 days
		})

		if err != nil {
			log.Println("Error creating refresh token:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to create refresh token")
			return
		}

		formatUser := User{
			ID:           user.ID,
			CreatedAt:    user.CreatedAt.Time,
			UpdatedAt:    user.UpdatedAt.Time,
			Email:        user.Email,
			Token:        token,
			RefreshToken: newRefreshToken.Token,
			IsChirpy:     user.IsChirpy.Bool,
		}

		respondWithJSON(w, 200, formatUser)
	})

	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}

		refreshToken, err := apiCfg.db.GetRefreshTokenByToken(r.Context(), token)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}

		if time.Now().After(refreshToken.ExpiresAt) {
			respondWithError(w, http.StatusUnauthorized, "Refresh token has expired")
			return
		}

		user, err := apiCfg.db.GetUser(r.Context(), refreshToken.UserID)
		if err != nil {
			log.Println("Error getting user:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to get user")
			return
		}

		newToken, err := auth.MakeJWT(user.ID, apiCfg.secretKey, time.Hour)

		if err != nil {
			log.Println("Error creating JWT:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to create token")
			return
		}

		formatUser := User{
			ID:           user.ID,
			CreatedAt:    user.CreatedAt.Time,
			UpdatedAt:    user.UpdatedAt.Time,
			Email:        user.Email,
			Token:        newToken,
			RefreshToken: refreshToken.Token,
			IsChirpy:     user.IsChirpy.Bool,
		}

		respondWithJSON(w, 200, formatUser)
	})

	mux.HandleFunc("POST /api/revoke", func(w http.ResponseWriter, r *http.Request) {
		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}

		err = apiCfg.db.DeleteRefreshTokenByToken(r.Context(), token)
		if err != nil {
			log.Println("Error revoking refresh token:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to revoke refresh token")
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("PUT /api/users", func(w http.ResponseWriter, r *http.Request) {
		type request struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}

		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		req := request{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		userID, err := auth.ValidateJWT(token, apiCfg.secretKey)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		hashedPassword, err := auth.HashPassword(req.Password)
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Failed to hash password")
			return
		}

		updatedUser, err := apiCfg.db.UpdateUser(r.Context(), database.UpdateUserParams{
			ID:             userID,
			Email:          req.Email,
			HashedPassword: hashedPassword,
		})

		if err != nil {
			log.Println("Error updating user:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to update user")
			return
		}

		formatUser := User{
			ID:           updatedUser.ID,
			CreatedAt:    updatedUser.CreatedAt.Time,
			UpdatedAt:    updatedUser.UpdatedAt.Time,
			Email:        updatedUser.Email,
			Token:        "",
			RefreshToken: "",
			IsChirpy:     updatedUser.IsChirpy.Bool,
		}

		respondWithJSON(w, 200, formatUser)
	})

	mux.HandleFunc("DELETE /api/chirps/{chirpID}", func(w http.ResponseWriter, r *http.Request) {
		chirpID := r.PathValue("chirpID")

		chirpUUID, err := uuid.Parse(chirpID)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid chirp ID")
			return
		}

		token, err := auth.GetBearerToken(r.Header)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		userID, err := auth.ValidateJWT(token, apiCfg.secretKey)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		chirp, err := apiCfg.db.GetChirp(r.Context(), chirpUUID)
		if err != nil {
			log.Println("Error getting chirp:", err)
			respondWithError(w, http.StatusNotFound, "Chirp not found")
			return
		}

		if chirp.UserID != userID {
			respondWithError(w, http.StatusForbidden, "You are not authorized to delete this chirp")
			return
		}

		err = apiCfg.db.DeleteChirp(r.Context(), chirpUUID)
		if err != nil {
			log.Println("Error deleting chirp:", err)
			respondWithError(w, http.StatusInternalServerError, "Failed to delete chirp")
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/polka/webhooks", func(w http.ResponseWriter, r *http.Request) {
		type request struct {
			Event string `json:"event"`
			Data  struct {
				UserID uuid.UUID `json:"user_id"`
			} `json:"data"`
		}

		polkaKey, err := auth.GetAPIKey(r.Header)
		if err != nil {
			respondWithError(w, http.StatusUnauthorized, "Invalid API key")
			return
		}

		if polkaKey != apiCfg.polkaKey {
			respondWithError(w, http.StatusUnauthorized, "Invalid API key")
			return
		}

		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondWithError(w, http.StatusBadRequest, "Invalid request body")
			return
		}

		if req.Event != "user.upgraded" {
			respondWithError(w, http.StatusNoContent, "Invalid event")
			return
		}

		user, err := apiCfg.db.GetUser(r.Context(), req.Data.UserID)
		if err != nil {
			respondWithError(w, http.StatusNotFound, "User not found")
			return
		}

		_, err = apiCfg.db.UpdateUserIsChirpy(r.Context(), database.UpdateUserIsChirpyParams{
			ID:       user.ID,
			IsChirpy: sql.NullBool{Bool: true, Valid: true},
		})

		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "Failed to update user")
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	srv := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	log.Printf("Serving files from %s on port: %s\n", filepathRoot, port)
	log.Fatal(srv.ListenAndServe())
}
