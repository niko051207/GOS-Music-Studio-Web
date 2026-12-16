-- Membuat ulang semua tabel. Data lama ikut terhapus.
-- Jalankan: mysql -u root < schema.sql

CREATE DATABASE IF NOT EXISTS gos_studio CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
USE gos_studio;

DROP TABLE IF EXISTS reviews;
DROP TABLE IF EXISTS bookings;
DROP TABLE IF EXISTS equipment;
DROP TABLE IF EXISTS rooms;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;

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
