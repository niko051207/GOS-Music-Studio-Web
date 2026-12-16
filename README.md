# GOS Music Studio

Web booking ruangan studio musik. Proyek akhir Pemrograman Web, Go dan MySQL.

- [Dokumen desain](docs/DESAIN.md): cakupan, database, route, aturan, cara kerja tim.
- [Catatan pengerjaan dan keamanan](docs/CATATAN.md): riwayat pengerjaan dan kontrol keamanan.
- [Repo pengembangan](https://github.com/niko051207/GOS-Music-Studio): issue, PR, riwayat commit tiap anggota, dan test.

## Menjalankan

Butuh Go 1.26 atau lebih baru, dan MySQL 8 (misalnya dari Laragon) yang sudah berjalan.

1. Buat database dan isi data contoh. `schema.sql` menghapus data lama.

   ```
   mysql -u root < schema.sql
   mysql -u root gos_studio < seed.sql
   ```

   Di PowerShell, `<` tidak bisa dipakai. Gunakan:

   ```powershell
   Get-Content schema.sql | mysql -u root
   Get-Content seed.sql | mysql -u root gos_studio
   ```

2. Salin `.env.example` menjadi `.env`, lalu sesuaikan `DB_DSN` kalau user atau password MySQL berbeda.

3. Jalankan, lalu buka http://127.0.0.1:8080

   ```
   go run .
   ```

## Akun demo

| Role | Email | Password |
|---|---|---|
| Customer | budi@gos.test | customer123 |
| Admin | sesuai `ADMIN_EMAIL` di `.env` | sesuai `ADMIN_PASSWORD` |

## Struktur

| File | Isi | Pemilik |
|---|---|---|
| `main.go` | konfigurasi, koneksi database, daftar route | bersama |
| `render.go` | `render`, `readJSON`, `writeJSON`, `writeError` | bersama |
| `auth.go` | login, register, session, akun admin | bersama |
| `middleware.go` | `currentUser`, `requireLogin`, `requireAdmin`, `rateLimit`, header keamanan | bersama |
| `rooms.go` | halaman ruangan, kelola ruangan dan alat, peta | Anggota 1 |
| `rooms_api.go` | API ruangan dan validasinya | Anggota 1 |
| `bookings.go` | booking | Anggota 2 |
| `bookings_approval.go` | persetujuan booking oleh admin | Anggota 2 |
| `bookings_api.go` | API booking | Anggota 2 |
| `schedule.go` | pilihan tanggal dan jam di form booking | Anggota 2 |
| `dashboard.go` | dashboard, ulasan, dan cuaca | Anggota 3 |
| `dashboard_api.go` | API dashboard dan ulasan | Anggota 3 |
| `templates/` | `layout.html` dan satu file per halaman | sesuai fitur |
| `static/bootstrap.min.css` | Bootstrap 5.3.9, jangan diubah | bersama |
| `static/style.css` | warna cherry, font judul, hero, pilihan tanggal dan jam | bersama |
| `static/fonts/`, `static/img/` | font judul dan foto | bersama |
| `schema.sql`, `seed.sql` | tabel dan data contoh | bersama |

Halaman baru: buat `templates/<nama>.html` berisi `{{define "content"}} ... {{end}}`,
lalu panggil `render(w, r, "<nama>", data)`. Di template, data ada di `.Data` dan user yang login di `.User`.

Foto ruangan diambil dari `static/img/ruang-<id>.jpg`. Ruangan tanpa foto menampilkan kotak "Belum ada foto".

## Sumber foto dan font

Foto dari Unsplash, dipakai sesuai [Unsplash License](https://unsplash.com/license), dipotong dan dikecilkan.

| File | Fotografer |
|---|---|
| `beranda.jpg` | [John Matychuk](https://unsplash.com/photos/music-room-with-lights-turned-on-gUK3lA3K7Yo) |
| `ruang-1.jpg` | [Jacob Hodgson](https://unsplash.com/photos/black-and-brown-drum-set-zSidqBfl7DY) |
| `ruang-2.jpg` | [Studio Lego](https://unsplash.com/photos/a-recording-studio-with-instruments-and-equipment-XLlyBSLdqoU) |
| `ruang-3.jpg` | [Caught In Joy](https://unsplash.com/photos/recording-studio-with-guitars-and-console-ptVBlniJi50) |

Font judul Bevan memakai SIL Open Font License, teksnya di `static/fonts/OFL.txt`.
