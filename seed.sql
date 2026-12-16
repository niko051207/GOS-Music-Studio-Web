-- Data contoh. Jalankan setelah schema.sql: mysql -u root gos_studio < seed.sql
-- Akun customer: budi@gos.test / customer123
-- Akun admin dibuat otomatis saat program jalan (ADMIN_EMAIL, ADMIN_PASSWORD).
-- Tanggal booking dihitung dari hari ini, jadi selalu ada satu yang lewat,
-- satu yang mendatang, dan satu yang menunggu persetujuan admin.

INSERT INTO users (id, name, email, password_hash, role) VALUES
  (1, 'Budi Santoso', 'budi@gos.test', '$2a$10$DIMmoezPBsZpNLmV0Y47uOn8jIhfskP4iNitHhHIj87zcSlIosBn6', 'customer');

INSERT INTO rooms (id, name, description, price_per_hour) VALUES
  (1, 'Ruang A', 'Ruang latihan band, kedap suara, muat 6 orang.', 75000),
  (2, 'Ruang B', 'Ruang latihan akustik, cocok untuk duo atau trio.', 50000),
  (3, 'Ruang Rekaman', 'Ruang rekaman dengan control room dan operator.', 150000);

INSERT INTO equipment (room_id, name, quantity) VALUES
  (1, 'Drum set', 1),
  (1, 'Ampli gitar', 2),
  (1, 'Ampli bass', 1),
  (1, 'Mikrofon', 3),
  (2, 'Gitar akustik', 2),
  (2, 'Keyboard', 1),
  (2, 'Mikrofon', 2),
  (3, 'Audio interface', 1),
  (3, 'Mikrofon kondenser', 2),
  (3, 'Monitor speaker', 2);

INSERT INTO bookings (user_id, room_id, date, start_hour, end_hour, total_price, status) VALUES
  (1, 1, CURDATE() - INTERVAL 3 DAY, 10, 12, 150000, 'booked'),
  (1, 2, CURDATE() + INTERVAL 2 DAY, 14, 16, 100000, 'booked'),
  (1, 3, CURDATE() + INTERVAL 4 DAY, 10, 12, 300000, 'pending');
