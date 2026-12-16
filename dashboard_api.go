package main

import (
	"errors"
	"net/http"
	"time"
)

// Anggota 3 (mdaffarg): API dashboard dan ulasan. Aturan dan akses database
// memakai fungsi yang sama dengan halaman web di dashboard.go.

func (a *App) registerDashboardAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/dashboard", requireLogin(a.apiDashboard))
	mux.HandleFunc("GET /api/reviews", requireLogin(a.apiListReviews))
	mux.HandleFunc("POST /api/reviews", requireLogin(a.apiCreateReview))
	mux.HandleFunc("PUT /api/reviews/{id}", requireLogin(a.apiUpdateReview))
	mux.HandleFunc("DELETE /api/reviews/{id}", requireLogin(a.apiDeleteReview))
}

// reviewInput adalah isi ulasan di body JSON. Tidak ada pemilik atau nama user,
// jadi mengirim field itu ditolak oleh readJSON.
type reviewInput struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
}

type dashboardItemJSON struct {
	bookingJSON
	CanChange bool        `json:"can_change"`
	CanReview bool        `json:"can_review"`
	Weather   *weather    `json:"weather"`
	Review    *userReview `json:"review"`
}

func toDashboardJSON(items []dashboardItem) []dashboardItemJSON {
	list := make([]dashboardItemJSON, 0, len(items))
	for _, it := range items {
		list = append(list, dashboardItemJSON{
			bookingJSON: toBookingJSON(it.Booking),
			CanChange:   it.CanChange,
			CanReview:   it.CanReview,
			Weather:     it.Weather,
			Review:      it.Review,
		})
	}
	return list
}

func (a *App) apiDashboard(w http.ResponseWriter, r *http.Request) {
	upcoming, history, err := a.loadDashboard(r.Context(), currentUser(r).ID, time.Now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"upcoming": toDashboardJSON(upcoming),
		"history":  toDashboardJSON(history),
	})
}

func (a *App) apiListReviews(w http.ResponseWriter, r *http.Request) {
	list, err := a.reviewsByUser(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if list == nil {
		list = []userReview{} // supaya JSON berisi [], bukan null
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *App) apiCreateReview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BookingID int `json:"booking_id"`
		reviewInput
	}
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := a.createReview(r.Context(), currentUser(r).ID, in.BookingID, in.Rating, in.Comment)
	if err != nil {
		apiReviewFailed(w, r, err)
		return
	}
	a.writeReview(w, r, http.StatusCreated, id)
}

func (a *App) apiUpdateReview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		apiReviewFailed(w, r, errReviewNotFound)
		return
	}
	var in reviewInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.updateReview(r.Context(), id, currentUser(r).ID, in.Rating, in.Comment); err != nil {
		apiReviewFailed(w, r, err)
		return
	}
	a.writeReview(w, r, http.StatusOK, id)
}

func (a *App) apiDeleteReview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		apiReviewFailed(w, r, errReviewNotFound)
		return
	}
	if err := a.deleteReview(r.Context(), id, currentUser(r).ID); err != nil {
		apiReviewFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// writeReview mengirim isi ulasan terbaru setelah dibuat atau diubah.
func (a *App) writeReview(w http.ResponseWriter, r *http.Request, status, id int) {
	rv, err := a.reviewByOwner(r.Context(), id, currentUser(r).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, status, rv)
}

func apiReviewFailed(w http.ResponseWriter, r *http.Request, err error) {
	var userErr reviewError
	switch {
	case errors.Is(err, errBookingNotFound):
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan")
	case errors.Is(err, errReviewNotFound):
		writeError(w, http.StatusNotFound, "Ulasan tidak ditemukan")
	case errors.As(err, &userErr):
		writeError(w, userErr.status(), userErr.Error())
	default:
		serverError(w, r, err)
	}
}
