package sqlite

import (
	"beauty-bot/internal/models" // Вот тут должно быть имя из go.mod
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/glebarez/go-sqlite"
)

type Repo struct {
	DB *sql.DB
}

// Init создает таблицы, если их нет
func (r *Repo) Init() error {
	query := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY,
		username TEXT,
		full_name TEXT,
		sub_until DATETIME,
		is_admin BOOLEAN DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS slots (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		start_time DATETIME UNIQUE,
		is_free BOOLEAN DEFAULT 1
	);

	CREATE TABLE IF NOT EXISTS appointments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		slot_id INTEGER,
		customer_id INTEGER,
		customer_name TEXT,
		service_type TEXT,
		address TEXT,
		price INTEGER DEFAULT 0,
		prepay_amount INTEGER DEFAULT 0,
		is_confirmed BOOLEAN DEFAULT 0,
		is_prepaid BOOLEAN DEFAULT 0,
		feedback_sent BOOLEAN DEFAULT 0,
		FOREIGN KEY(slot_id) REFERENCES slots(id)
	);

	CREATE TABLE IF NOT EXISTS finance_resets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		reset_at DATETIME
	);

	CREATE TABLE IF NOT EXISTS blacklist (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER UNIQUE
	);

	CREATE TABLE IF NOT EXISTS pending_payments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER,
		kind TEXT,
		appointment_id INTEGER,
		expires_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS admin_states (
		admin_id INTEGER PRIMARY KEY,
		portfolio_add_active INTEGER DEFAULT 0,
		broadcast_active INTEGER DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS temp_broadcast (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		admin_id INTEGER,
		text TEXT,
		file_id TEXT
	);

	CREATE TABLE IF NOT EXISTS portfolio_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		file_id TEXT
	);
	`
	_, err := r.DB.Exec(query)
	return err
}

// IsVIP проверяет, активна ли подписка Elite Club
func (r *Repo) IsVIP(userID int64) bool {
	var subUntil *time.Time
	err := r.DB.QueryRow("SELECT sub_until FROM users WHERE id = ?", userID).Scan(&subUntil)
	if err != nil || subUntil == nil {
		return false
	}
	return subUntil.After(time.Now())
}

// GetFinances считает деньги с учетом записей и подписок
func (r *Repo) GetFinances() (models.FinanceReport, error) {
	var report models.FinanceReport
	var lastReset time.Time

	// Узнаем дату последнего обнуления (если была)
	err := r.DB.QueryRow("SELECT reset_at FROM finance_resets ORDER BY id DESC LIMIT 1").Scan(&lastReset)
	if err == sql.ErrNoRows {
		lastReset = time.Unix(0, 0) // Если никогда не обнуляли, берем начало времен
	}

	// Считаем заработанное: предоплаты (is_prepaid = 1) которые уже прошли
	var prepaymentsEarned int
	err = r.DB.QueryRow(`
		SELECT COALESCE(SUM(a.prepay_amount), 0) FROM appointments a
		JOIN slots s ON a.slot_id = s.id
		WHERE a.is_prepaid = 1 AND s.start_time > ?`,
		lastReset).Scan(&prepaymentsEarned)

	// Считаем заработанное от Elite Club подписок
	var subscriptionsEarned int
	err = r.DB.QueryRow(`
		SELECT COALESCE(COUNT(*) * 500, 0) FROM users
		WHERE sub_until IS NOT NULL AND sub_until > datetime('now')`,
	).Scan(&subscriptionsEarned)

	// Все заработанное = предоплаты + подписки
	report.Earned = prepaymentsEarned + subscriptionsEarned

	// Считаем ожидаемое: (цена - предоплата) для подтвержденных записей в БУДУЩЕМ
	err = r.DB.QueryRow(`
		SELECT COALESCE(SUM(a.price - a.prepay_amount), 0) FROM appointments a
		JOIN slots s ON a.slot_id = s.id
		WHERE a.is_confirmed = 1 AND s.start_time > datetime('now')`).Scan(&report.Planned)

	return report, nil
}

// ResetFinances фиксирует точку обнуления "заработанного"
func (r *Repo) ResetFinances() error {
	_, err := r.DB.Exec("INSERT INTO finance_resets (reset_at) VALUES (datetime('now'))")
	return err
}

// GetStatistics возвращает статистику по записям за всё время
func (r *Repo) GetStatistics() (models.StatisticsReport, error) {
	var report models.StatisticsReport

	// Самый популярный день недели
	// Используем strftime для извлечения дня недели (0 - воскресенье, 6 - суббота)
	err := r.DB.QueryRow(`
		SELECT 
			strftime('%w', s.start_time) as dow,
			COUNT(*) as cnt
		FROM appointments a
		JOIN slots s ON a.slot_id = s.id
		GROUP BY strftime('%w', s.start_time)
		ORDER BY cnt DESC
		LIMIT 1
	`).Scan(&report.MostPopularDay, &report.MostPopularDayCount)

	if err != nil && err != sql.ErrNoRows {
		return report, err
	}

	// Самая популярная услуга (по price - так как это идентификатор услуги)
	err = r.DB.QueryRow(`
		SELECT 
			price,
			COUNT(*) as cnt
		FROM appointments
		WHERE price > 0
		GROUP BY price
		ORDER BY cnt DESC
		LIMIT 1
	`).Scan(&report.MostPopularServicePrice, &report.MostPopularServiceCount)

	if err != nil && err != sql.ErrNoRows {
		return report, err
	}

	return report, nil
}

// GetTotalAppointmentsCount возвращает общее количество записей за всё время
func (r *Repo) GetTotalAppointmentsCount() (int, error) {
	var count int
	err := r.DB.QueryRow("SELECT COUNT(*) FROM appointments").Scan(&count)
	return count, err
}

// GetAppointmentsByDayOfWeek возвращает количество записей по каждому дню недели
func (r *Repo) GetAppointmentsByDayOfWeek() (map[string]int, error) {
	result := make(map[string]int)
	days := []string{"Воскресенье", "Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота"}

	rows, err := r.DB.Query(`
		SELECT 
			strftime('%w', s.start_time) as dow,
			COUNT(*) as cnt
		FROM appointments a
		JOIN slots s ON a.slot_id = s.id
		GROUP BY strftime('%w', s.start_time)
		ORDER BY dow
	`)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	for rows.Next() {
		var dow string
		var cnt int
		if err := rows.Scan(&dow, &cnt); err != nil {
			continue
		}
		dowInt := 0
		fmt.Sscanf(dow, "%d", &dowInt)
		if dowInt >= 0 && dowInt < len(days) {
			result[days[dowInt]] = cnt
		}
	}

	return result, nil
}

// GetAppointmentsByService возвращает количество записей по каждой услуге
func (r *Repo) GetAppointmentsByService() (map[string]int, error) {
	result := make(map[string]int)

	rows, err := r.DB.Query(`
		SELECT 
			price,
			COUNT(*) as cnt
		FROM appointments
		WHERE price > 0
		GROUP BY price
		ORDER BY cnt DESC
	`)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	serviceNames := map[int]string{
		2000: "Маникюр",
		2500: "Педикюр",
		3000: "Гель",
		4500: "Наращивание",
		1600: "Маникюр (VIP)",
		2001: "Педикюр (VIP)",
		2400: "Гель (VIP)",
		3600: "Наращивание (VIP)",
	}

	for rows.Next() {
		var price int
		var cnt int
		if err := rows.Scan(&price, &cnt); err != nil {
			continue
		}
		name := serviceNames[price]
		if name == "" {
			name = fmt.Sprintf("Услуга %d₽", price)
		}
		result[name] = cnt
	}

	return result, nil
}

// IsBlacklisted проверяет, забанен ли пользователь
func (r *Repo) IsBlacklisted(userID int64) bool {
	var id int
	err := r.DB.QueryRow("SELECT id FROM blacklist WHERE user_id = ?", userID).Scan(&id)
	return err == nil
}

// GetAvailableSlots возвращает слоты: на 21 день для VIP, на 14 для обычных
func (r *Repo) GetAvailableSlots(isVIP bool) ([]models.Slot, error) {
	days := 14
	if isVIP {
		days = 21
	}
	log.Printf("📅 Запрашиваем слоты на %d дней (VIP: %v)", days, isVIP)

	rows, err := r.DB.Query(`
		SELECT id, start_time FROM slots 
		WHERE is_free = 1 AND start_time > datetime('now') AND start_time <= datetime('now', '+' || ? || ' days')
		ORDER BY start_time ASC`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var slots []models.Slot
	for rows.Next() {
		var s models.Slot
		rows.Scan(&s.ID, &s.StartTime)
		slots = append(slots, s)
	}
	log.Printf("📅 Найдено свободных слотов: %d", len(slots))
	return slots, nil
}
