package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Anggota 3 (mdaffarg): dashboard dan ulasan. Lihat docs/DESAIN.md bagian 9.
// Aturan ulasan ada di file ini dan dipakai bersama oleh halaman web dan API
// di dashboard_api.go.

func (a *App) registerDashboardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /dashboard", requireLogin(a.dashboardPage))
	mux.HandleFunc("POST /bookings/{id}/review", requireLogin(a.createReviewWeb))
	mux.HandleFunc("POST /reviews/{id}", requireLogin(a.updateReviewWeb))
	mux.HandleFunc("POST /reviews/{id}/delete", requireLogin(a.deleteReviewWeb))

	a.registerDashboardAPIRoutes(mux)
}

// ---- Dashboard ----

// dashboardItem adalah satu booking di dashboard, dengan cuaca dan ulasannya.
type dashboardItem struct {
	Booking
	CanChange bool
	CanReview bool        // sudah selesai dan belum diulas
	Weather   *weather    // nil kalau tidak ada perkiraan
	Review    *userReview // nil kalau belum diulas

	Draft *reviewDraft // isian yang ditolak, supaya tidak perlu diketik ulang
}

type dashboardData struct {
	Upcoming []dashboardItem
	History  []dashboardItem
	Notice   string
	Error    string
}

// reviewDraft adalah isian form ulasan untuk satu booking.
type reviewDraft struct {
	BookingID int
	Rating    int
	Comment   string
}

// Pesan setelah booking atau ulasan berubah. Hanya kunci ini yang diterima dari query string.
var dashboardNotices = map[string]string{
	"booked":    "Booking dikirim dan menunggu persetujuan admin.",
	"changed":   "Jadwal diubah. Booking masih menunggu persetujuan admin.",
	"cancelled": "Booking dibatalkan.",

	"change-requested": "Permintaan ubah jadwal dikirim. Jadwal lama berlaku sampai admin menyetujui.",
	"cancel-requested": "Permintaan pembatalan dikirim. Booking berlaku sampai admin menyetujui.",

	"saved":   "Ulasan disimpan.",
	"deleted": "Ulasan dihapus.",
}

func (a *App) dashboardPage(w http.ResponseWriter, r *http.Request) {
	data := dashboardData{Notice: dashboardNotices[r.URL.Query().Get("msg")]}
	a.showDashboard(w, r, http.StatusOK, data, nil)
}

// showDashboard mengisi daftar booking lalu menampilkan halaman.
func (a *App) showDashboard(w http.ResponseWriter, r *http.Request, status int, data dashboardData, draft *reviewDraft) {
	var err error
	data.Upcoming, data.History, err = a.loadDashboard(r.Context(), currentUser(r).ID, time.Now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	if draft != nil {
		for i := range data.History {
			if data.History[i].ID == draft.BookingID {
				data.History[i].Draft = draft
			}
		}
	}
	renderStatus(w, r, status, "dashboard", data)
}

// loadDashboard mengambil booking milik satu user, lalu membaginya menjadi
// mendatang dan riwayat.
func (a *App) loadDashboard(ctx context.Context, userID int, now time.Time) (upcoming, history []dashboardItem, err error) {
	bookings, err := a.bookingsByUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	reviews, err := a.reviewsByUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	upcoming, history = splitBookings(bookings, reviews, now)
	for i := range upcoming {
		upcoming[i].Weather = studioForecast().on(ctx, upcoming[i].Date, now)
	}
	return upcoming, history, nil
}

// splitBookings membagi booking. Mendatang: booking aktif yang belum selesai, termasuk
// yang menunggu persetujuan, yang
// terdekat di atas. Riwayat: sudah selesai atau dibatalkan, yang terbaru di atas.
// bookings harus sudah urut dari yang terbaru.
func splitBookings(bookings []Booking, reviews []userReview, now time.Time) (upcoming, history []dashboardItem) {
	byBooking := make(map[int]*userReview, len(reviews))
	for i := range reviews {
		byBooking[reviews[i].BookingID] = &reviews[i]
	}
	for _, b := range bookings {
		item := dashboardItem{Booking: b, CanChange: b.canChange(now), Review: byBooking[b.ID]}
		started := !startTime(b.Date, b.StartHour).After(now)
		if started {
			item.Request = reqNone // terlambat untuk disetujui
		}
		if (b.Status == "booked" && !b.finished(now)) || (b.Status == "pending" && !started) {
			upcoming = append([]dashboardItem{item}, upcoming...)
			continue
		}
		item.CanReview = b.finished(now) && item.Review == nil
		history = append(history, item)
	}
	return upcoming, history
}

// finished: booking aktif yang jam selesainya sudah lewat. Hanya ini yang boleh diulas.
func (b Booking) finished(now time.Time) bool {
	return b.Status == "booked" && !startTime(b.Date, b.EndHour).After(now)
}

var (
	dayNames   = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	monthNames = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
)

// When dan StatusText dipakai di template.

// When menulis jadwal seperti "Jumat, 18 Des 2026, 14.00–16.00 WIB".
func (it dashboardItem) When() string {
	return slotText(it.Date, it.StartHour, it.EndHour)
}

func slotText(d time.Time, startHour, endHour int) string {
	return fmt.Sprintf("%s, %d %s %d, %02d.00–%02d.00 WIB",
		dayNames[d.Weekday()], d.Day(), monthNames[d.Month()-1], d.Year(), startHour, endHour)
}

// Approval menjelaskan status persetujuan booking mendatang.
func (it dashboardItem) Approval() string {
	switch {
	case it.Status == "pending":
		return "Menunggu persetujuan admin"
	case it.Request == reqReschedule:
		return "Menunggu persetujuan pindah ke " + it.requestedSlot().String()
	case it.Request == reqCancel:
		return "Menunggu persetujuan pembatalan"
	case it.Request == reqRescheduleRejected:
		return "Permintaan ubah jadwal ditolak. Jadwal ini tetap berlaku"
	case it.Request == reqCancelRejected:
		return "Permintaan pembatalan ditolak. Booking ini tetap berlaku"
	}
	return "Disetujui"
}

// Waiting dipakai di template untuk menyembunyikan tombol selama permintaan diproses.
func (it dashboardItem) Waiting() bool { return it.waiting() }

func (it dashboardItem) StatusText() string {
	switch it.Status {
	case "cancelled":
		return "Dibatalkan"
	case "rejected":
		return "Ditolak admin"
	case "pending":
		return "Tidak sempat disetujui"
	}
	return "Selesai"
}

// Form mengembalikan isian awal form ulasan: isian yang ditolak, ulasan lama, atau kosong.
func (it dashboardItem) Form() reviewDraft {
	switch {
	case it.Draft != nil:
		return *it.Draft
	case it.Review != nil:
		return reviewDraft{BookingID: it.ID, Rating: it.Review.Rating, Comment: it.Review.Comment}
	}
	return reviewDraft{BookingID: it.ID}
}

// Ratings adalah pilihan rating di form.
func (reviewDraft) Ratings() []int { return []int{5, 4, 3, 2, 1} }

// ---- Halaman ulasan ----

func (a *App) createReviewWeb(w http.ResponseWriter, r *http.Request) {
	bookingID, ok := pathInt(r, "id")
	if !ok {
		notFoundPage(w, r)
		return
	}
	rating, comment := reviewForm(r)
	_, err := a.createReview(r.Context(), currentUser(r).ID, bookingID, rating, comment)
	if err != nil {
		a.reviewFailed(w, r, reviewDraft{bookingID, rating, comment}, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=saved", http.StatusSeeOther)
}

func (a *App) updateReviewWeb(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		notFoundPage(w, r)
		return
	}
	rv, err := a.reviewByOwner(r.Context(), id, currentUser(r).ID)
	if err != nil {
		a.reviewFailed(w, r, reviewDraft{}, err)
		return
	}
	rating, comment := reviewForm(r)
	if err := a.updateReview(r.Context(), id, currentUser(r).ID, rating, comment); err != nil {
		a.reviewFailed(w, r, reviewDraft{rv.BookingID, rating, comment}, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=saved", http.StatusSeeOther)
}

func (a *App) deleteReviewWeb(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		notFoundPage(w, r)
		return
	}
	if err := a.deleteReview(r.Context(), id, currentUser(r).ID); err != nil {
		a.reviewFailed(w, r, reviewDraft{}, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=deleted", http.StatusSeeOther)
}

// reviewForm membaca isian form. Rating yang bukan angka menjadi 0 dan nanti
// ditolak oleh validateReview.
func reviewForm(r *http.Request) (rating int, comment string) {
	rating, _ = strconv.Atoi(r.FormValue("rating"))
	return rating, r.FormValue("comment")
}

// reviewFailed memilih jawaban untuk tiap jenis kesalahan ulasan.
func (a *App) reviewFailed(w http.ResponseWriter, r *http.Request, draft reviewDraft, err error) {
	var userErr reviewError
	switch {
	case errors.Is(err, errBookingNotFound), errors.Is(err, errReviewNotFound):
		notFoundPage(w, r)
	case errors.As(err, &userErr):
		a.showDashboard(w, r, userErr.status(), dashboardData{Error: userErr.Error()}, &draft)
	default:
		serverError(w, r, err)
	}
}

// ---- Aturan dan database ulasan ----

// Review adalah ulasan yang tampil di detail ruangan.
type Review struct {
	UserName string
	Rating   int
	Comment  string
}

// userReview adalah ulasan milik user yang login, untuk dashboard dan API.
type userReview struct {
	ID        int    `json:"id"`
	BookingID int    `json:"booking_id"`
	RoomName  string `json:"room_name"`
	Rating    int    `json:"rating"`
	Comment   string `json:"comment"`
}

const maxReviewComment = 500

// reviewError adalah kesalahan yang pesannya aman ditampilkan ke pengguna.
type reviewError string

func (e reviewError) Error() string { return string(e) }

// status: 409 untuk booking yang sudah diulas, 400 untuk kesalahan lain.
func (e reviewError) status() int {
	if e == errAlreadyReviewed {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

var (
	errReviewNotFound  = errors.New("review not found")
	errNotFinished     = reviewError("Ulasan hanya untuk booking yang sudah selesai dan tidak dibatalkan")
	errAlreadyReviewed = reviewError("Booking ini sudah diulas")
)

// validateReview merapikan komentar lalu memeriksa isinya. Komentar boleh kosong.
func validateReview(rating int, comment string) (string, error) {
	// Browser mengirim baris baru sebagai \r\n, padahal maxlength di form menghitungnya satu.
	comment = strings.ReplaceAll(comment, "\r\n", "\n")
	comment = strings.TrimSpace(strings.ToValidUTF8(comment, ""))
	switch {
	case rating < 1 || rating > 5:
		return "", reviewError("Rating harus 1 sampai 5")
	case utf8.RuneCountInString(comment) > maxReviewComment:
		return "", reviewError(fmt.Sprintf("Komentar maksimal %d karakter", maxReviewComment))
	}
	return comment, nil
}

// createReview menyimpan ulasan dan mengembalikan id-nya. Booking milik orang lain
// dianggap tidak ada.
func (a *App) createReview(ctx context.Context, userID, bookingID, rating int, comment string) (int, error) {
	b, err := a.bookingByOwner(ctx, bookingID, userID)
	if err != nil {
		return 0, err
	}
	if !b.finished(time.Now()) {
		return 0, errNotFinished
	}
	comment, err = validateReview(rating, comment)
	if err != nil {
		return 0, err
	}
	// Satu booking satu ulasan dijaga oleh UNIQUE (booking_id), jadi dua request
	// bersamaan tidak bisa sama-sama tersimpan.
	res, err := a.db.ExecContext(ctx,
		`INSERT INTO reviews (booking_id, rating, comment) VALUES (?, ?, ?)`, bookingID, rating, comment)
	if isDuplicate(err) {
		return 0, errAlreadyReviewed
	}
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (a *App) updateReview(ctx context.Context, id, userID, rating int, comment string) error {
	// Dicek dulu karena MySQL melaporkan 0 baris kalau isinya sama dengan yang lama.
	if _, err := a.reviewByOwner(ctx, id, userID); err != nil {
		return err
	}
	comment, err := validateReview(rating, comment)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `
		UPDATE reviews rv JOIN bookings b ON b.id = rv.booking_id
		SET rv.rating = ?, rv.comment = ?
		WHERE rv.id = ? AND b.user_id = ?`, rating, comment, id, userID)
	return err
}

func (a *App) deleteReview(ctx context.Context, id, userID int) error {
	res, err := a.db.ExecContext(ctx, `
		DELETE rv FROM reviews rv JOIN bookings b ON b.id = rv.booking_id
		WHERE rv.id = ? AND b.user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errReviewNotFound
	}
	return err
}

const userReviewQuery = `
	SELECT rv.id, rv.booking_id, r.name, rv.rating, rv.comment
	FROM reviews rv
	JOIN bookings b ON b.id = rv.booking_id
	JOIN rooms r ON r.id = b.room_id
	WHERE b.user_id = ?`

// reviewByOwner mengambil satu ulasan milik user. Ulasan milik orang lain dianggap
// tidak ada, supaya id ulasan orang lain tidak bisa ditebak.
func (a *App) reviewByOwner(ctx context.Context, id, userID int) (userReview, error) {
	var rv userReview
	err := a.db.QueryRowContext(ctx, userReviewQuery+` AND rv.id = ?`, userID, id).
		Scan(&rv.ID, &rv.BookingID, &rv.RoomName, &rv.Rating, &rv.Comment)
	if errors.Is(err, sql.ErrNoRows) {
		return userReview{}, errReviewNotFound
	}
	return rv, err
}

// reviewsByUser mengambil semua ulasan milik satu user, yang terbaru di atas.
func (a *App) reviewsByUser(ctx context.Context, userID int) ([]userReview, error) {
	rows, err := a.db.QueryContext(ctx, userReviewQuery+` ORDER BY rv.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []userReview
	for rows.Next() {
		var rv userReview
		if err := rows.Scan(&rv.ID, &rv.BookingID, &rv.RoomName, &rv.Rating, &rv.Comment); err != nil {
			return nil, err
		}
		list = append(list, rv)
	}
	return list, rows.Err()
}

// reviewsByRoom dipakai Anggota 1 di halaman detail ruangan, yang terbaru di atas.
func (a *App) reviewsByRoom(ctx context.Context, roomID int) ([]Review, error) {
	rows, err := a.db.QueryContext(ctx, `
		SELECT u.name, rv.rating, rv.comment
		FROM reviews rv
		JOIN bookings b ON b.id = rv.booking_id
		JOIN users u ON u.id = b.user_id
		WHERE b.room_id = ?
		ORDER BY rv.id DESC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Review
	for rows.Next() {
		var rv Review
		if err := rows.Scan(&rv.UserName, &rv.Rating, &rv.Comment); err != nil {
			return nil, err
		}
		list = append(list, rv)
	}
	return list, rows.Err()
}

// ---- Cuaca (Open-Meteo) ----

const (
	openMeteoURL       = "https://api.open-meteo.com/v1/forecast"
	forecastDays       = 16 // batas Open-Meteo, termasuk hari ini
	forecastTTL        = time.Hour
	forecastRetryAfter = time.Minute
)

// weather adalah perkiraan cuaca satu hari.
type weather struct {
	Description string `json:"description"`
	TempMax     int    `json:"temperature_max"` // derajat Celsius
	RainChance  int    `json:"rain_chance"`     // persen
}

// studioForecast dibuat saat pertama dipakai, setelah .env dibaca di main.
var studioForecast = sync.OnceValue(func() *forecastCache {
	return newForecastCache(openMeteoURL, os.Getenv("STUDIO_LAT"), os.Getenv("STUDIO_LON"))
})

// forecastCache menyimpan perkiraan 16 hari selama satu jam, jadi Open-Meteo tidak
// dipanggil di setiap request. Kalau gagal, dicoba lagi paling cepat satu menit
// kemudian, dan sementara itu dashboard tampil tanpa cuaca.
type forecastCache struct {
	url    string // kosong kalau koordinat studio tidak valid
	client *http.Client

	mu        sync.Mutex
	byDate    map[string]weather // 2006-01-02 -> cuaca
	fetchedAt time.Time
	failedAt  time.Time
}

func newForecastCache(baseURL, latText, lonText string) *forecastCache {
	f := &forecastCache{client: &http.Client{Timeout: 5 * time.Second}}
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(latText), 64)
	lon, errLon := strconv.ParseFloat(strings.TrimSpace(lonText), 64)
	// Bentuk !(a && b) juga menolak NaN.
	if errLat != nil || errLon != nil || !(lat >= -90 && lat <= 90) || !(lon >= -180 && lon <= 180) {
		log.Print("STUDIO_LAT atau STUDIO_LON tidak valid, cuaca tidak ditampilkan")
		return f
	}
	f.url = fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f"+
		"&daily=weather_code,temperature_2m_max,precipitation_probability_max"+
		"&timezone=Asia%%2FJakarta&forecast_days=%d", baseURL, lat, lon, forecastDays)
	return f
}

// on mengembalikan perkiraan cuaca pada tanggal itu, atau nil kalau tidak tersedia.
// Tanggal di luar 16 hari tidak memicu panggilan keluar.
func (f *forecastCache) on(ctx context.Context, date, now time.Time) *weather {
	today := now.In(wib)
	day := date.Format(time.DateOnly)
	if f.url == "" || day < today.Format(time.DateOnly) ||
		day > today.AddDate(0, 0, forecastDays-1).Format(time.DateOnly) {
		return nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byDate == nil || now.Sub(f.fetchedAt) >= forecastTTL {
		if !f.failedAt.IsZero() && now.Sub(f.failedAt) < forecastRetryAfter {
			return nil
		}
		// Pengambilan tidak ikut batal kalau pengunjung pertama menutup halaman.
		byDate, err := f.fetch(context.WithoutCancel(ctx))
		if err != nil {
			log.Printf("cuaca: %v", err)
			f.failedAt = now
			return nil
		}
		f.byDate, f.fetchedAt = byDate, now
	}
	if w, ok := f.byDate[day]; ok {
		return &w
	}
	return nil
}

func (f *forecastCache) fetch(ctx context.Context) (map[string]weather, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	// Pointer karena Open-Meteo mengirim null untuk nilai yang belum tersedia.
	var body struct {
		Daily struct {
			Time       []string   `json:"time"`
			Code       []*float64 `json:"weather_code"`
			TempMax    []*float64 `json:"temperature_2m_max"`
			RainChance []*float64 `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(&body); err != nil {
		return nil, err
	}
	d := body.Daily
	if len(d.Time) == 0 || len(d.Code) != len(d.Time) || len(d.TempMax) != len(d.Time) || len(d.RainChance) != len(d.Time) {
		return nil, errors.New("isi perkiraan tidak lengkap")
	}
	byDate := make(map[string]weather, len(d.Time))
	for i, day := range d.Time {
		if d.Code[i] == nil || d.TempMax[i] == nil || d.RainChance[i] == nil {
			continue
		}
		byDate[day] = weather{
			Description: weatherText(int(*d.Code[i])),
			TempMax:     int(math.Round(*d.TempMax[i])),
			RainChance:  int(math.Round(*d.RainChance[i])),
		}
	}
	return byDate, nil
}

// weatherText menerjemahkan kode cuaca WMO yang dipakai Open-Meteo.
func weatherText(code int) string {
	switch code {
	case 0:
		return "Cerah"
	case 1:
		return "Umumnya cerah"
	case 2:
		return "Berawan sebagian"
	case 3:
		return "Mendung"
	case 45, 48:
		return "Berkabut"
	case 51, 53, 55, 56, 57:
		return "Gerimis"
	case 61, 66, 80:
		return "Hujan ringan"
	case 63, 81:
		return "Hujan sedang"
	case 65, 67, 82:
		return "Hujan lebat"
	case 71, 73, 75, 77, 85, 86:
		return "Salju"
	case 95, 96, 97, 99:
		return "Hujan petir"
	}
	return "Cuaca tidak diketahui"
}
