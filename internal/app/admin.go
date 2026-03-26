package app

import (
	"fmt"
	"sort"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// showFinance выводит статистику доходов
func (b *BotApp) showFinance(chatID int64) {
	stats, err := b.Finance.GetStats()
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении статистики."))
		return
	}

	// Получаем сколько активно подписок Elite Club
	var eliteCount int
	b.Repo.DB.QueryRow(`
		SELECT COUNT(*) FROM users
		WHERE sub_until IS NOT NULL AND sub_until > datetime('now')
	`).Scan(&eliteCount)

	text := fmt.Sprintf("💰 **Умные финансы**\n\n✅ **Заработано:** %d₽\n(записи + Elite Club, с момента последнего обнуления)\n\n⏳ **В ожидании:** %d₽\n(подтвержденные записи в будущем)\n\n👑 **Elite Club:** %d чел. активны",
		stats.Earned, stats.Planned, eliteCount)

	msg := tgbotapi.NewMessage(chatID, text)
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🗑 Обнулить кассу", "reset_finance"),
		),
	)
	b.Bot.Send(msg)
}

// showStats выводит статистику по записям
func (b *BotApp) showStats(chatID int64) {
	// Общее количество записей
	totalCount, err := b.Repo.GetTotalAppointmentsCount()
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении статистики."))
		return
	}

	// Количество активных подписок Elite Club
	var eliteCount int
	b.Repo.DB.QueryRow(`
		SELECT COUNT(*) FROM users
		WHERE sub_until IS NOT NULL AND sub_until > datetime('now')
	`).Scan(&eliteCount)

	// Статистика по дням недели
	byDay, err := b.Repo.GetAppointmentsByDayOfWeek()
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении статистики."))
		return
	}

	// Статистика по услугам
	byService, err := b.Repo.GetAppointmentsByService()
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении статистики."))
		return
	}

	// Формируем текст
	text := "📊 **Статистика**\n\n"
	text += fmt.Sprintf("📈 **Всего записей:** %d\n", totalCount)
	text += fmt.Sprintf("👑 **Elite Club (активно):** %d чел.\n\n", eliteCount)

	// Самый популярный день
	text += "🗓 **По дням недели:**\n"
	if len(byDay) > 0 {
		// Сортируем по убыванию
		type dayStat struct {
			day string
			cnt int
		}
		var days []dayStat
		for d, c := range byDay {
			days = append(days, dayStat{d, c})
		}
		sort.Slice(days, func(i, j int) bool { return days[i].cnt > days[j].cnt })
		for _, ds := range days {
			text += fmt.Sprintf("   • %s: %d\n", ds.day, ds.cnt)
		}
	} else {
		text += "   Пока нет записей\n"
	}

	// Самая популярная услуга
	text += "\n💅 **По услугам:**\n"
	if len(byService) > 0 {
		// Сортируем по убыванию
		type svcStat struct {
			name string
			cnt  int
		}
		var svcs []svcStat
		for n, c := range byService {
			svcs = append(svcs, svcStat{n, c})
		}
		sort.Slice(svcs, func(i, j int) bool { return svcs[i].cnt > svcs[j].cnt })
		for _, ss := range svcs {
			text += fmt.Sprintf("   • %s: %d\n", ss.name, ss.cnt)
		}
	} else {
		text += "   Пока нет записей\n"
	}

	msg := tgbotapi.NewMessage(chatID, text)
	b.Bot.Send(msg)
}

// confirmSubscription активирует Elite Club для пользователя
func (b *BotApp) confirmSubscription(userID int64, days int) {
	expiry := time.Now().AddDate(0, 0, days)
	_, err := b.Repo.DB.Exec("UPDATE users SET sub_until = ? WHERE id = ?", expiry, userID)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(b.AdminID, "❌ Ошибка БД при активации подписки."))
		return
	}

	b.Bot.Send(tgbotapi.NewMessage(userID, "👑 **Elite Club активирован!**\nТеперь вам доступна запись на 21 день вперед. Спасибо, что вы с нами!"))
	b.Bot.Send(tgbotapi.NewMessage(b.AdminID, "✅ Подписка активирована для пользователя."))
}

// manageSlots — вывод активных записей для возможности их отмены
func (b *BotApp) manageSlots(chatID int64) {
	rows, err := b.Repo.DB.Query(`
		SELECT a.id, s.start_time, a.customer_name 
		FROM appointments a 
		JOIN slots s ON a.slot_id = s.id 
		WHERE s.start_time > datetime('now') AND a.is_confirmed = 1`)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении списка записей."))
		return
	}
	defer rows.Close()

	var keyboard [][]tgbotapi.InlineKeyboardButton
	for rows.Next() {
		var id int
		var t time.Time
		var name string
		rows.Scan(&id, &t, &name)

		btnText := fmt.Sprintf("❌ %s - %s", t.Format("02.01 15:04"), name)
		keyboard = append(keyboard, tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(btnText, fmt.Sprintf("cancel_app_%d", id)),
		))
	}

	if len(keyboard) == 0 {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "🗓 Активных записей пока нет."))
		return
	}

	msg := tgbotapi.NewMessage(chatID, "📋 **Активные записи (нажми для отмены):**")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(keyboard...)
	b.Bot.Send(msg)
}

// cancelAppointment возвращает слот в статус "свободен" и удаляет запись
func (b *BotApp) cancelAppointment(appID int) {
	var slotID int
	var customerID int64

	err := b.Repo.DB.QueryRow("SELECT slot_id, customer_id FROM appointments WHERE id = ?", appID).Scan(&slotID, &customerID)
	if err != nil {
		return
	}

	// Удаляем запись и освобождаем слот
	b.Repo.DB.Exec("DELETE FROM appointments WHERE id = ?", appID)
	b.Repo.DB.Exec("UPDATE slots SET is_free = 1 WHERE id = ?", slotID)

	// Уведомляем клиента
	b.Bot.Send(tgbotapi.NewMessage(customerID, "⚠️ Ваша запись была отменена мастером. Для выбора нового времени воспользуйтесь меню."))
	b.Bot.Send(tgbotapi.NewMessage(b.AdminID, "✅ Запись удалена, слот снова свободен."))
}

// confirmPrepayment подтверждает факт оплаты предоплаты клиентом
func (b *BotApp) confirmPrepayment(appID int) {
	_, err := b.Repo.DB.Exec("UPDATE appointments SET is_prepaid = 1 WHERE id = ?", appID)
	if err != nil {
		return
	}

	var customerID int64
	b.Repo.DB.QueryRow("SELECT customer_id FROM appointments WHERE id = ?", appID).Scan(&customerID)

	b.Bot.Send(tgbotapi.NewMessage(customerID, "💰 Предоплата подтверждена! Ваше место забронировано окончательно."))
	b.Bot.Send(tgbotapi.NewMessage(b.AdminID, "✅ Предоплата отмечена в базе."))
}
