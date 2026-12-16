package main

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Tampilan jadwal: pilihan tanggal dan jam di form booking, dan jam kosong di beranda.
// Semua pilihan berupa link biasa, jadi halaman jalan tanpa JavaScript.
// Aturan booking tetap di bookings.go dan dicek lagi saat form dikirim.

const scheduleDays = 14

type dayOption struct {
	Date    string // 2006-01-02
	Label   string // "Hari ini", "Besok", atau nama hari
	Short   string // "17 Des"
	Holiday string
	Picked  bool
	URL     string
}

type hourOption struct {
	Hour   int
	Taken  bool // sudah dipesan atau sudah lewat
	Picked bool
	URL    string
}

// Nama hari dan nama bulan singkat ada di dashboard.go.
var longMonthNames = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli",
	"Agustus", "September", "Oktober", "November", "Desember"}

// longDate: "Kamis, 17 Desember 2026".
func longDate(d time.Time) string {
	return fmt.Sprintf("%s, %d %s %d", dayNames[d.Weekday()], d.Day(), longMonthNames[d.Month()-1], d.Year())
}

func shortDate(d time.Time) string {
	return fmt.Sprintf("%d %s", d.Day(), monthNames[d.Month()-1])
}

// clockHour: 9 menjadi "09.00".
func clockHour(h int) string { return fmt.Sprintf("%02d.00", h) }

// firstBookableDay adalah hari ini, atau besok kalau jam mulai terakhir sudah lewat.
func firstBookableDay(now time.Time) time.Time {
	now = now.In(wib)
	if !startTime(now, closeHour-1).After(now) {
		now = now.AddDate(0, 0, 1)
	}
	return startTime(now, 0)
}

// hourRange adalah jam-jam dari start sampai sebelum end.
func hourRange(start, end int) map[int]bool {
	hours := map[int]bool{}
	for h := max(start, openHour); h < min(end, closeHour); h++ {
		hours[h] = true
	}
	return hours
}

// toggleHour mengembalikan pilihan setelah jam h dinyalakan atau dimatikan.
func toggleHour(selected map[int]bool, h int) map[int]bool {
	next := maps.Clone(selected)
	if next[h] {
		delete(next, h)
	} else {
		next[h] = true
	}
	return next
}

// selectedSlot mengubah jam yang dinyalakan menjadi satu jadwal. Satu booking adalah satu
// rentang waktu, jadi missing berisi jam di tengah yang belum dinyalakan.
func selectedSlot(selected map[int]bool) (start, end int, missing []int) {
	hours := slices.Sorted(maps.Keys(selected))
	if len(hours) == 0 {
		return 0, 0, nil
	}
	start, end = hours[0], hours[len(hours)-1]+1
	for h := start; h < end; h++ {
		if !selected[h] {
			missing = append(missing, h)
		}
	}
	return start, end, missing
}

// takenHours mengembalikan jam yang tidak bisa dipesan per ruangan pada tanggal itu.
// exceptID dipakai saat ubah jadwal supaya booking itu sendiri tidak dihitung.
func (a *App) takenHours(ctx context.Context, date time.Time, exceptID int) (map[int]map[int]bool, error) {
	rows, err := a.db.QueryContext(ctx, `
		SELECT room_id, start_hour, end_hour FROM `+heldSlots+`
		WHERE date = ? AND id <> ?`, append(heldSlotsArgs(time.Now()), date.Format(time.DateOnly), exceptID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	taken := map[int]map[int]bool{}
	for rows.Next() {
		var room, start, end int
		if err := rows.Scan(&room, &start, &end); err != nil {
			return nil, err
		}
		if taken[room] == nil {
			taken[room] = map[int]bool{}
		}
		for h := start; h < end; h++ {
			taken[room][h] = true
		}
	}
	return taken, rows.Err()
}

// addPastHours menandai jam yang sudah lewat sebagai tidak tersedia.
func addPastHours(taken map[int]bool, date, now time.Time) map[int]bool {
	all := map[int]bool{}
	for h := openHour; h < closeHour; h++ {
		if taken[h] || !startTime(date, h).After(now) {
			all[h] = true
		}
	}
	return all
}

// fillSchedule mengisi pilihan tanggal, pilihan jam, dan total harga di form booking.
func (a *App) fillSchedule(ctx context.Context, form *bookingForm, now time.Time) error {
	first := firstBookableDay(now)
	date, ok := parseDate(form.Date)
	farthest := lastBookableDay(now)
	switch {
	case !ok || date.Before(first):
		date = firstOpenDay(ctx, first)
	case date.After(farthest):
		date = farthest
		if form.Error == "" {
			form.Error = msgTooFar
		}
	}
	form.Date = date.Format(time.DateOnly)
	form.DateText = longDate(date)
	form.MinDate = first.Format(time.DateOnly)
	form.MaxDate = farthest.Format(time.DateOnly)

	byRoom, err := a.takenHours(ctx, date, form.BookingID)
	if err != nil {
		return err
	}
	taken := addPastHours(byRoom[form.Room.ID], date, now)
	form.Holiday = holidays.name(ctx, date)
	form.selectHours(taken)

	form.Days = scheduleDaysFrom(first, now, form)
	last := first.AddDate(0, 0, scheduleDays-1)
	for _, h := range holidays.between(ctx, first, last) {
		for i := range form.Days {
			if form.Days[i].Date == h.Date {
				form.Days[i].Holiday = h.Name
			}
		}
	}
	form.OffList = date.After(last)
	if form.Holiday != "" {
		return nil // tutup, tidak ada jam yang bisa dipilih
	}

	for h := openHour; h < closeHour; h++ {
		form.Hours = append(form.Hours, hourOption{
			Hour:   h,
			Taken:  taken[h],
			Picked: form.Selected[h],
			URL:    form.scheduleURL(form.Date, toggleHour(form.Selected, h)) + "#jam",
		})
	}
	form.Duration = form.EndHour - form.StartHour
	form.Total = totalPrice(form.StartHour, form.EndHour, form.Room.PricePerHour)
	return nil
}

// selectHours membuang jam yang tidak tersedia, lalu mengisi StartHour dan EndHour.
// Keduanya 0 kalau belum ada pilihan atau pilihannya belum berurutan.
func (f *bookingForm) selectHours(taken map[int]bool) {
	if f.Selected == nil {
		f.Selected = hourRange(f.StartHour, f.EndHour)
	}
	maps.DeleteFunc(f.Selected, func(h int, _ bool) bool { return taken[h] || f.Holiday != "" })

	start, end, missing := selectedSlot(f.Selected)
	if len(missing) > 0 {
		f.Gap = gapMessage(missing, taken)
		start, end = 0, 0
	}
	f.StartHour, f.EndHour = start, end
}

// gapMessage memberi tahu cara membuat pilihan jam berurutan.
func gapMessage(missing []int, taken map[int]bool) string {
	var free, blocked []string
	for _, h := range missing {
		if taken[h] {
			blocked = append(blocked, clockHour(h))
		} else {
			free = append(free, clockHour(h))
		}
	}
	if len(blocked) > 0 {
		return "Jam belum berurutan karena " + strings.Join(blocked, ", ") + " tidak tersedia. Batalkan jam yang terpisah."
	}
	return "Jam belum berurutan. Pilih juga " + strings.Join(free, ", ") + ", atau batalkan jam yang terpisah."
}

// firstOpenDay melewati hari libur supaya form tidak terbuka di tanggal tutup.
func firstOpenDay(ctx context.Context, day time.Time) time.Time {
	for range scheduleDays {
		if holidays.name(ctx, day) == "" {
			break
		}
		day = day.AddDate(0, 0, 1)
	}
	return day
}

func scheduleDaysFrom(first, now time.Time, form *bookingForm) []dayOption {
	today := now.In(wib)
	days := make([]dayOption, 0, scheduleDays)
	for i := range scheduleDays {
		d := first.AddDate(0, 0, i)
		date := d.Format(time.DateOnly)
		label := dayNames[d.Weekday()]
		switch date {
		case today.Format(time.DateOnly):
			label = "Hari ini"
		case today.AddDate(0, 0, 1).Format(time.DateOnly):
			label = "Besok"
		}
		days = append(days, dayOption{
			Date: date, Label: label, Short: shortDate(d),
			Picked: date == form.Date,
			URL:    form.scheduleURL(date, nil) + "#jadwal",
		})
	}
	return days
}

// scheduleURL adalah alamat form ini dengan tanggal dan jam tertentu, misalnya hours=9,10,11.
func (f bookingForm) scheduleURL(date string, selected map[int]bool) string {
	q := url.Values{"date": {date}}
	if len(selected) > 0 {
		var hours []string
		for _, h := range slices.Sorted(maps.Keys(selected)) {
			hours = append(hours, strconv.Itoa(h))
		}
		q.Set("hours", strings.Join(hours, ","))
	}
	path := "/bookings/new"
	if f.BookingID > 0 {
		path = fmt.Sprintf("/bookings/%d/edit", f.BookingID)
	} else {
		q.Set("room", strconv.Itoa(f.Room.ID))
	}
	return path + "?" + q.Encode()
}

// queryHours membaca jam yang dinyalakan dari link: hours=9,10,11 atau start=9&end=12.
// Nilai yang salah diabaikan.
func queryHours(q url.Values) map[int]bool {
	if !q.Has("hours") {
		start, _ := strconv.Atoi(q.Get("start"))
		end, _ := strconv.Atoi(q.Get("end"))
		return hourRange(start, end)
	}
	selected := map[int]bool{}
	for text := range strings.SplitSeq(q.Get("hours"), ",") {
		if h, err := strconv.Atoi(text); err == nil && h >= openHour && h < closeHour {
			selected[h] = true
		}
	}
	return selected
}
