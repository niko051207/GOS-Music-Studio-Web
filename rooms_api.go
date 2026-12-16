package main

// Anggota 1 (nur33eee): Secure API ruangan dan validasi input.
// Validasi (validateRoom, validateEquipment) dipakai juga oleh handler web admin
// di rooms.go supaya aturannya satu sumber.

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

const (
	maxRoomName  = 100
	maxRoomDesc  = 2000
	maxRoomPrice = 100_000_000
	maxEquipName = 100
	maxEquipQty  = 1000
)

// roomInput dipakai body JSON API. Handler web mengisinya dari form.
type roomInput struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	PricePerHour int    `json:"price_per_hour"`
	IsActive     *bool  `json:"is_active"` // nil = tidak diubah (PUT) / aktif (POST)
}

type equipmentJSON struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

type roomJSON struct {
	ID           int             `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	PricePerHour int             `json:"price_per_hour"`
	IsActive     bool            `json:"is_active"`
	Equipment    []equipmentJSON `json:"equipment"`
}

// validateRoom merapikan input (trim) lalu memeriksanya.
// Pesan error aman ditampilkan ke pengguna.
func validateRoom(in *roomInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)

	if in.Name == "" {
		return errors.New("nama ruangan wajib diisi")
	}
	if utf8.RuneCountInString(in.Name) > maxRoomName {
		return errors.New("nama ruangan maksimal 100 karakter")
	}
	if utf8.RuneCountInString(in.Description) > maxRoomDesc {
		return errors.New("deskripsi maksimal 2000 karakter")
	}
	if in.PricePerHour <= 0 {
		return errors.New("harga per jam harus lebih dari 0")
	}
	if in.PricePerHour > maxRoomPrice {
		return errors.New("harga per jam terlalu besar")
	}
	return nil
}

// validateEquipment dipakai handler web admin untuk alat.
func validateEquipment(name string, quantity int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("nama alat wajib diisi")
	}
	if utf8.RuneCountInString(name) > maxEquipName {
		return "", errors.New("nama alat maksimal 100 karakter")
	}
	if quantity <= 0 {
		return "", errors.New("jumlah alat harus lebih dari 0")
	}
	if quantity > maxEquipQty {
		return "", errors.New("jumlah alat terlalu besar")
	}
	return name, nil
}

func (a *App) registerRoomAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/rooms", requireLogin(a.apiListRooms))
	mux.HandleFunc("GET /api/rooms/{id}", requireLogin(a.apiGetRoom))
	mux.HandleFunc("POST /api/rooms", requireLogin(requireAdmin(a.apiCreateRoom)))
	mux.HandleFunc("PUT /api/rooms/{id}", requireLogin(requireAdmin(a.apiUpdateRoom)))
	mux.HandleFunc("DELETE /api/rooms/{id}", requireLogin(requireAdmin(a.apiDeleteRoom)))
}

func isAdminUser(r *http.Request) bool {
	u := currentUser(r)
	return u != nil && u.Role == "admin"
}

func roomIDFromPath(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil && id > 0
}

func (a *App) apiListRooms(w http.ResponseWriter, r *http.Request) {
	query := `SELECT id, name, description, price_per_hour, is_active FROM rooms`
	if !isAdminUser(r) {
		query += ` WHERE is_active = TRUE`
	}
	query += ` ORDER BY id`

	rows, err := a.db.QueryContext(r.Context(), query)
	if err != nil {
		serverError(w, r, err)
		return
	}
	defer rows.Close()

	rooms := []roomJSON{}
	index := map[int]int{}
	for rows.Next() {
		var rm roomJSON
		if err := rows.Scan(&rm.ID, &rm.Name, &rm.Description, &rm.PricePerHour, &rm.IsActive); err != nil {
			serverError(w, r, err)
			return
		}
		rm.Equipment = []equipmentJSON{}
		index[rm.ID] = len(rooms)
		rooms = append(rooms, rm)
	}
	if err := rows.Err(); err != nil {
		serverError(w, r, err)
		return
	}

	eqRows, err := a.db.QueryContext(r.Context(),
		`SELECT id, room_id, name, quantity FROM equipment ORDER BY id`)
	if err != nil {
		serverError(w, r, err)
		return
	}
	defer eqRows.Close()
	for eqRows.Next() {
		var e equipmentJSON
		var roomID int
		if err := eqRows.Scan(&e.ID, &roomID, &e.Name, &e.Quantity); err != nil {
			serverError(w, r, err)
			return
		}
		if i, ok := index[roomID]; ok {
			rooms[i].Equipment = append(rooms[i].Equipment, e)
		}
	}
	if err := eqRows.Err(); err != nil {
		serverError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, rooms)
}

// loadRoom mengembalikan sql.ErrNoRows kalau tidak ada.
func (a *App) loadRoom(r *http.Request, id int) (*roomJSON, error) {
	var rm roomJSON
	err := a.db.QueryRowContext(r.Context(),
		`SELECT id, name, description, price_per_hour, is_active FROM rooms WHERE id = ?`, id).
		Scan(&rm.ID, &rm.Name, &rm.Description, &rm.PricePerHour, &rm.IsActive)
	if err != nil {
		return nil, err
	}
	rm.Equipment = []equipmentJSON{}

	rows, err := a.db.QueryContext(r.Context(),
		`SELECT id, name, quantity FROM equipment WHERE room_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e equipmentJSON
		if err := rows.Scan(&e.ID, &e.Name, &e.Quantity); err != nil {
			return nil, err
		}
		rm.Equipment = append(rm.Equipment, e)
	}
	return &rm, rows.Err()
}

func (a *App) apiGetRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := roomIDFromPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}
	rm, err := a.loadRoom(r, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !rm.IsActive && !isAdminUser(r)) {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rm)
}

func (a *App) apiCreateRoom(w http.ResponseWriter, r *http.Request) {
	var in roomInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "data tidak valid")
		return
	}
	if err := validateRoom(&in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}

	res, err := a.db.ExecContext(r.Context(),
		`INSERT INTO rooms (name, description, price_per_hour, is_active) VALUES (?, ?, ?, ?)`,
		in.Name, in.Description, in.PricePerHour, active)
	if err != nil {
		serverError(w, r, err)
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		serverError(w, r, err)
		return
	}
	rm, err := a.loadRoom(r, int(id))
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rm)
}

func (a *App) apiUpdateRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := roomIDFromPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}
	var in roomInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "data tidak valid")
		return
	}
	if err := validateRoom(&in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var exists int
	err := a.db.QueryRowContext(r.Context(), `SELECT id FROM rooms WHERE id = ?`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}

	active := sql.NullBool{}
	if in.IsActive != nil {
		active = sql.NullBool{Bool: *in.IsActive, Valid: true}
	}
	_, err = a.db.ExecContext(r.Context(),
		`UPDATE rooms SET name = ?, description = ?, price_per_hour = ?,
		 is_active = COALESCE(?, is_active) WHERE id = ?`,
		in.Name, in.Description, in.PricePerHour, active, id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	rm, err := a.loadRoom(r, id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rm)
}

// Ruangan yang sudah punya booking tidak dihapus, hanya dinonaktifkan.
// Foreign key bookings.room_id menolak DELETE (error 1451), jadi tidak ada
// race antara cek dan hapus.
func (a *App) apiDeleteRoom(w http.ResponseWriter, r *http.Request) {
	id, ok := roomIDFromPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}

	res, err := a.db.ExecContext(r.Context(), `DELETE FROM rooms WHERE id = ?`, id)
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1451 {
			if _, err := a.db.ExecContext(r.Context(),
				`UPDATE rooms SET is_active = FALSE WHERE id = ?`, id); err != nil {
				serverError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"status": "deactivated"})
			return
		}
		serverError(w, r, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		serverError(w, r, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "ruangan tidak ditemukan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}