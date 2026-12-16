# Catatan Pengerjaan dan Keamanan

Bahan presentasi. Repo ini berisi versi akhir aplikasi. Issue, PR, riwayat commit, dan test ada di
[repo pengembangan](https://github.com/niko051207/GOS-Music-Studio). Semua nomor `#n` di bawah merujuk ke repo itu.

## 1. Alur kerja

Di repo pengembangan, setiap pekerjaan mengikuti alur yang sama, termasuk perubahan dokumen.

```
Issue  ->  Branch dari main  ->  Commit  ->  Pull request (Closes #n)  ->  Review  ->  Merge
```

1. **Issue.** Berisi tujuan, checklist, dan kriteria selesai. Di-assign ke pemiliknya dan masuk project board.
2. **Branch.** Satu issue satu branch: `fitur/<nama>` untuk kode, `docs/<nama>` untuk dokumen.
   Tidak ada commit langsung ke `main`.
3. **Pull request.** Deskripsi berisi apa yang diubah, apa yang sudah dicek, dan `Closes #n`.
4. **Merge.** Setelah merge, issue tertutup otomatis, kartu di board pindah ke Done, dan branch dihapus.

Sebelum PR dibuka: `go vet ./...` dan `go test ./...` harus lolos, lalu aplikasi dijalankan dan dicek di browser.

## 2. Riwayat

| Tanggal | Issue | Branch | PR | Isi |
|---|---|---|---|---|
| 10 Des | — | `main` | — | Dokumen desain awal (commit pertama, sebelum aturan branch dipakai) |
| 12 Des | #10 | `docs/pembagian-tim` | #11 | Pembagian anggota, aturan branch dan PR, jadwal baru |
| 12 Des | #1 | `fitur/kerangka` | #12 | Kerangka Go, koneksi MySQL, fungsi bersama, `schema.sql`, `seed.sql` |
| 12 Des | #13 | `docs/catatan` | #14 | Catatan ini |
| 12 Des | #2 | `fitur/login` | #15 | Register, login, logout, token API, role, CSRF, header keamanan, rate limit |
| 14 Des | #4 | `API-and-hardening` | #16 | API ruangan dan validasi input |
| 14 Des | #5 | `fitur/booking` | #17 | Booking bagian 1: aturan jadwal, hari libur Nager.Date, simpan/ubah/batal di database. Halaman web menyusul |
| 14 Des | #5 | `fitur/booking-web` | #18 | Booking bagian 2: halaman buat, ubah jadwal, batal, daftar hari libur 2 bulan ke depan |
| 15 Des | #3 | `ruangan` | #19 | Daftar dan detail ruangan, peta, kelola ruangan dan alat oleh admin |
| 15 Des | #6 | `fitur/booking-api` | #20 | API booking: daftar, buat, ubah jadwal, batal, dan test dengan MySQL |
| 16 Des | #7, #8 | `dashboard` | #22 | Dashboard (mendatang, riwayat, cuaca Open-Meteo), ulasan, API dashboard dan ulasan, test |
| 16 Des | #21 | `desain/tampilan-lengkap` | #23 | Tampilan baru semua halaman, pilihan tanggal dan jam, denah alat, foto ruangan |
| 16 Des | #24 | `fitur/persetujuan-booking` | #25 | Persetujuan booking oleh admin, batas 90 hari, tutup di hari libur, jam on/off, dan perbaikan keamanan |
| 16 Des | #26 | `desain/bootstrap` | #27 | Bootstrap 5.3.9 untuk semua halaman, warna status booking, denah alat dan halaman "Lupa password" dihapus. Repo ini dibuat dari branch ini |

## 3. Keamanan

| Kontrol | Ancaman yang dicegah | Lokasi | Sejak |
|---|---|---|---|
| Timeout baca header, baca body, tulis, dan idle | Koneksi lambat yang sengaja menahan server (Slowloris) | `main.go`, `http.Server` | #12 |
| Body JSON maksimal 1 MB, lalu semua body termasuk form | Request raksasa yang menghabiskan memori | `render.go` `readJSON`; `middleware.go` `limitBody` | #12, #15 |
| Field JSON yang tidak dikenal ditolak | Mass assignment, misalnya mengirim `"role":"admin"` | `render.go`, `readJSON` | #12 |
| Pesan error umum ke user, detail hanya di log | Bocornya struktur database atau kode lewat pesan error | `render.go`, `serverError` | #12, #15 |
| Folder `/static/` tidak menampilkan daftar isi | Orang luar melihat file apa saja yang ada di server | `main.go`, `staticFiles` | #12 |
| Template memakai `html/template` | XSS: teks dari user di-escape otomatis | `render.go` | #12 |
| Konfigurasi dan password di `.env`, file itu di-`.gitignore` | Password database dan admin ikut ter-upload ke GitHub | `.gitignore`, `.env.example` | #12 |
| Server mendengar di `127.0.0.1` secara default | Aplikasi development terbuka ke jaringan lain | `.env.example`, `ADDR` | #12 |
| Password disimpan sebagai hash bcrypt | Password asli terbaca kalau database bocor | `auth.go`, `register` | #15 |
| Password 8 sampai 72 karakter | Password lemah; bcrypt diam-diam memotong setelah 72 byte | `auth.go`, `validateRegister` | #15 |
| Pesan login sama untuk email tidak terdaftar dan password salah, dan bcrypt tetap dijalankan | Penyerang menebak email mana yang terdaftar, dari pesan maupun dari waktu respons | `auth.go`, `authenticate` | #15 |
| Register selalu membuat role `customer` | User mendaftarkan diri sebagai admin | `auth.go`, `register` | #15 |
| Akun admin dari environment variable, bukan dari kode | Password admin tertulis di GitHub | `auth.go`, `ensureAdmin` | #15 |
| Token session acak 128 bit (`crypto/rand`) | Token ditebak | `auth.go`, `createSession` | #15 |
| Database hanya menyimpan hash SHA-256 token | Isi tabel `sessions` yang bocor dipakai untuk login | `auth.go`, `hashToken` | #15 |
| Session berlaku 24 jam dan dihapus saat logout | Token curian dipakai selamanya | `auth.go`, `createSession`, `logout` | #15 |
| Token baru setiap login | Session fixation | `auth.go`, `startSession` | #15 |
| Cookie `HttpOnly`, `SameSite=Lax`, `Secure` saat HTTPS | Token dicuri lewat JavaScript (XSS) atau ikut terkirim dari situs lain | `auth.go`, `startSession` | #15 |
| Cek CSRF bawaan Go (`http.CrossOriginProtection`) | Situs lain mengirim form POST atas nama user yang sedang login | `main.go`, `routes` | #15 |
| API hanya menerima `Authorization: Bearer`, tidak menerima cookie | CSRF ke API | `middleware.go`, `sessionToken` | #15 |
| `requireLogin` dan `requireAdmin` | Halaman atau API dibuka tanpa login, atau customer membuka fitur admin | `middleware.go` | #15 |
| Login dibatasi 5 percobaan per menit per IP, gabungan web dan API | Menebak password berulang-ulang (brute force) | `auth.go` `registerAuthRoutes`; `middleware.go` `limiter` | #15 |
| IP diambil dari koneksi, bukan header `X-Forwarded-For` | Penyerang memalsukan IP untuk lolos dari rate limit | `middleware.go`, `clientIP` | #15 |
| Header `Content-Security-Policy` | Script dari luar dijalankan di halaman (XSS) | `middleware.go`, `securityHeaders` | #15 |
| Header `X-Frame-Options: DENY` dan `frame-ancestors 'none'` | Halaman dimasukkan ke iframe situs lain (clickjacking) | `middleware.go`, `securityHeaders` | #15 |
| Header `X-Content-Type-Options: nosniff` | Browser salah menebak jenis file lalu menjalankannya | `middleware.go`, `securityHeaders` | #15 |
| Query memakai parameter `?` | SQL injection | semua query di `auth.go`, `rooms.go`, `rooms_api.go`, `bookings*.go`, `dashboard*.go` | #15 |
| Kunci baris ruangan (`FOR UPDATE`), cek bentrok, dan simpan dalam satu transaksi | Dua orang memesan jam yang sama pada saat bersamaan (double booking) | `bookings.go`, `lockRoom`, `checkSlotFree` | #17 |
| Harga dihitung di server dari harga ruangan | User mengubah harga lewat form atau API | `bookings.go`, `totalPrice` | #17 |
| Query booking selalu memakai `user_id` pemilik; milik orang lain dianggap tidak ada | User melihat atau mengubah booking orang lain dengan mengganti id (IDOR) | `bookings.go`, `bookingByOwner` | #17 |
| Validasi jadwal di fungsi inti, bukan hanya di handler | Web atau API lupa memvalidasi | `bookings.go`, `createBooking`, `rescheduleBooking` | #17 |
| Hanya booking aktif yang belum dimulai yang bisa diubah atau dibatalkan | Mengubah riwayat booking yang sudah lewat | `bookings.go`, `canChange` | #17 |
| API hari libur: timeout 5 detik, balasan maksimal 1 MB, hanya tahun ini dan depan, gagal tidak menghentikan booking | API luar lambat atau rusak membuat aplikasi ikut macet; tanggal asal memicu banyak panggilan keluar | `bookings.go`, `holidayCache` | #17 |
| Buat booking dibatasi 10 per menit per IP; web dan API memakai limiter yang sama | Mengisi jadwal ruangan dengan booking palsu secara massal | `bookings.go`, `bookingLimit` | #18, #20 |
| Semua route booking memakai `requireLogin`; id yang bukan milik sendiri atau bukan angka dijawab 404 | Membuka booking orang lain lewat URL | `bookings.go`, `ownedBookingForm`, `bookingFailed` | #18 |
| API booking menolak field `total_price`, `status`, dan `user_id` | User menentukan harga sendiri atau membuat booking atas nama orang lain | `bookings_api.go`, `slotInput`; `render.go`, `readJSON` | #20 |
| Query ulasan selalu memakai `user_id` pemilik booking; milik orang lain dijawab 404 | User membaca, mengubah, atau menghapus ulasan orang lain dengan mengganti id (IDOR) | `dashboard.go`, `reviewByOwner`, `updateReview`, `deleteReview` | #22 |
| Pemilik, status, dan jam selesai booking dicek di server sebelum ulasan disimpan | Ulasan palsu untuk booking orang lain, yang dibatalkan, atau yang belum selesai | `dashboard.go`, `createReview`, `finished` | #22 |
| `UNIQUE (booking_id)` menjaga satu booking satu ulasan | Spam ulasan lewat banyak request bersamaan | `schema.sql`; `dashboard.go`, `createReview` | #22 |
| Rating 1 sampai 5 dan komentar maksimal 500 karakter dicek di server | Batas di form dilewati dengan mengirim request langsung | `dashboard.go`, `validateReview` | #22 |
| Komentar tampil lewat `html/template` biasa, tanpa `template.HTML` | Stored XSS: komentar berisi `<script>` dijalankan di browser pengunjung lain | `templates/dashboard.html`, `templates/rooms_detail.html` | #22 |
| API ulasan menolak field yang tidak dikenal, misalnya `user_id` | User menulis ulasan atas nama orang lain | `dashboard_api.go`, `reviewInput`; `render.go`, `readJSON` | #22 |
| API cuaca: timeout 5 detik, balasan maksimal 1 MB, disimpan 1 jam, jeda 1 menit setelah gagal | API luar lambat atau rusak membuat dashboard ikut macet; kuota Open-Meteo habis | `dashboard.go`, `forecastCache` | #22 |
| Ubah jadwal mengunci ruangan sebelum membaca booking lain | Double booking lewat ubah jadwal: sebelumnya 10 booking bisa pindah bersamaan ke jam yang sama. | `bookings.go`, `rescheduleBooking` | #25 |
| Booking baru, ubah jadwal, dan batal harus disetujui admin; hanya role admin yang bisa menjawab | Customer mengisi atau mengosongkan jadwal tanpa diketahui studio | `bookings_approval.go`, `approveRequest`, `rejectRequest` | #25 |
| Persetujuan menyertakan jadwal yang dilihat admin, dan ditolak kalau sudah berubah | Customer mengganti jadwal tepat sebelum admin menekan Setujui | `bookings_approval.go`, `checkRequest` | #25 |
| Paling banyak 5 booking pending per customer | Satu akun menahan semua jam tanpa pernah disetujui | `bookings.go`, `checkPendingLimit` | #25 |
| Booking paling jauh 90 hari | Jadwal bertahun-tahun ke depan dipenuhi booking | `bookings.go`, `validateSlot` | #25 |
| Register dibatasi 10 per menit per IP | Membuat akun massal dan membebani CPU lewat bcrypt | `auth.go`, `registerAuthRoutes` | #25 |
| Server file hanya melihat folder `static` | File template terbaca lewat `/static/%2e%2e/templates/` | `main.go`, `staticFiles` | #25 |
| `Cache-Control: no-store` untuk user yang login | Halaman pribadi terlihat lewat tombol Back setelah logout di komputer bersama | `middleware.go`, `loadUser` | #25 |
| API hari libur yang gagal dicoba lagi paling cepat satu menit kemudian | Halaman booking menunggu timeout di setiap request saat API luar mati | `bookings.go`, `holidayCache` | #25 |

### Alur login

```
Browser                         Server                              Database
POST /login (email, password) -> rate limit, cek CSRF
                                 cari user, bandingkan bcrypt     -> users
                                 buat token acak, simpan hash-nya -> sessions
                              <- Set-Cookie: session=<token> (HttpOnly)
GET /halaman (cookie)         -> hash token, cari session aktif   -> sessions JOIN users
                                 simpan user di context request
                                 requireLogin / requireAdmin
```

API sama, hanya token didapat dari `POST /api/login` dan dikirim lewat header `Authorization: Bearer <token>`.

### Alur buat booking

```
validateSlot (jam 09-22, belum lewat)
BEGIN
  SELECT ruangan ... FOR UPDATE     <- booking lain untuk ruangan ini menunggu di sini
  cek bentrok: start_hour < end_baru AND end_hour > start_baru
  INSERT booking, harga dihitung server
COMMIT, status pending             <- kunci dilepas, yang menunggu lanjut dan melihat booking ini
```

## 4. Pertanyaan yang mungkin muncul

Test yang disebut di bagian ini ada di repo pengembangan.

**Kenapa tidak pakai framework?**
`net/http` di Go sudah mendukung route dengan method dan parameter (`GET /rooms/{id}`).
Lebih sedikit dependensi berarti lebih sedikit kode pihak ketiga yang perlu dipercaya.

**Kenapa Bootstrap disimpan di `static/`, bukan dari CDN?**
CSP hanya mengizinkan CSS dari server sendiri. Dengan file lokal, CSP tidak perlu dilonggarkan dan
tampilan tetap jalan tanpa internet. JavaScript Bootstrap tidak dipasang karena tidak dibutuhkan:
menu selalu terbuka, dan bagian buka-tutup memakai tag HTML `<details>`.

**Kenapa token di database di-hash, padahal token sudah acak?**
Kalau isi tabel `sessions` bocor, penyerang hanya mendapat hash. Hash tidak bisa dipakai
sebagai cookie, jadi tidak bisa dipakai untuk login.

**Kenapa SHA-256 untuk token, tapi bcrypt untuk password?**
Password dibuat manusia dan mudah ditebak, jadi butuh hash yang sengaja lambat (bcrypt).
Token berisi 128 bit acak yang mustahil ditebak, jadi hash cepat sudah cukup.

**Kenapa API tidak menerima cookie?**
Browser mengirim cookie secara otomatis, termasuk dari situs lain, dan itulah yang membuat CSRF
mungkin terjadi. Header `Authorization` harus diisi sengaja oleh pemanggil.

**Kenapa file dipisah per anggota?**
Supaya tiga orang bisa bekerja paralel tanpa sering konflik saat merge.
File bersama hanya diubah satu orang.

**Bagaimana mencegah double booking?**
Cek bentrok saja tidak cukup: dua request bisa cek bersamaan, sama-sama melihat jadwal kosong,
lalu sama-sama menyimpan. Karena itu baris ruangan dikunci dulu dengan `FOR UPDATE`, sehingga
request kedua menunggu sampai yang pertama selesai. Diuji dengan 20 request bersamaan untuk
slot yang sama: 1 berhasil, 19 ditolak, di database hanya ada 1 baris. Saat `FOR UPDATE` dicabut
untuk percobaan, 8 dari 20 request lolos. Test-nya `TestBookingAPIConcurrent`.

**Kenapa web dan API booking memakai fungsi yang sama?**
Aturan jadwal, harga, kepemilikan, dan anti bentrok hanya ada di satu tempat (`bookings.go`).
Kalau ditulis dua kali, salah satunya bisa lupa diperbarui dan menjadi celah.

**Kenapa booking orang lain dijawab 404, bukan 403?**
403 memberi tahu bahwa booking dengan id itu ada. 404 tidak membocorkan apa pun.

**Kalau API hari libur mati?**
Booking tetap bisa diajukan, termasuk di tanggal libur, dan admin yang memutuskan saat persetujuan. Kegagalan dicatat di log.

**Kalau Open-Meteo mati?**
Dashboard tetap tampil tanpa baris cuaca. Setelah gagal, server menunggu satu menit sebelum mencoba
lagi, jadi pengunjung berikutnya tidak ikut menunggu timeout. Test-nya `TestReviewWeb` dan `TestForecastFailure`.

**Kenapa cuaca disimpan satu jam, padahal hari libur disimpan selama server hidup?**
Hari libur tidak berubah, sedangkan perkiraan cuaca diperbarui terus. Satu jam cukup baru dan
tetap hemat panggilan.

**Bagaimana tahu booking sudah selesai, padahal tidak ada status "selesai"?**
Dihitung dari tanggal dan jam selesai dibanding waktu sekarang (WIB), di fungsi `finished`.
Tidak perlu status baru atau proses yang mengubah status secara berkala.

**Kenapa tabel `reviews` tidak punya `user_id` dan `room_id`?**
Keduanya sudah ada di `bookings`. Pemilik dan ruangan diambil lewat `JOIN`, jadi tidak mungkin ada
ulasan yang pemiliknya berbeda dari pemilik booking.

**Bagaimana kalau komentar berisi `<script>`?**
Teks disimpan apa adanya, lalu `html/template` mengubahnya menjadi `&lt;script&gt;` saat ditampilkan.
CSP menjadi lapisan kedua. Diuji di dashboard dan di detail ruangan.

**Kenapa seed memakai `CURDATE()`?**
Supaya data contoh selalu punya booking yang sudah lewat, yang mendatang, dan yang menunggu persetujuan,
kapan pun database diimpor ulang.
