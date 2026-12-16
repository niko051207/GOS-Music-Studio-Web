# Desain GOS Music Studio

Web booking untuk satu studio musik di satu lokasi dengan beberapa ruangan.
Proyek akhir Pemrograman Web, 3 anggota. Deadline Kamis 17 Desember 2026.

## 1. Cakupan

| Bagian | Pemilik | Isi |
|---|---|---|
| Login dan role | Bersama, dikerjakan niko051207 | register, login, logout, role `customer` dan `admin` |
| Ruangan | Anggota 1: nur33eee | daftar dan detail ruangan, peta lokasi, admin mengelola ruangan dan alat |
| Booking | Anggota 2: niko051207 | buat, lihat, ubah jadwal, batalkan, persetujuan admin |
| Dashboard | Anggota 3: mdaffarg | booking mendatang, riwayat, ulasan |

Tidak dikerjakan: pembayaran, notifikasi, upload foto, lupa password, kelola user,
laporan, deployment. Jangan menambah fitur di luar tabel di atas.

Ketentuan dosen dipenuhi tiap anggota seperti ini:

| Ketentuan | Anggota 1 | Anggota 2 | Anggota 3 |
|---|---|---|---|
| CRUD tabel relasional | `rooms`, `equipment` | `bookings` | `reviews` |
| Baca API eksternal | Nominatim (peta) | Nager.Date (hari libur) | Open-Meteo (cuaca) |
| Secure API | `/api/rooms` | `/api/bookings` | `/api/dashboard`, `/api/reviews` |
| Security hardening | role admin, validasi, CSP | kepemilikan, anti bentrok, rate limit | kepemilikan, anti XSS, timeout |

## 2. Teknologi

- Go 1.26 atau lebih baru dengan `net/http` dan `html/template`. Tanpa framework.
- MySQL 8 (Laragon), `github.com/go-sql-driver/mysql`.
- `golang.org/x/crypto/bcrypt` untuk password.
- Bootstrap 5.3.9, hanya CSS dan disimpan di `static/`. Tanpa JavaScript dan tanpa build frontend.

## 3. Struktur file

Semua di satu package `main`. Tiap anggota bekerja di file sendiri.

```
main.go                koneksi database, daftar route        (bersama)
auth.go                register, login, logout, session      (bersama)
middleware.go          role, header keamanan, rate limit     (bersama)
render.go              render template, JSON                 (bersama)
rooms.go               Anggota 1, halaman ruangan dan admin
rooms_api.go           Anggota 1, API ruangan
bookings.go            Anggota 2, aturan dan halaman booking
bookings_approval.go   Anggota 2, persetujuan admin
bookings_api.go        Anggota 2, API booking
schedule.go            Anggota 2, pilihan tanggal dan jam
dashboard.go           Anggota 3, dashboard, ulasan, cuaca
dashboard_api.go       Anggota 3, API dashboard dan ulasan
templates/             layout.html dan satu file per halaman
static/                bootstrap.min.css, style.css, font, foto
schema.sql             tabel
seed.sql               data contoh
.env.example           contoh konfigurasi
```

## 4. Database

```sql
CREATE TABLE users (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  name          VARCHAR(100) NOT NULL,
  email         VARCHAR(150) NOT NULL UNIQUE,
  password_hash VARCHAR(100) NOT NULL,
  role          ENUM('customer','admin') NOT NULL DEFAULT 'customer'
);

CREATE TABLE sessions (
  token_hash CHAR(64) PRIMARY KEY,
  user_id    INT NOT NULL,
  expires_at DATETIME NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE rooms (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  name           VARCHAR(100) NOT NULL,
  description    TEXT NOT NULL,
  price_per_hour INT NOT NULL,
  is_active      BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE equipment (
  id       INT AUTO_INCREMENT PRIMARY KEY,
  room_id  INT NOT NULL,
  name     VARCHAR(100) NOT NULL,
  quantity INT NOT NULL,
  FOREIGN KEY (room_id) REFERENCES rooms(id) ON DELETE CASCADE
);

CREATE TABLE bookings (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  user_id     INT NOT NULL,
  room_id     INT NOT NULL,
  date        DATE NOT NULL,
  start_hour  TINYINT NOT NULL,
  end_hour    TINYINT NOT NULL,
  total_price INT NOT NULL,
  status      ENUM('pending','booked','rejected','cancelled') NOT NULL DEFAULT 'pending',
  -- Permintaan ubah jadwal atau batal untuk booking yang sudah disetujui.
  request         ENUM('','reschedule','cancel','reschedule_rejected','cancel_rejected') NOT NULL DEFAULT '',
  new_date        DATE NULL,
  new_start_hour  TINYINT NULL,
  new_end_hour    TINYINT NULL,
  new_total_price INT NULL,
  FOREIGN KEY (user_id) REFERENCES users(id),
  FOREIGN KEY (room_id) REFERENCES rooms(id),
  INDEX (room_id, date)
);

CREATE TABLE reviews (
  id         INT AUTO_INCREMENT PRIMARY KEY,
  booking_id INT NOT NULL UNIQUE,
  rating     TINYINT NOT NULL CHECK (rating BETWEEN 1 AND 5),
  comment    VARCHAR(500) NOT NULL,
  FOREIGN KEY (booking_id) REFERENCES bookings(id) ON DELETE CASCADE
);
```

`seed.sql` berisi 3 ruangan, alatnya, 1 akun customer, 1 booking yang sudah lewat,
1 booking mendatang, dan 1 booking yang menunggu persetujuan. Dengan begitu tiap anggota bisa bekerja tanpa
menunggu fitur anggota lain.

Akun admin dibuat otomatis saat program jalan, dari `ADMIN_EMAIL` dan `ADMIN_PASSWORD`.

## 5. Fungsi bersama

Dibuat di hari 1. Fitur anggota cukup memakainya.

```go
type App struct{ db *sql.DB }
type User struct{ ID int; Name, Email, Role string }

func currentUser(r *http.Request) *User                 // nil kalau belum login
func requireLogin(next http.HandlerFunc) http.HandlerFunc      // web: ke /login, API: 401
func requireAdmin(next http.HandlerFunc) http.HandlerFunc      // selain admin: 403
func rateLimit(max int, window time.Duration, next http.HandlerFunc) http.HandlerFunc

func render(w http.ResponseWriter, r *http.Request, page string, data any)
func renderStatus(w http.ResponseWriter, r *http.Request, status int, page string, data any)
func serverError(w http.ResponseWriter, r *http.Request, err error) // detail ke log, pesan umum ke user
func readJSON(w http.ResponseWriter, r *http.Request, v any) error   // maksimal 1 MB
func writeJSON(w http.ResponseWriter, status int, v any)
func writeError(w http.ResponseWriter, status int, message string)   // {"error": "..."}
```

Route didaftarkan di file masing-masing supaya `main.go` tidak bentrok:

```go
func (a *App) registerRoomRoutes(mux *http.ServeMux)
func (a *App) registerBookingRoutes(mux *http.ServeMux)
func (a *App) registerDashboardRoutes(mux *http.ServeMux)
```

Satu fungsi dipakai lintas anggota. Kerangka menyediakan versi kosong, lalu
Anggota 3 mengisinya dan Anggota 1 menampilkannya di detail ruangan:

```go
type Review struct{ UserName string; Rating int; Comment string }
func (a *App) reviewsByRoom(ctx context.Context, roomID int) ([]Review, error)
```

## 6. Login dan keamanan bersama

- Password disimpan dengan bcrypt. Register selalu menghasilkan role `customer`.
- Login membuat token acak. Database hanya menyimpan hash SHA-256 token.
- Web memakai token lewat cookie `HttpOnly`, `SameSite=Lax`.
- API memakai header `Authorization: Bearer <token>`. Token didapat dari `POST /api/login`.
- CSRF ditangani `http.CrossOriginProtection`.
- Header: `Content-Security-Policy`, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`.
- Login dibatasi 5 percobaan per menit per IP, register 10.
- Semua query memakai parameter `?`, tidak pernah gabung string.
- Pesan error ke pengguna tidak memuat detail internal.

| Halaman | Route |
|---|---|
| Register | `GET`, `POST /register` |
| Login | `GET`, `POST /login` |
| Logout | `POST /logout` |
| Token API | `POST /api/login` |

## 7. Ruangan (Anggota 1)

| Route | Akses | Fungsi |
|---|---|---|
| `GET /` | semua | daftar ruangan aktif dan peta |
| `GET /rooms/{id}` | semua | detail, alat, ulasan, tombol booking |
| `GET /admin/rooms` | admin | Dashboard admin: permintaan booking dan daftar ruangan |
| `/admin/rooms/...` | admin | tambah, ubah, hapus ruangan dan alat |
| `GET /api/rooms`, `GET /api/rooms/{id}` | login | baca |
| `POST /api/rooms`, `PUT`, `DELETE /api/rooms/{id}` | admin | tulis |

Aturan:
- Nama wajib diisi, harga dan jumlah alat lebih dari 0.
- Hapus ruangan yang sudah punya booking: set `is_active = FALSE`. Kalau belum punya, hapus.
- Peta: kirim `STUDIO_ADDRESS` ke `https://nominatim.openstreetmap.org/search?format=jsonv2&limit=1&q=...`,
  ambil `lat` dan `lon`, tampilkan embed OpenStreetMap. Pakai `User-Agent` sendiri dan
  simpan hasilnya di memori, jangan memanggil di setiap request.
- CSP harus mengizinkan `frame-src https://www.openstreetmap.org`.

## 8. Booking (Anggota 2)

| Route | Fungsi |
|---|---|
| `GET /bookings/new?room={id}` | form |
| `POST /bookings` | simpan |
| `GET /bookings/{id}/edit` | form ubah jadwal |
| `POST /bookings/{id}` | simpan perubahan |
| `POST /bookings/{id}/cancel` | batalkan |
| `GET`, `POST /api/bookings` | daftar milik sendiri, buat |
| `PUT`, `DELETE /api/bookings/{id}` | ubah jadwal, batalkan |
| `POST /admin/bookings/{id}/approve` | admin menyetujui permintaan |
| `POST /admin/bookings/{id}/reject` | admin menolak permintaan |

Semua route butuh login, dan route `/admin/` hanya untuk admin.

Aturan:
- Jam buka 09.00 sampai 22.00, per 1 jam, `end_hour > start_hour`. Zona waktu Asia/Jakarta.
- Tidak bisa booking waktu yang sudah lewat atau ruangan nonaktif.
- Booking paling jauh 90 hari dari hari ini.
- Booking baru berstatus `pending` dan berlaku setelah disetujui admin (`booked`) atau
  ditolak (`rejected`). Booking pending boleh langsung diubah atau dibatalkan customer.
- Ubah jadwal dan batal untuk booking `booked` hanya menjadi permintaan (kolom `request`
  dan `new_*`). Jadwal lama berlaku sampai admin menyetujui. Satu booking satu permintaan.
- Booking pending dan jadwal baru yang diminta ikut menahan jam selama bookingnya belum mulai.
- Satu customer paling banyak punya 5 booking pending.
- Bentrok kalau ada jadwal lain yang menahan ruangan di tanggal sama dengan
  `start_hour < end_baru` dan `end_hour > start_baru`.
- Cek bentrok dan simpan dalam satu transaksi. Awali dengan
  `SELECT id FROM rooms WHERE id = ? FOR UPDATE`.
- `total_price = (end_hour - start_hour) * price_per_hour`, dihitung di server.
- Hanya pemilik yang bisa mengubah atau membatalkan, dan hanya sebelum jam mulai.
  Booking milik orang lain dijawab 404.
- Batal berarti `status = 'cancelled'`, baris tidak dihapus.
- Hari libur: `https://date.nager.at/api/v3/PublicHolidays/{tahun}/ID`. Studio tutup
  pada tanggal libur: tidak bisa dipilih dan ditolak server. Kalau API mati, tanggal tetap
  diterima dan admin yang memutuskan. Simpan hasil per tahun di memori.
- Buat booking dibatasi 10 per menit per IP, gabungan web dan API.

## 9. Dashboard (Anggota 3)

| Route | Fungsi |
|---|---|
| `GET /dashboard` | booking mendatang dan riwayat |
| `POST /bookings/{id}/review` | tulis ulasan |
| `POST /reviews/{id}` | ubah ulasan |
| `POST /reviews/{id}/delete` | hapus ulasan |
| `GET /api/dashboard` | data dashboard milik sendiri |
| `GET`, `POST /api/reviews` | daftar ulasan sendiri, buat |
| `PUT`, `DELETE /api/reviews/{id}` | ubah, hapus |

Semua route butuh login. Tombol ubah dan batalkan di dashboard mengarah ke route Anggota 2.

Aturan:
- Ulasan hanya untuk booking milik sendiri, status `booked`, dan jam selesai sudah lewat.
- Satu booking satu ulasan. Rating 1 sampai 5, komentar maksimal 500 karakter.
- Ulasan milik orang lain dijawab 404.
- Komentar ditampilkan lewat `html/template` biasa. Jangan pakai `template.HTML`.
- Cuaca: `https://api.open-meteo.com/v1/forecast?latitude=..&longitude=..&daily=weather_code,temperature_2m_max,precipitation_probability_max&timezone=Asia%2FJakarta&forecast_days=16`
  memakai `STUDIO_LAT` dan `STUDIO_LON`. Booking di luar 16 hari tidak menampilkan cuaca.
- Panggilan API eksternal memakai timeout 5 detik.

Kalau API eksternal mana pun gagal, halaman tetap tampil tanpa informasi itu.

## 10. Konfigurasi

```
DB_DSN=root:@tcp(127.0.0.1:3306)/gos_studio?parseTime=true&loc=Asia%2FJakarta
ADDR=127.0.0.1:8080
ADMIN_EMAIL=admin@gos.test
ADMIN_PASSWORD=ganti-password-ini
STUDIO_ADDRESS=Jalan Klampis Harapan, Sukolilo, Surabaya
STUDIO_LAT=-7.2958
STUDIO_LON=112.7797
```

File `.env` tidak boleh di-commit.

## 11. Cara kerja tim

Aturan ini dipakai di [repo pengembangan](https://github.com/niko051207/GOS-Music-Studio). Nomor issue merujuk ke repo itu.

1. Kerangka (#1) dan login (#2) dikerjakan niko051207 lebih dulu. Fitur lain mulai setelah keduanya ada di `main`.
2. Jangan commit langsung ke `main`. Satu issue satu branch dari `main` terbaru:
   `fitur/<nama>` untuk kode, `docs/<nama>` untuk dokumen. Contoh `fitur/booking-web`.
3. Buat pull request ke `main` dengan `Closes #nomor` di deskripsi. Satu teman cek, lalu merge.
   Issue tertutup otomatis setelah merge.
4. Di board: pindahkan ke In Progress saat mulai, Done setelah merge.
5. File bersama (`main.go`, `auth.go`, `middleware.go`, `render.go`, `schema.sql`, `seed.sql`,
   `layout.html`, `style.css`) diubah oleh niko051207. Butuh perubahan di sana: tulis komentar di issue #1.
6. Tidak ada fitur di luar issue. Ide tambahan dicatat sebagai issue baru dan dikerjakan setelah demo.

| Tanggal | Target |
|---|---|
| Sab 12 Des | #1 dan #2 di-merge; logika booking mulai |
| Min 13 Des | #3 sampai #8 dikerjakan |
| Sen 14 Des | semua PR fitur di-merge, #9 uji dan latihan demo |
| Sel 15 – Rab 16 Des | belajar, hanya perbaikan bug |
| Kam 17 Des | pengumpulan |
