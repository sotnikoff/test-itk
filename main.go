package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type api struct {
	db *pgxpool.Pool
}

type walletRequest struct {
	WalletID      *uuid.UUID `json:"walletId"`
	OperationType string     `json:"operationType"`
	Amount        int64      `json:"amount"`
}

func main() {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if err := db.Ping(ctx); err != nil {
		log.Fatal(err)
	}
	app := api{db: db}
	srv := http.Server{
		Addr:              ":8080",
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

func (a api) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/wallets/{id}", a.getBalance)
	mux.HandleFunc("POST /api/v1/wallet", a.changeBalance)
	return mux
}

func (a api) getBalance(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid wallet id")
		return
	}

	var balance int64
	err = a.db.QueryRow(r.Context(), "SELECT balance FROM wallets WHERE id = $1", id).Scan(&balance)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "wallet not found")
		return
	}
	if err != nil {
		log.Print(err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeBalance(w, balance)
}

func (a api) changeBalance(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var req walletRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.WalletID == nil || req.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "walletId and a positive amount are required")
		return
	}

	var balance int64
	switch req.OperationType {
	case "DEPOSIT":
		maxBalanceBeforeDeposit := math.MaxInt64 - req.Amount
		err = a.db.QueryRow(r.Context(), `
			INSERT INTO wallets (id, balance) VALUES ($1, $2)
			ON CONFLICT (id) DO UPDATE
			SET balance = wallets.balance + EXCLUDED.balance
			WHERE wallets.balance <= $3
			RETURNING balance`, *req.WalletID, req.Amount, maxBalanceBeforeDeposit).Scan(&balance)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "balance limit exceeded")
			return
		}

	case "WITHDRAW":
		err = a.db.QueryRow(r.Context(), `
			UPDATE wallets SET balance = balance - $2
			WHERE id = $1 AND balance >= $2
			RETURNING balance`, *req.WalletID, req.Amount).Scan(&balance)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "insufficient funds")
			return
		}

	default:
		writeError(w, http.StatusBadRequest, "invalid operation type")
		return
	}

	if err != nil {
		log.Print(err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeBalance(w, balance)
}

func writeBalance(w http.ResponseWriter, balance int64) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int64{"balance": balance})
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
