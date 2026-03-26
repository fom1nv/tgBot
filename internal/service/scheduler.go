package service

import (
	"beauty-bot/internal/repository/sqlite"
	"fmt"
	"log"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Scheduler struct {
	Repo    *sqlite.Repo
	Bot     *tgbotapi.BotAPI
	AdminID int64
}

// Start запускает все фоновые циклы
func (s *Scheduler) Start() {
	go s.reminderLoop()
	go s.feedbackLoop()
	go s.subscriptionAlertLoop()
	log.Println("Фоновые задачи (отзывы и подписки) запущены")
}

// feedbackLoop проверяет записи, завершенные 3 часа назад
func (s *Scheduler) feedbackLoop() {
	ticker := time.NewTicker(30 * time.Minute)
	for range ticker.C {
		// Ищем подтвержденные записи, которые закончились более 3 часов назад
		// и по которым еще не отправлен запрос отзыва
		rows, err := s.Repo.DB.Query(`
			SELECT a.id, a.customer_id, a.customer_name 
			FROM appointments a 
			JOIN slots s ON a.slot_id = s.id 
			WHERE s.start_time < datetime('now', '-3 hours') 
			AND a.is_confirmed = 1 
			AND a.feedback_sent = 0`)

		if err != nil {
			log.Println("Ошибка при поиске записей для отзывов:", err)
			continue
		}

		for rows.Next() {
			var appID int
			var userID int64
			var name string
			rows.Scan(&appID, &userID, &name)

			msg := tgbotapi.NewMessage(userID, fmt.Sprintf("🌸 %s, как вам процедура? Пожалуйста, оставьте ваш отзыв или оценку в ответном сообщении!", name))
			s.Bot.Send(msg)

			// Отмечаем, что запрос отправлен
			s.Repo.DB.Exec("UPDATE appointments SET feedback_sent = 1 WHERE id = ?", appID)
		}
		rows.Close()
	}
}

// subscriptionAlertLoop уведомляет за 2 дня до конца подписки
func (s *Scheduler) subscriptionAlertLoop() {
	ticker := time.NewTicker(2 * time.Hour)
	for range ticker.C {
		// Ищем тех, у кого подписка истекает ровно через 48-50 часов
		rows, err := s.Repo.DB.Query(`
			SELECT id, username FROM users 
			WHERE sub_until BETWEEN datetime('now', '+47 hours') AND datetime('now', '+49 hours')`)

		if err != nil {
			log.Println("Ошибка при проверке подписок:", err)
			continue
		}

		for rows.Next() {
			var uid int64
			var username string
			rows.Scan(&uid, &username)

			msg := tgbotapi.NewMessage(uid, "👑 Твоя подписка Elite Club истекает через 2 дня! Не забудь продлить, чтобы сохранить доступ к раннему бронированию (на 21 день).")
			s.Bot.Send(msg)
		}
		rows.Close()
	}
}

// reminderLoop отправляет уведомление за 24 часа до начала сеанса
func (s *Scheduler) reminderLoop() {
	ticker := time.NewTicker(1 * time.Hour)
	for range ticker.C {
		// Ищем записи, которые начнутся через 23-25 часов
		rows, err := s.Repo.DB.Query(`
			SELECT a.customer_id, s.start_time 
			FROM appointments a 
			JOIN slots s ON a.slot_id = s.id 
			WHERE s.start_time BETWEEN datetime('now', '+23 hours') AND datetime('now', '+25 hours')
			AND a.is_confirmed = 1`)

		if err != nil {
			continue
		}

		for rows.Next() {
			var uid int64
			var startTime time.Time
			rows.Scan(&uid, &startTime)

			msg := tgbotapi.NewMessage(uid, fmt.Sprintf("⏰ Напоминаем: завтра в %s у вас запись! Ждем вас. ❤️", startTime.Format("15:04")))
			s.Bot.Send(msg)
		}
		rows.Close()
	}
}
