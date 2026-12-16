package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// Anggota 2 (niko051207): persetujuan booking oleh admin.
//
// Booking baru berstatus pending sampai disetujui. Ubah jadwal dan pembatalan booking
// yang sudah disetujui disimpan sebagai permintaan (kolom request dan new_*), dan
// jadwal lama tetap berlaku sampai admin menyetujuinya. Jam yang diminta ikut ditahan
// supaya tidak bisa diambil orang lain selama menunggu.

// Isi kolom bookings.request.
const (
	reqNone               = ""
	reqReschedule         = "reschedule"
	reqCancel             = "cancel"
	reqRescheduleRejected = "reschedule_rejected"
	reqCancelRejected     = "cancel_rejected"
)

// kindNew adalah jenis permintaan untuk booking pending. Jenis lain sama dengan isi kolom request.
const kindNew = "new"

var (
	errRequestChanged = errors.New("permintaan sudah berubah atau sudah diproses")
	errRequestExpired = errors.New("waktu booking sudah lewat")
)

// waiting: booking yang sudah disetujui punya permintaan yang belum dijawab admin.
func (b Booking) waiting() bool {
	return b.Request == reqReschedule || b.Request == reqCancel
}

// requestKind mengembalikan jenis permintaan yang menunggu admin, atau "" kalau tidak ada.
func (b Booking) requestKind() string {
	switch {
	case b.Status == "pending":
		return kindNew
	case b.Status == "booked" && b.waiting():
		return b.Request
	}
	return ""
}

// slot adalah jadwal yang diminta.
type slot struct {
	Date      time.Time
	StartHour int
	EndHour   int
}

func (s slot) String() string { return slotText(s.Date, s.StartHour, s.EndHour) }

func (s slot) same(other slot) bool {
	return s.Date.Format(time.DateOnly) == other.Date.Format(time.DateOnly) &&
		s.StartHour == other.StartHour && s.EndHour == other.EndHour
}

// requestedSlot adalah jadwal yang akan berlaku kalau admin setuju.
func (b Booking) requestedSlot() slot {
	if b.Request == reqReschedule {
		return slot{b.NewDate, b.NewStartHour, b.NewEndHour}
	}
	return slot{b.Date, b.StartHour, b.EndHour}
}

// bookingRequest adalah satu baris di daftar persetujuan admin.
type bookingRequest struct {
	Booking
	CustomerName  string
	CustomerEmail string
}

func (r bookingRequest) Kind() string { return r.requestKind() }
func (r bookingRequest) Current() slot {
	return slot{r.Date, r.StartHour, r.EndHour}
}
func (r bookingRequest) Requested() slot { return r.requestedSlot() }

// bookingRequests mengambil semua permintaan yang masih bisa diproses, yang paling dekat di atas.
func (a *App) bookingRequests(ctx context.Context, now time.Time) ([]bookingRequest, error) {
	now = now.In(wib)
	today := now.Format(time.DateOnly)
	rows, err := a.db.QueryContext(ctx, `
		SELECT `+bookingColumns+`, u.name, u.email
		FROM bookings b JOIN rooms r ON r.id = b.room_id JOIN users u ON u.id = b.user_id
		WHERE (b.status = 'pending' OR (b.status = 'booked' AND b.request IN ('reschedule', 'cancel')))
		  AND (b.date > ? OR (b.date = ? AND b.start_hour > ?))
		ORDER BY b.date, b.start_hour, b.id`, today, today, now.Hour())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []bookingRequest
	for rows.Next() {
		var br bookingRequest
		if err := br.scan(rows, &br.CustomerName, &br.CustomerEmail); err != nil {
			return nil, err
		}
		list = append(list, br)
	}
	return list, rows.Err()
}

// approveRequest menjalankan permintaan. kind dan seen adalah isi yang dilihat admin di
// halaman: kalau customer mengubahnya sesudah itu, persetujuan ditolak.
func (a *App) approveRequest(ctx context.Context, id int, kind string, seen slot) error {
	return a.updateBooking(ctx, anyBooking(id), func(tx *sql.Tx, b Booking, room roomSummary) error {
		now := time.Now()
		if err := checkRequest(b, kind, seen, now); err != nil {
			return err
		}
		if kind == reqCancel {
			_, err := tx.ExecContext(ctx, `UPDATE bookings SET status = 'cancelled', request = '' WHERE id = ?`, id)
			return err
		}
		if !room.Active {
			return errRoomClosed
		}
		if !startTime(seen.Date, seen.StartHour).After(now) {
			return errRequestExpired
		}
		if err := checkSlotFree(ctx, tx, b.RoomID, seen.Date, seen.StartHour, seen.EndHour, id); err != nil {
			return err
		}
		price := b.TotalPrice
		if kind == reqReschedule {
			price = b.NewTotalPrice
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE bookings SET status = 'booked', date = ?, start_hour = ?, end_hour = ?, total_price = ?,
			       request = '', new_date = NULL, new_start_hour = NULL, new_end_hour = NULL, new_total_price = NULL
			WHERE id = ?`,
			seen.Date.Format(time.DateOnly), seen.StartHour, seen.EndHour, price, id)
		return err
	})
}

// rejectRequest menolak permintaan. Booking baru menjadi rejected, sedangkan booking yang
// sudah disetujui tetap berlaku dengan jadwal lamanya.
func (a *App) rejectRequest(ctx context.Context, id int, kind string, seen slot) error {
	return a.updateBooking(ctx, anyBooking(id), func(tx *sql.Tx, b Booking, _ roomSummary) error {
		if err := checkRequest(b, kind, seen, time.Now()); err != nil {
			return err
		}
		status, request := "booked", reqNone
		switch kind {
		case kindNew:
			status = "rejected"
		case reqReschedule:
			request = reqRescheduleRejected
		case reqCancel:
			request = reqCancelRejected
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE bookings SET status = ?, request = ?,
			       new_date = NULL, new_start_hour = NULL, new_end_hour = NULL, new_total_price = NULL
			WHERE id = ?`, status, request, id)
		return err
	})
}

func checkRequest(b Booking, kind string, seen slot, now time.Time) error {
	if kind == "" || b.requestKind() != kind || !b.requestedSlot().same(seen) {
		return errRequestChanged
	}
	if !startTime(b.Date, b.StartHour).After(now) {
		return errRequestExpired
	}
	return nil
}

// ---- Halaman admin ----

// Pesan setelah admin menjawab permintaan. Hanya kunci ini yang diterima dari query string.
var (
	requestNotices = map[string]string{
		"approved": "Permintaan disetujui.",
		"rejected": "Permintaan ditolak.",
	}
	requestErrors = map[string]string{
		"stale":   "Permintaan itu sudah berubah atau sudah diproses. Periksa lagi daftarnya.",
		"expired": "Waktu booking itu sudah lewat.",
		"taken":   "Jam itu sudah dipakai booking lain.",
		"closed":  "Ruangan itu sedang nonaktif. Aktifkan dulu, atau tolak permintaannya.",
	}
)

func (a *App) approveBookingWeb(w http.ResponseWriter, r *http.Request) {
	a.answerRequest(w, r, "approved", a.approveRequest)
}

func (a *App) rejectBookingWeb(w http.ResponseWriter, r *http.Request) {
	a.answerRequest(w, r, "rejected", a.rejectRequest)
}

func (a *App) answerRequest(w http.ResponseWriter, r *http.Request, msg string,
	answer func(ctx context.Context, id int, kind string, seen slot) error) {
	id, ok := pathInt(r, "id")
	date, dateOK := parseDate(r.FormValue("date"))
	if !ok || !dateOK {
		notFoundPage(w, r)
		return
	}
	seen := slot{Date: date}
	seen.StartHour, _ = strconv.Atoi(r.FormValue("start_hour"))
	seen.EndHour, _ = strconv.Atoi(r.FormValue("end_hour"))

	err := answer(r.Context(), id, r.FormValue("kind"), seen)
	switch {
	case err == nil:
	case errors.Is(err, errBookingNotFound):
		notFoundPage(w, r)
		return
	case errors.Is(err, errRequestChanged):
		msg = "stale"
	case errors.Is(err, errRequestExpired):
		msg = "expired"
	case errors.Is(err, errSlotTaken):
		msg = "taken"
	case errors.Is(err, errRoomClosed):
		msg = "closed"
	default:
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/rooms?msg="+msg, http.StatusSeeOther)
}
