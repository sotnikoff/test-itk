package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func operation(id, kind string, amount int64) string {
	return fmt.Sprintf(`{"walletId":%q,"operationType":%q,"amount":%d}`, id, kind, amount)
}

func TestInvalidInput(t *testing.T) {
	h := api{}.routes()
	if w := request(h, "GET", "/api/v1/wallets/bad-id", ""); w.Code != 400 {
		t.Errorf("invalid UUID: got %d", w.Code)
	}
	id := uuid.NewString()
	for _, body := range []string{
		`{`,
		`{"operationType":"DEPOSIT","amount":1}`,
		`{"walletId":null,"operationType":"DEPOSIT","amount":1}`,
		`{"walletId":"` + id + `","operationType":"DEPOSIT","amount":1.5}`,
		operation("bad", "DEPOSIT", 1),
		operation(id, "DEPOSIT", 0),
		operation(id, "WITHDRAW", -1),
		operation(id, "OTHER", 1),
		operation(id, "DEPOSIT", 1) + "{}",
	} {
		if w := request(h, "POST", "/api/v1/wallet", body); w.Code != 400 {
			t.Errorf("%s: got %d, want 400", body, w.Code)
		}
	}
}

func testWallet(t *testing.T) (http.Handler, string) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("set DATABASE_URL or run docker compose run --rm --build test")
	}
	db, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	t.Cleanup(func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM wallets WHERE id = $1", id); err != nil {
			t.Error(err)
		}
		db.Close()
	})
	return api{db}.routes(), id
}

func TestWallet(t *testing.T) {
	h, id := testWallet(t)
	get := "/api/v1/wallets/" + id
	post := "/api/v1/wallet"
	for _, tc := range []struct {
		method, path, body string
		status, balance    int
	}{
		{"GET", get, "", 404, 0},
		{"POST", post, operation(id, "WITHDRAW", 1), 409, 0},
		{"POST", post, operation(id, "DEPOSIT", 1000), 200, 1000},
		{"POST", post, operation(id, "DEPOSIT", 100), 200, 1100},
		{"POST", post, operation(id, "WITHDRAW", 800), 200, 300},
		{"POST", post, operation(id, "WITHDRAW", 301), 409, 0},
		{"POST", post, operation(id, "DEPOSIT", math.MaxInt64), 409, 0},
		{"GET", get, "", 200, 300},
	} {
		w := request(h, tc.method, tc.path, tc.body)
		want := fmt.Sprintf(`{"balance":%d}`, tc.balance)
		if w.Code != tc.status {
			t.Fatalf("%s %s: got %d %s, want %d", tc.method, tc.body, w.Code, w.Body, tc.status)
		}
		if tc.status == 200 && strings.TrimSpace(w.Body.String()) != want {
			t.Fatalf("%s %s: got %s, want %s", tc.method, tc.body, w.Body, want)
		}
	}
}

func TestConcurrentWithdrawals(t *testing.T) {
	h, id := testWallet(t)
	deposit := operation(id, "DEPOSIT", 50)
	if w := request(h, "POST", "/api/v1/wallet", deposit); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}

	withdraw := operation(id, "WITHDRAW", 1)
	results := make(chan int, 100)
	for range 100 {
		go func() { results <- request(h, "POST", "/api/v1/wallet", withdraw).Code }()
	}
	counts := make(map[int]int)
	for range 100 {
		counts[<-results]++
	}
	if counts[200] != 50 || counts[409] != 50 {
		t.Fatalf("unexpected statuses: %v", counts)
	}
	w := request(h, "GET", "/api/v1/wallets/"+id, "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"balance":0}` {
		t.Fatal(w.Code, w.Body)
	}
}
