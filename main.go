package main

import (
	"bufio"
	"context"
	"database/sql"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

//go:embed templates static
var files embed.FS

type App struct {
	db *sql.DB
}

type User struct {
	ID    int
	Name  string
	Email string
	Role  string
}

func main() {
	loadEnvFile(".env")

	db, err := sql.Open("mysql", mustEnv("DB_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	db.SetConnMaxLifetime(3 * time.Minute)
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(10)
	if err := db.Ping(); err != nil {
		log.Fatalf("database tidak bisa dihubungi: %v", err)
	}

	if err := loadTemplates(); err != nil {
		log.Fatal(err)
	}

	app := &App{db: db}
	if err := app.ensureAdmin(context.Background()); err != nil {
		log.Fatal(err)
	}

	addr := env("ADDR", "127.0.0.1:8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("jalan di http://%s", addr)
	log.Fatal(srv.ListenAndServe())
}

// routes mendaftarkan semua route, lalu membungkusnya dengan middleware.
// Urutan request: securityHeaders -> limitBody -> cek CSRF -> loadUser -> handler.
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticFiles())
	a.registerAuthRoutes(mux)
	a.registerRoomRoutes(mux)
	a.registerBookingRoutes(mux)
	a.registerDashboardRoutes(mux)
	mux.HandleFunc("GET /", notFoundPage)

	csrf := http.NewCrossOriginProtection()
	return securityHeaders(limitBody(csrf.Handler(a.loadUser(mux))))
}

// staticFiles menyajikan file di folder static tanpa menampilkan daftar isi folder.
// Server file hanya diberi folder static, jadi "/static/%2e%2e/templates/" tidak bisa
// keluar dari folder itu.
func staticFiles() http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		log.Fatal(err)
	}
	fileServer := http.StripPrefix("/static/", http.FileServerFS(static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

// loadEnvFile membaca file KEY=VALUE. Variabel yang sudah ada di environment tidak ditimpa.
func loadEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, strings.TrimSpace(value))
		}
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("%s belum diisi, lihat .env.example", key)
	}
	return v
}
