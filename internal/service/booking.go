package service

import (
	"beauty-bot/internal/models"
	"beauty-bot/internal/repository/sqlite"
	"log"
	"time"
)

const PrepayLockMinutes = 15

type BookingService struct {
	Repo *sqlite.Repo
}

// AutoGenerateSlots создает рабочие часы на 21 день вперед (9:00 - 21:00 каждый час)
func (b *BookingService) AutoGenerateSlots() error {
	count := 0
	for i := 0; i < 21; i++ {
		date := time.Now().AddDate(0, 0, i)
		// Генерируем слоты с 9:00 до 21:00 каждый час
		for hour := 9; hour <= 21; hour++ {
			slotTime := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, time.Local)

			// INSERT OR IGNORE чтобы не дублировать
			result, err := b.Repo.DB.Exec(`
				INSERT OR IGNORE INTO slots (start_time, is_free) 
				VALUES (?, 1)`, slotTime)
			if err != nil {
				return err
			}
			rows, _ := result.RowsAffected()
			count += int(rows)
		}
	}
	log.Printf("✅ Создано слотов: %d", count)
	return nil
}

// GenerateNextDaySlots генерирует слоты на завтрашний день (вызывается каждый день)
func (b *BookingService) GenerateNextDaySlots() error {
	tomorrow := time.Now().AddDate(0, 0, 1)
	// Генерируем слоты с 9:00 до 21:00 каждый час
	for hour := 9; hour <= 21; hour++ {
		slotTime := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), hour, 0, 0, 0, time.Local)

		_, err := b.Repo.DB.Exec(`
			INSERT OR IGNORE INTO slots (start_time, is_free) 
			VALUES (?, 1)`, slotTime)
		if err != nil {
			return err
		}
	}
	return nil
}

// StartSlotGenerator запускает фоновый генератор слотов (каждый день в полночь)
func (b *BookingService) StartSlotGenerator() {
	go func() {
		for {
			// Вычисляем время до полуночи
			now := time.Now()
			nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.Local)
			duration := nextMidnight.Sub(now)

			// Ждем до полуночи
			time.Sleep(duration)

			// Генерируем слоты на завтра
			if err := b.GenerateNextDaySlots(); err != nil {
				log.Println("Ошибка генерации слотов:", err)
			}
		}
	}()
}

// GetAvailableDays возвращает список доступных дат
// Если пользователь VIP (Elite Club) — даем на 21 день, иначе на 14
func (b *BookingService) GetAvailableDays(userID int64) ([]models.Slot, error) {
	isVIP := b.Repo.IsVIP(userID)
	return b.Repo.GetAvailableSlots(isVIP)
}

// CreateAppointment создает запись и помечает слот как занятый
func (b *BookingService) CreateAppointment(app models.Appointment) error {
	tx, err := b.Repo.DB.Begin()
	if err != nil {
		return err
	}

	// Создаем запись
	_, err = tx.Exec(`
		INSERT INTO appointments (slot_id, customer_id, customer_name, price, is_confirmed) 
		VALUES (?, ?, ?, ?, 0)`,
		app.SlotID, app.CustomerID, app.CustomerName, app.Price)

	if err != nil {
		tx.Rollback()
		return err
	}

	// Помечаем слот как занятый
	_, err = tx.Exec("UPDATE slots SET is_free = 0 WHERE id = ?", app.SlotID)
	if err != nil {
		tx.Rollback()
		return err
	}

	return tx.Commit()
}

// ReserveSlotForPrepayment резервирует слот и создает pending payment
func (b *BookingService) ReserveSlotForPrepayment(slotID int, userID int64, customerName, serviceType, address string, totalPrice, prepayAmount, lockMinutes int) (int, int, error) {
	tx, err := b.Repo.DB.Begin()
	if err != nil {
		return 0, 0, err
	}

	// Создаем запись
	result, err := tx.Exec(`
		INSERT INTO appointments (slot_id, customer_id, customer_name, service_type, address, price, prepay_amount, is_confirmed) 
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
		slotID, userID, customerName, serviceType, address, totalPrice, prepayAmount)

	if err != nil {
		tx.Rollback()
		return 0, 0, err
	}

	appointmentID, _ := result.LastInsertId()

	// Помечаем слот как занятый
	_, err = tx.Exec("UPDATE slots SET is_free = 0 WHERE id = ?", slotID)
	if err != nil {
		tx.Rollback()
		return 0, 0, err
	}

	// Создаем pending payment
	expiry := time.Now().Add(time.Duration(lockMinutes) * time.Minute)
	result, err = tx.Exec(`
		INSERT INTO pending_payments (user_id, kind, appointment_id, expires_at)
		VALUES (?, 'booking_prepayment', ?, ?)`,
		userID, appointmentID, expiry)

	if err != nil {
		tx.Rollback()
		return 0, 0, err
	}

	paymentID, _ := result.LastInsertId()

	err = tx.Commit()
	return int(appointmentID), int(paymentID), err
}

// ConfirmBookingPrepayment подтверждает предоплату
func (b *BookingService) ConfirmBookingPrepayment(paymentID int) (int, int64, error) {
	var appointmentID int
	var userID int64

	err := b.Repo.DB.QueryRow(`
		SELECT appointment_id, user_id FROM pending_payments WHERE id = ?`, paymentID).Scan(&appointmentID, &userID)
	if err != nil {
		return 0, 0, err
	}

	// Подтверждаем запись
	_, err = b.Repo.DB.Exec("UPDATE appointments SET is_confirmed = 1, is_prepaid = 1 WHERE id = ?", appointmentID)
	if err != nil {
		return 0, 0, err
	}

	// Удаляем pending payment
	_, _ = b.Repo.DB.Exec("DELETE FROM pending_payments WHERE id = ?", paymentID)

	return appointmentID, userID, nil
}

// DeclineBookingPrepayment отклоняет предоплату и освобождает слот
func (b *BookingService) DeclineBookingPrepayment(paymentID int) (int64, error) {
	var appointmentID int
	var userID int64

	err := b.Repo.DB.QueryRow(`
		SELECT appointment_id, user_id FROM pending_payments WHERE id = ?`, paymentID).Scan(&appointmentID, &userID)
	if err != nil {
		return 0, err
	}

	// Получаем slot_id и удаляем запись
	var slotID int
	err = b.Repo.DB.QueryRow("SELECT slot_id FROM appointments WHERE id = ?", appointmentID).Scan(&slotID)
	if err != nil {
		return 0, err
	}

	// Удаляем запись
	_, _ = b.Repo.DB.Exec("DELETE FROM appointments WHERE id = ?", appointmentID)

	// Освобождаем слот
	_, _ = b.Repo.DB.Exec("UPDATE slots SET is_free = 1 WHERE id = ?", slotID)

	// Удаляем pending payment
	_, _ = b.Repo.DB.Exec("DELETE FROM pending_payments WHERE id = ?", paymentID)

	return userID, nil
}
