package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

// Anggota 1 (nur33eee): ruangan. Lihat docs/DESAIN.md bagian 7.
// Aturan validasi ada di rooms_api.go (validateRoom, validateEquipment)
// dan dipakai bersama oleh handler web di sini dan API.

func (a *App) registerRoomRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", a.homePage)
	mux.HandleFunc("GET /rooms/{id}", a.roomDetail)

	admin := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, requireAdmin(h))
	}
	admin("GET /admin/rooms", a.adminRoomList)
	admin("GET /admin/rooms/new", a.adminRoomNew)
	admin("POST /admin/rooms", a.adminRoomCreate)
	admin("GET /admin/rooms/{id}/edit", a.adminRoomEdit)
	admin("POST /admin/rooms/{id}", a.adminRoomUpdate)
	admin("POST /admin/rooms/{id}/delete", a.adminRoomDelete)
	admin("POST /admin/rooms/{id}/equipment", a.adminEquipmentAdd)
	admin("POST /admin/rooms/{id}/equipment/{eid}", a.adminEquipmentUpdate)
	admin("POST /admin/rooms/{id}/equipment/{eid}/delete", a.adminEquipmentDelete)

	a.registerRoomAPIRoutes(mux)
}

// ---- Data untuk template ----

type homeData struct {
	Rooms    []roomJSON
	MapURL   string // kosong kalau peta tidak tersedia
	Address  string
	FreeDate string // tanggal untuk Free, 2006-01-02
	FreeText string // "hari ini" atau "besok"
	Free     map[int][]int
	Holiday  string // nama hari libur pada FreeDate, studio tutup
}

type roomDetailData struct {
	Room    *roomJSON
	Reviews []Review
}

type adminListData struct {
	Requests []bookingRequest // menunggu persetujuan, dari bookings_approval.go
	Rooms    []roomJSON
	Notice   string
	Error    string
}

// roomFormData dipakai halaman tambah dan ubah ruangan.
// Room nil berarti ruangan baru (bagian alat tidak tampil).
type roomFormData struct {
	Room        *roomJSON
	Action      string
	Name        string
	Description string
	Price       string // string supaya isian yang salah tetap tampil lagi
	IsActive    bool
	Error       string
	Saved       bool
	EquipError  string
	EquipName   string
	EquipQty    string
}

// Pesan setelah hapus. Hanya kunci ini yang diterima dari query string.
var roomNotices = map[string]string{
	"deleted":     "Ruangan dihapus.",
	"deactivated": "Ruangan sudah punya booking, jadi dinonaktifkan dan tidak dihapus.",
}

// ---- Halaman customer ----

func (a *App) homePage(w http.ResponseWriter, r *http.Request) {
	rooms, err := a.roomList(r.Context(), true)
	if err != nil {
		serverError(w, r, err)
		return
	}
	now := time.Now()
	date := firstBookableDay(now)
	taken, err := a.takenHours(r.Context(), date, 0)
	if err != nil {
		serverError(w, r, err)
		return
	}
	free := map[int][]int{}
	for i, room := range rooms {
		// roomList tidak memuat alat, sedangkan beranda menampilkannya.
		full, err := a.loadRoom(r, room.ID)
		if err != nil {
			serverError(w, r, err)
			return
		}
		rooms[i].Equipment = full.Equipment
		unavailable := addPastHours(taken[room.ID], date, now)
		for h := openHour; h < closeHour; h++ {
			if !unavailable[h] {
				free[room.ID] = append(free[room.ID], h)
			}
		}
	}
	freeText := "besok"
	if date.Format(time.DateOnly) == now.In(wib).Format(time.DateOnly) {
		freeText = "hari ini"
	}
	m := studioMap()
	render(w, r, "home", homeData{
		Rooms: rooms, MapURL: m.embedURL(r.Context()), Address: m.address,
		FreeDate: date.Format(time.DateOnly), FreeText: freeText, Free: free,
		Holiday: holidays.name(r.Context(), date),
	})
}

func (a *App) roomDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := roomIDFromPath(r)
	if !ok {
		roomNotFound(w, r)
		return
	}
	room, err := a.loadRoom(r, id)
	// Ruangan nonaktif dianggap tidak ada bagi customer.
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !room.IsActive && !isAdminUser(r)) {
		roomNotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	reviews, err := a.reviewsByRoom(r.Context(), id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	render(w, r, "rooms_detail", roomDetailData{Room: room, Reviews: reviews})
}

// ---- Admin: ruangan ----

func (a *App) adminRoomList(w http.ResponseWriter, r *http.Request) {
	rooms, err := a.roomList(r.Context(), false)
	if err != nil {
		serverError(w, r, err)
		return
	}
	requests, err := a.bookingRequests(r.Context(), time.Now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	msg := r.URL.Query().Get("msg")
	render(w, r, "rooms_admin", adminListData{
		Requests: requests, Rooms: rooms,
		Notice: cmp.Or(roomNotices[msg], requestNotices[msg]), Error: requestErrors[msg],
	})
}

func (a *App) adminRoomNew(w http.ResponseWriter, r *http.Request) {
	render(w, r, "rooms_form", roomFormData{Action: "/admin/rooms", IsActive: true})
}

func (a *App) adminRoomCreate(w http.ResponseWriter, r *http.Request) {
	in, err := parseRoomForm(r)
	if err != nil {
		renderStatus(w, r, http.StatusBadRequest, "rooms_form", formFromRequest(r, nil, formMessage(err)))
		return
	}
	res, err := a.db.ExecContext(r.Context(),
		`INSERT INTO rooms (name, description, price_per_hour, is_active) VALUES (?, ?, ?, ?)`,
		in.Name, in.Description, in.PricePerHour, *in.IsActive)
	if err != nil {
		serverError(w, r, err)
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		serverError(w, r, err)
		return
	}
	// Langsung ke halaman ubah supaya admin bisa menambah alat.
	http.Redirect(w, r, fmt.Sprintf("/admin/rooms/%d/edit?ok=1", id), http.StatusSeeOther)
}

func (a *App) adminRoomEdit(w http.ResponseWriter, r *http.Request) {
	room, ok := a.adminRoom(w, r)
	if !ok {
		return
	}
	data := formFromRoom(room)
	data.Saved = r.URL.Query().Get("ok") == "1"
	render(w, r, "rooms_form", data)
}

func (a *App) adminRoomUpdate(w http.ResponseWriter, r *http.Request) {
	room, ok := a.adminRoom(w, r)
	if !ok {
		return
	}
	in, err := parseRoomForm(r)
	if err != nil {
		renderStatus(w, r, http.StatusBadRequest, "rooms_form", formFromRequest(r, room, formMessage(err)))
		return
	}
	_, err = a.db.ExecContext(r.Context(),
		`UPDATE rooms SET name = ?, description = ?, price_per_hour = ?, is_active = ? WHERE id = ?`,
		in.Name, in.Description, in.PricePerHour, *in.IsActive, room.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/rooms/%d/edit?ok=1", room.ID), http.StatusSeeOther)
}

// adminRoomDelete menghapus ruangan. Kalau sudah punya booking, foreign key
// menolak (error 1451) dan ruangan hanya dinonaktifkan.
func (a *App) adminRoomDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := roomIDFromPath(r)
	if !ok {
		roomNotFound(w, r)
		return
	}
	notice := "deleted"
	res, err := a.db.ExecContext(r.Context(), `DELETE FROM rooms WHERE id = ?`, id)
	if err != nil {
		var me *mysql.MySQLError
		if !errors.As(err, &me) || me.Number != 1451 {
			serverError(w, r, err)
			return
		}
		if _, err := a.db.ExecContext(r.Context(),
			`UPDATE rooms SET is_active = FALSE WHERE id = ?`, id); err != nil {
			serverError(w, r, err)
			return
		}
		notice = "deactivated"
	} else {
		n, err := res.RowsAffected()
		if err != nil {
			serverError(w, r, err)
			return
		}
		if n == 0 {
			roomNotFound(w, r)
			return
		}
	}
	http.Redirect(w, r, "/admin/rooms?msg="+notice, http.StatusSeeOther)
}

// ---- Admin: alat ----

func (a *App) adminEquipmentAdd(w http.ResponseWriter, r *http.Request) {
	room, ok := a.adminRoom(w, r)
	if !ok {
		return
	}
	name, qty, err := parseEquipment(r.FormValue("name"), r.FormValue("quantity"))
	if err != nil {
		data := formFromRoom(room)
		data.EquipError = formMessage(err)
		data.EquipName = r.FormValue("name")
		data.EquipQty = r.FormValue("quantity")
		renderStatus(w, r, http.StatusBadRequest, "rooms_form", data)
		return
	}
	_, err = a.db.ExecContext(r.Context(),
		`INSERT INTO equipment (room_id, name, quantity) VALUES (?, ?, ?)`, room.ID, name, qty)
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/rooms/%d/edit?ok=1#alat", room.ID), http.StatusSeeOther)
}

func (a *App) adminEquipmentUpdate(w http.ResponseWriter, r *http.Request) {
	room, ok := a.adminRoom(w, r)
	if !ok {
		return
	}
	eid, ok := pathInt(r, "eid")
	if !ok || !hasEquipment(room, eid) {
		equipmentNotFound(w, r)
		return
	}
	name, qty, err := parseEquipment(r.FormValue("name"), r.FormValue("quantity"))
	if err != nil {
		data := formFromRoom(room)
		data.EquipError = formMessage(err)
		renderStatus(w, r, http.StatusBadRequest, "rooms_form", data)
		return
	}
	_, err = a.db.ExecContext(r.Context(),
		`UPDATE equipment SET name = ?, quantity = ? WHERE id = ? AND room_id = ?`, name, qty, eid, room.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/rooms/%d/edit?ok=1#alat", room.ID), http.StatusSeeOther)
}

func (a *App) adminEquipmentDelete(w http.ResponseWriter, r *http.Request) {
	room, ok := a.adminRoom(w, r)
	if !ok {
		return
	}
	eid, ok := pathInt(r, "eid")
	if !ok || !hasEquipment(room, eid) {
		equipmentNotFound(w, r)
		return
	}
	_, err := a.db.ExecContext(r.Context(),
		`DELETE FROM equipment WHERE id = ? AND room_id = ?`, eid, room.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/rooms/%d/edit?ok=1#alat", room.ID), http.StatusSeeOther)
}

// ---- Helper ----

// roomList mengambil ruangan tanpa alat. onlyActive true untuk halaman customer.
func (a *App) roomList(ctx context.Context, onlyActive bool) ([]roomJSON, error) {
	query := `SELECT id, name, description, price_per_hour, is_active FROM rooms`
	if onlyActive {
		query += ` WHERE is_active = TRUE`
	}
	rows, err := a.db.QueryContext(ctx, query+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rooms []roomJSON
	for rows.Next() {
		var rm roomJSON
		if err := rows.Scan(&rm.ID, &rm.Name, &rm.Description, &rm.PricePerHour, &rm.IsActive); err != nil {
			return nil, err
		}
		rooms = append(rooms, rm)
	}
	return rooms, rows.Err()
}

// adminRoom membaca {id} dari path lalu memuat ruangannya (dengan alat).
// Kalau tidak ada, jawaban sudah dikirim dan ok bernilai false.
func (a *App) adminRoom(w http.ResponseWriter, r *http.Request) (*roomJSON, bool) {
	id, ok := roomIDFromPath(r)
	if !ok {
		roomNotFound(w, r)
		return nil, false
	}
	room, err := a.loadRoom(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		roomNotFound(w, r)
		return nil, false
	}
	if err != nil {
		serverError(w, r, err)
		return nil, false
	}
	return room, true
}

func roomNotFound(w http.ResponseWriter, r *http.Request) {
	errorPage(w, r, http.StatusNotFound, "Ruangan tidak ditemukan.")
}

func equipmentNotFound(w http.ResponseWriter, r *http.Request) {
	errorPage(w, r, http.StatusNotFound, "Alat tidak ditemukan.")
}

func pathInt(r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	return n, err == nil && n > 0
}

// hasEquipment memastikan alat itu milik ruangan, supaya id alat ruangan lain tidak bisa diubah.
func hasEquipment(room *roomJSON, equipmentID int) bool {
	return slices.ContainsFunc(room.Equipment, func(e equipmentJSON) bool { return e.ID == equipmentID })
}

// parseRoomForm membaca form ruangan lalu memvalidasinya dengan aturan yang sama dengan API.
func parseRoomForm(r *http.Request) (roomInput, error) {
	active := r.FormValue("is_active") == "on"
	in := roomInput{
		Name:        r.FormValue("name"),
		Description: r.FormValue("description"),
		IsActive:    &active,
	}
	price, err := strconv.Atoi(strings.TrimSpace(r.FormValue("price_per_hour")))
	if err != nil {
		return in, errors.New("harga per jam harus berupa angka")
	}
	in.PricePerHour = price
	return in, validateRoom(&in)
}

func parseEquipment(name, quantity string) (string, int, error) {
	qty, err := strconv.Atoi(strings.TrimSpace(quantity))
	if err != nil {
		return "", 0, errors.New("jumlah alat harus berupa angka")
	}
	name, err = validateEquipment(name, qty)
	return name, qty, err
}

func formFromRoom(room *roomJSON) roomFormData {
	return roomFormData{
		Room:        room,
		Action:      fmt.Sprintf("/admin/rooms/%d", room.ID),
		Name:        room.Name,
		Description: room.Description,
		Price:       strconv.Itoa(room.PricePerHour),
		IsActive:    room.IsActive,
	}
}

// formFromRequest mengisi ulang form dengan isian pengguna yang salah.
func formFromRequest(r *http.Request, room *roomJSON, msg string) roomFormData {
	data := roomFormData{
		Action:      "/admin/rooms",
		Name:        r.FormValue("name"),
		Description: r.FormValue("description"),
		Price:       r.FormValue("price_per_hour"),
		IsActive:    r.FormValue("is_active") == "on",
		Error:       msg,
	}
	if room != nil {
		data.Room = room
		data.Action = fmt.Sprintf("/admin/rooms/%d", room.ID)
	}
	return data
}

// formMessage mengubah pesan validasi ("nama ruangan wajib diisi") menjadi kalimat untuk tampilan.
func formMessage(err error) string {
	s := err.Error()
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return strings.ToUpper(string(r)) + s[size:] + "."
}

// ---- Peta lokasi studio (Nominatim) ----

const (
	nominatimURL  = "https://nominatim.openstreetmap.org/search"
	mapUserAgent  = "GOS-Music-Studio/1.0 (proyek kuliah Pemrograman Web)"
	mapRetryAfter = time.Minute
)

// studioMap dibuat saat pertama dipakai, setelah .env dibaca di main.
var studioMap = sync.OnceValue(func() *mapCache {
	return newMapCache(nominatimURL, os.Getenv("STUDIO_ADDRESS"))
})

// mapCache mencari koordinat STUDIO_ADDRESS di Nominatim sekali saja, lalu menyimpan
// hasilnya. Kebijakan Nominatim melarang memanggilnya di setiap request. Kalau gagal,
// pencarian diulang paling cepat satu menit kemudian, dan sementara itu halaman
// tampil tanpa peta.
type mapCache struct {
	searchURL string
	address   string
	client    *http.Client

	mu       sync.Mutex
	embed    string
	failedAt time.Time
}

func newMapCache(searchURL, address string) *mapCache {
	return &mapCache{
		searchURL: searchURL,
		address:   strings.TrimSpace(address),
		client:    &http.Client{Timeout: 5 * time.Second},
	}
}

// embedURL mengembalikan alamat embed OpenStreetMap, atau "" kalau peta tidak tersedia.
// Kunci ditahan selama pencarian (maksimal 5 detik), jadi request lain menunggu
// satu hasil yang sama, bukan memanggil Nominatim bersamaan.
func (m *mapCache) embedURL(ctx context.Context) string {
	if m.address == "" {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.embed != "" {
		return m.embed
	}
	if !m.failedAt.IsZero() && time.Since(m.failedAt) < mapRetryAfter {
		return ""
	}
	// Pencarian tidak ikut batal kalau pengunjung pertama menutup halaman.
	embed, err := m.fetch(context.WithoutCancel(ctx))
	if err != nil {
		log.Printf("peta studio: %v", err)
		m.failedAt = time.Now()
		return ""
	}
	m.embed = embed
	return embed
}

func (m *mapCache) fetch(ctx context.Context) (string, error) {
	q := url.Values{"format": {"jsonv2"}, "limit": {"1"}, "q": {m.address}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.searchURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", mapUserAgent)
	resp, err := m.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	var list []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(&list); err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", errors.New("alamat tidak ditemukan")
	}
	lat, errLat := strconv.ParseFloat(list[0].Lat, 64)
	lon, errLon := strconv.ParseFloat(list[0].Lon, 64)
	// Bentuk !(a && b) juga menolak NaN.
	if errLat != nil || errLon != nil || !(lat >= -90 && lat <= 90) || !(lon >= -180 && lon <= 180) {
		return "", errors.New("koordinat tidak valid")
	}
	return osmEmbedURL(lat, lon), nil
}

// osmEmbedURL dibangun hanya dari dua angka yang sudah diperiksa, tidak dari teks luar.
func osmEmbedURL(lat, lon float64) string {
	const margin = 0.004
	bbox := fmt.Sprintf("%.6f,%.6f,%.6f,%.6f", lon-margin, lat-margin, lon+margin, lat+margin)
	marker := fmt.Sprintf("%.6f,%.6f", lat, lon)
	return "https://www.openstreetmap.org/export/embed.html?bbox=" + url.QueryEscape(bbox) +
		"&layer=mapnik&marker=" + url.QueryEscape(marker)
}