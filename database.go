package main

import (
	"database/sql"
	"log"

	_ "modernc.org/sqlite"
)

var db *sql.DB

func InitDB() {
	var err error
	db, err = sql.Open("sqlite", "beauty.db")
	if err != nil {
		log.Fatal("Ошибка открытия БД:", err)
	}

	query := `
	CREATE TABLE IF NOT EXISTS services (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT,
		price INTEGER
	);`

	_, err = db.Exec(query)
	if err != nil {
		log.Fatal("Ошибка создания таблицы:", err)
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM services").Scan(&count)
	if count == 0 {
		db.Exec("INSERT INTO services (name, price) VALUES ('Маникюр', 1500), ('Педикюр', 2000), ('Брови', 800)")
		log.Println("Тестовые услуги добавлены в БД")
	}
}
