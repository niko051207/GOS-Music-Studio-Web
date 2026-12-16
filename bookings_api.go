package main

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Anggota 2 (niko051207): API booking. Aturan dan akses database memakai fungsi
// yang sama dengan halaman web di bookings.go.

func (a *App) registerBookingAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bookings", requireLogin(a.apiListBookings))
	mux.HandleFunc("POST /api/bookings", requireLogin(bookingLimit.wrap(a.apiCreateBooking)))
	mux.HandleFunc("PUT /api/bookings/{id}", requireLogin(a.apiRescheduleBooking))
	mux.HandleFunc("DELETE /api/bookings/{id}", requireLogin(a.apiCancelBooking))
}

// slotInput adalah jadwal di body JSON. Tidak ada harga, status, atau pemilik,
// jadi mengirim field itu ditolak oleh readJSON.
type slotInput struct {
	Date      string `json:"date"`
	StartHour int    `json:"start_hour"`
	EndHour   int    `json:"end_hour"`
}

type bookingJSON struct {
	ID         int    `json:"id"`
	RoomID     int    `json:"room_id"`
	RoomName   string `json:"room_name"`
	Date       string `json:"date"`
	StartHour  int    `json:"start_hour"`
	EndHour    int    `json:"end_hour"`
	TotalPrice int    `json:"total_price"`
	Status     string `json:"status"`

	Request *requestJSON `json:"request"` // null kalau tidak ada permintaan
}

// requestJSON adalah permintaan ubah jadwal atau batal untuk booking yang sudah disetujui.
// Jadwal dan harga hanya terisi untuk type "reschedule".
type requestJSON struct {
	Type       string `json:"type"`
	Date       string `json:"date,omitempty"`
	StartHour  int    `json:"start_hour,omitempty"`
	EndHour    int    `json:"end_hour,omitempty"`
	TotalPrice int    `json:"total_price,omitempty"`
}

func toBookingJSON(b Booking) bookingJSON {
	out := bookingJSON{
		ID:         b.ID,
		RoomID:     b.RoomID,
		RoomName:   b.RoomName,
		Date:       b.Date.Format(time.DateOnly),
		StartHour:  b.StartHour,
		EndHour:    b.EndHour,
		TotalPrice: b.TotalPrice,
		Status:     b.Status,
	}
	if b.Request != reqNone {
		out.Request = &requestJSON{Type: b.Request}
	}
	if b.Request == reqReschedule {
		out.Request.Date = b.NewDate.Format(time.DateOnly)
		out.Request.StartHour, out.Request.EndHour = b.NewStartHour, b.NewEndHour
		out.Request.TotalPrice = b.NewTotalPrice
	}
	return out
}

func (a *App) apiListBookings(w http.ResponseWriter, r *http.Request) {
	bookings, err := a.bookingsByUser(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	list := make([]bookingJSON, 0, len(bookings))
	for _, b := range bookings {
		list = append(list, toBookingJSON(b))
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *App) apiCreateBooking(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RoomID int `json:"room_id"`
		slotInput
	}
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	date, ok := parseDate(in.Date)
	if !ok {
		writeError(w, http.StatusBadRequest, msgInvalidDate)
		return
	}
	id, err := a.createBooking(r.Context(), currentUser(r).ID, in.RoomID, date, in.StartHour, in.EndHour)
	if err != nil {
		apiBookingFailed(w, r, err)
		return
	}
	a.writeBooking(w, r, http.StatusCreated, int(id))
}

func (a *App) apiRescheduleBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		apiBookingFailed(w, r, errBookingNotFound)
		return
	}
	var in slotInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	date, ok := parseDate(in.Date)
	if !ok {
		writeError(w, http.StatusBadRequest, msgInvalidDate)
		return
	}
	err := a.rescheduleBooking(r.Context(), id, currentUser(r).ID, date, in.StartHour, in.EndHour)
	if err != nil {
		apiBookingFailed(w, r, err)
		return
	}
	a.writeBooking(w, r, http.StatusOK, id)
}

func (a *App) apiCancelBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		apiBookingFailed(w, r, errBookingNotFound)
		return
	}
	if err := a.cancelBooking(r.Context(), id, currentUser(r).ID); err != nil {
		apiBookingFailed(w, r, err)
		return
	}
	a.writeBooking(w, r, http.StatusOK, id)
}

// writeBooking mengirim isi booking terbaru setelah dibuat, diubah, atau dibatalkan.
func (a *App) writeBooking(w http.ResponseWriter, r *http.Request, status, id int) {
	b, err := a.bookingByOwner(r.Context(), id, currentUser(r).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, status, toBookingJSON(b))
}

func apiBookingFailed(w http.ResponseWriter, r *http.Request, err error) {
	var userErr bookingError
	switch {
	case errors.Is(err, errBookingNotFound):
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan")
	case errors.As(err, &userErr):
		writeError(w, userErr.status(), userErr.Error())
	default:
		serverError(w, r, err)
	}
}

// bookingsByUser mengambil semua booking milik satu user, yang terbaru di atas.
func (a *App) bookingsByUser(ctx context.Context, userID int) ([]Booking, error) {
	rows, err := a.db.QueryContext(ctx, `
		SELECT `+bookingColumns+`
		FROM bookings b JOIN rooms r ON r.id = b.room_id
		WHERE b.user_id = ?
		ORDER BY b.date DESC, b.start_hour DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Booking
	for rows.Next() {
		var b Booking
		if err := b.scan(rows); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
}
