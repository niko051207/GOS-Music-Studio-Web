package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"
)

var pages map[string]*template.Template

// loadTemplates menggabungkan layout.html dengan tiap halaman di folder templates.
// Nama halaman = nama file tanpa .html, contoh "home" untuk templates/home.html.
func loadTemplates() error {
	names, err := fs.Glob(files, "templates/*.html")
	if err != nil {
		return err
	}
	pages = map[string]*template.Template{}
	for _, name := range names {
		if path.Base(name) == "layout.html" {
			continue
		}
		t, err := template.New("layout.html").Funcs(templateFuncs).ParseFS(files, "templates/layout.html", name)
		if err != nil {
			return fmt.Errorf("template %s: %w", name, err)
		}
		pages[strings.TrimSuffix(path.Base(name), ".html")] = t
	}
	return nil
}

var templateFuncs = template.FuncMap{
	"add":       func(a, b int) int { return a + b },
	"jam":       clockHour,
	"tanggal":   longDate,
	"roomPhoto": roomPhoto,
	// rupiah mengubah 75000 menjadi "Rp75.000".
	"rupiah": func(n int) string {
		s := fmt.Sprint(n)
		var b strings.Builder
		for i, c := range s {
			if i > 0 && (len(s)-i)%3 == 0 {
				b.WriteByte('.')
			}
			b.WriteRune(c)
		}
		return "Rp" + b.String()
	},
}

// roomPhoto mengembalikan alamat foto ruangan, atau "" kalau belum ada.
// Foto ditaruh manual di static/img/ruang-<id>.jpg karena upload foto di luar cakupan.
func roomPhoto(id int) string {
	name := fmt.Sprintf("static/img/ruang-%d.jpg", id)
	if _, err := fs.Stat(files, name); err != nil {
		return ""
	}
	return "/" + name
}

// render menampilkan halaman. Di template, data halaman ada di .Data dan user yang login di .User.
func render(w http.ResponseWriter, r *http.Request, page string, data any) {
	renderStatus(w, r, http.StatusOK, page, data)
}

// renderStatus sama dengan render, dengan status HTTP selain 200. Contoh: 400 untuk form yang salah.
func renderStatus(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	t, ok := pages[page]
	if !ok {
		serverError(w, r, fmt.Errorf("halaman %q tidak ada", page))
		return
	}

	var buf bytes.Buffer
	err := t.Execute(&buf, struct {
		User *User
		Data any
		Path string // dipakai layout untuk menandai menu yang aktif
	}{currentUser(r), data, r.URL.Path})
	if err != nil {
		serverError(w, r, fmt.Errorf("render %s: %w", page, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// errorPage menampilkan pesan kesalahan di halaman web. API memakai writeError.
func errorPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	renderStatus(w, r, status, "error", message)
}

// notFoundPage juga menangani semua alamat GET yang tidak terdaftar.
func notFoundPage(w http.ResponseWriter, r *http.Request) {
	if isAPI(r) {
		writeError(w, http.StatusNotFound, "Alamat tidak ditemukan.")
		return
	}
	errorPage(w, r, http.StatusNotFound, "Halaman tidak ditemukan.")
}

// serverError mencatat detail error di log dan hanya mengirim pesan umum ke user.
func serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	const msg = "Terjadi kesalahan di server."
	if isAPI(r) {
		writeError(w, http.StatusInternalServerError, msg)
		return
	}
	http.Error(w, msg, http.StatusInternalServerError)
}

const maxBodySize = 1 << 20 // 1 MB

// readJSON membaca body JSON ke v. Body lebih dari 1 MB, field tak dikenal,
// atau lebih dari satu objek JSON ditolak.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("format JSON tidak valid")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body hanya boleh berisi satu objek JSON")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON: %v", err)
	}
}

// writeError mengirim {"error": "..."}. Jangan masukkan detail error internal ke message.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
