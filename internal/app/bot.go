package app

import (
	"beauty-bot/internal/repository/sqlite"
	"beauty-bot/internal/service"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// BotApp — основная структура приложения
type BotApp struct {
	Bot     *tgbotapi.BotAPI
	Repo    *sqlite.Repo
	Booking *service.BookingService
	Finance *service.FinanceService
	AdminID int64
	// Фиксированный адрес салона для уведомлений.
	SalonAddress string
}

const (
	PrepayAmount = 500

	ServiceManicure  = "manicure"
	ServicePedicure  = "pedicure"
	ServiceGel       = "gel"
	ServiceExtension = "extension"
)

var serviceBasePrices = map[string]int{
	ServiceManicure:  2000,
	ServicePedicure:  2500,
	ServiceGel:       3000,
	ServiceExtension: 4500,
}

var serviceDisplayNames = map[string]string{
	ServiceManicure:  "Маникюр",
	ServicePedicure:  "Педикюр",
	ServiceGel:       "Гель",
	ServiceExtension: "Наращивание",
}

func (b *BotApp) calcServiceTotalPrice(serviceType string) int {
	base := serviceBasePrices[serviceType]
	if base <= 0 {
		return 0
	}
	return base
}

func calcDiscountedPrice(base int, isVIP bool) int {
	if base <= 0 {
		return 0
	}
	if !isVIP {
		return base
	}
	// 20% скидка => умножаем на 80%.
	return (base * 80) / 100
}

func (b *BotApp) mainMenuReplyKeyboard() tgbotapi.ReplyKeyboardMarkup {
	replyKeyboard := tgbotapi.NewReplyKeyboard(
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("📅 Записаться"),
			tgbotapi.NewKeyboardButton("🖼 Портфолио"),
		),
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("👑 Elite Club"),
			tgbotapi.NewKeyboardButton("📊 Мои записи"),
		),
	)
	replyKeyboard.ResizeKeyboard = true
	return replyKeyboard
}

func (b *BotApp) sendMainMenu(chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "Выберите действие в меню снизу:")
	msg.ReplyMarkup = b.mainMenuReplyKeyboard()
	b.Bot.Send(msg)
}

func (b *BotApp) HandleUpdates() {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	updates := b.Bot.GetUpdatesChan(u)

	for update := range updates {
		if update.Message != nil {
			b.handleMessage(update.Message)
		} else if update.CallbackQuery != nil {
			b.handleCallback(update.CallbackQuery)
		}
	}
}

func (b *BotApp) sendWelcome(chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "✨ Добро пожаловать! Выберите действие в меню снизу:")
	msg.ReplyMarkup = b.mainMenuReplyKeyboard()
	b.Bot.Send(msg)
}
func (b *BotApp) handlePaymentScreenshot(msg *tgbotapi.Message) {
	// Определяем активный pending payment пользователя
	var (
		paymentID     int
		kind          string
		appointmentID sql.NullInt64
		customerName  sql.NullString
	)

	err := b.Repo.DB.QueryRow(`
		SELECT pp.id, pp.kind, pp.appointment_id, a.customer_name
		FROM pending_payments pp
		LEFT JOIN appointments a ON a.id = pp.appointment_id
		WHERE pp.user_id = ?
		  AND pp.expires_at > datetime('now')
		ORDER BY pp.created_at DESC
		LIMIT 1
	`, msg.From.ID).Scan(&paymentID, &kind, &appointmentID, &customerName)
	if err != nil {
		// На случай, если пользователь отправил фото вне ожидаемой оплаты
		b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "📥 Фото получено, но у вас сейчас нет активной заявки на оплату. Попробуйте выбрать время заново."))
		return
	}

	photo := msg.Photo[len(msg.Photo)-1].FileID
	caption := fmt.Sprintf("💰 **Новый скриншот оплаты!**\nПлатеж #%d\nТип: %s\nОт: %s (@%s)",
		paymentID, kind, msg.From.FirstName, msg.From.UserName)

	adminMsg := tgbotapi.NewPhoto(b.AdminID, tgbotapi.FileID(photo))
	adminMsg.Caption = caption
	adminMsg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup()

	switch kind {
	case "booking_prepayment":
		adminMsg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("✅ Подтвердить", fmt.Sprintf("admin_confirm_prepayment_%d", paymentID)),
				tgbotapi.NewInlineKeyboardButtonData("❌ Отклонить", fmt.Sprintf("admin_decline_prepayment_%d", paymentID)),
			),
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("📞 Написать клиенту", fmt.Sprintf("admin_contact_client_%d", paymentID)),
				tgbotapi.NewInlineKeyboardButtonData("🚫 Забанить", fmt.Sprintf("admin_blacklist_user_%d", msg.From.ID)),
			),
		)
	case "subscription":
		adminMsg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("✅ Подтвердить", fmt.Sprintf("admin_confirm_subscription_%d", paymentID)),
				tgbotapi.NewInlineKeyboardButtonData("❌ Отклонить", fmt.Sprintf("admin_decline_subscription_%d", paymentID)),
			),
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("📞 Написать клиенту", fmt.Sprintf("admin_contact_client_%d", paymentID)),
				tgbotapi.NewInlineKeyboardButtonData("🚫 Забанить", fmt.Sprintf("admin_blacklist_user_%d", msg.From.ID)),
			),
		)
	default:
		// Для подписки позже добавим отдельную обработку в следующих todo.
		adminMsg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("Ок", "noop"),
			),
		)
	}
	b.Bot.Send(adminMsg)

	b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "📥 Скриншот получен! Ожидайте подтверждения от мастера."))
}
func (b *BotApp) handleMessage(msg *tgbotapi.Message) {
	// Если пользователь забанен, мы его "глушим".
	if msg.From != nil && msg.From.ID != b.AdminID && b.Repo.IsBlacklisted(msg.From.ID) {
		return
	}

	// Если админ в режиме добавления портфолио — сохраняем фото и не трогаем обработку платежей.
	if msg.From != nil && msg.From.ID == b.AdminID && len(msg.Photo) > 0 && b.isPortfolioAddActive() {
		photo := msg.Photo[len(msg.Photo)-1].FileID
		log.Printf("🖼 Сохранение фото в портфолио: %s", photo)
		_, err := b.Repo.DB.Exec(`INSERT INTO portfolio_items (file_id) VALUES (?)`, photo)
		if err != nil {
			log.Printf("❌ Ошибка сохранения в портфолио: %v", err)
			b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "❌ Ошибка при сохранении фото в портфолио."))
			return
		}
		b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "✅ Фото добавлено в портфолио. Можно отправлять следующие или нажмите «Готово»."))
		return
	}

	// Если админ в режиме рассылки — сохраняем текст/фото и не обрабатываем как команду
	if msg.From != nil && msg.From.ID == b.AdminID && b.isBroadcastActive() {
		text := msg.Text
		if text == "/cancel" {
			_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET broadcast_active = 0 WHERE admin_id = ?`, b.AdminID)
			b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "❌ Рассылка отменена."))
			return
		}

		// Сохраняем текст
		if text != "" {
			_, _ = b.Repo.DB.Exec(`DELETE FROM temp_broadcast WHERE admin_id = ?`, b.AdminID)
			_, _ = b.Repo.DB.Exec(`INSERT INTO temp_broadcast (admin_id, text) VALUES (?, ?)`, b.AdminID, text)
		}

		// Если есть фото — сохраняем file_id
		if len(msg.Photo) > 0 {
			photo := msg.Photo[len(msg.Photo)-1].FileID
			_, _ = b.Repo.DB.Exec(`DELETE FROM temp_broadcast WHERE admin_id = ?`, b.AdminID)
			_, _ = b.Repo.DB.Exec(`INSERT INTO temp_broadcast (admin_id, text, file_id) VALUES (?, ?, ?)`, b.AdminID, text, photo)
		}

		// Показываем кнопку подтверждения
		b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "📝 Сообщение сохранено. Подтвердите рассылку:"))

		msgConfirm := tgbotapi.NewMessage(msg.Chat.ID, "📢 Отправить это сообщение всем подписчикам?")
		msgConfirm.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("✅ Да, разослать", "admin_broadcast_confirm"),
				tgbotapi.NewInlineKeyboardButtonData("❌ Отмена", "admin_broadcast_cancel"),
			),
		)
		b.Bot.Send(msgConfirm)
		return
	}

	// 1. Обработка текста из Reply Keyboard
	if msg.Text != "" {
		switch msg.Text {
		case "📅 Записаться":
			b.showServices(msg.Chat.ID, msg.From.ID)
			return
		case "🖼 Портфолио":
			b.sendPortfolio(msg.Chat.ID)
			return
		case "👑 Elite Club":
			fullName := strings.TrimSpace(strings.TrimSpace(msg.From.FirstName) + " " + strings.TrimSpace(msg.From.LastName))
			b.showEliteClubInfo(msg.Chat.ID, msg.From.ID, msg.From.UserName, fullName)
			return
		case "📊 Мои записи":
			b.showMyBookings(msg.Chat.ID, msg.From.ID)
			return
		}

		// Если пользователь сейчас ожидает отзыв — считаем любой текст отзывом.
		var feedbackReqID int64
		err := b.Repo.DB.QueryRow(`
			SELECT id
			FROM feedback_requests
			WHERE user_id = ? AND is_completed = 0 AND expires_at > datetime('now')
			ORDER BY requested_at DESC
			LIMIT 1
		`, msg.From.ID).Scan(&feedbackReqID)
		if err == nil {
			// Пересылаем отзыв админу и закрываем запрос.
			b.notifyAdminAboutFeedback(msg)
			_, _ = b.Repo.DB.Exec(`UPDATE feedback_requests SET is_completed = 1 WHERE id = ?`, feedbackReqID)
			return
		}
	}

	// 2. Обработка скриншотов оплаты
	if len(msg.Photo) > 0 {
		b.handlePaymentScreenshot(msg)
		return
	}

	// Команды
	if msg.IsCommand() {
		switch msg.Command() {
		case "start":
			b.sendWelcome(msg.Chat.ID)
		case "cabinet":
			b.showMyBookings(msg.Chat.ID, msg.From.ID)
		case "admin":
			if msg.From.ID == b.AdminID {
				b.sendAdminPanel(msg.Chat.ID)
			}
		case "addslot":
			if msg.From.ID != b.AdminID {
				break
			}
			// Ожидаем: "/addslot YYYY-MM-DD HH:MM"
			args := strings.TrimSpace(strings.TrimPrefix(msg.Text, "/addslot"))
			t, err := time.ParseInLocation("2006-01-02 15:04", args, time.Local)
			if err != nil {
				b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "❌ Неверный формат. Используйте: `/addslot YYYY-MM-DD HH:MM`"))
				break
			}
			_, err = b.Repo.DB.Exec(`INSERT OR IGNORE INTO slots (start_time, is_free) VALUES (?, 1)`, t)
			if err != nil {
				b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "❌ Ошибка при добавлении слота."))
				break
			}
			b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "✅ Слот добавлен."))
		}
	}
}

// sendPortfolio отправляет несколько фото работ (можно добавить ссылки или file_id)
func (b *BotApp) sendPortfolio(chatID int64) {
	photos := make([]interface{}, 0, 10)

	rows, err := b.Repo.DB.Query(`
		SELECT file_id
		FROM portfolio_items
		ORDER BY id ASC
		LIMIT 10
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var fileID string
			if err := rows.Scan(&fileID); err != nil {
				continue
			}
			photos = append(photos, tgbotapi.NewInputMediaPhoto(tgbotapi.FileID(fileID)))
		}
	}

	// Fallback: старые hardcoded ссылки, если в БД пока ничего нет.
	if len(photos) == 0 {
		photos = []interface{}{
			tgbotapi.NewInputMediaPhoto(tgbotapi.FileURL("https://vseonogtyah.ru/wp-content/uploads/2021/05/p1020352.jpg")),
			tgbotapi.NewInputMediaPhoto(tgbotapi.FileURL("https://vseonogtyah.ru/wp-content/uploads/2021/05/p1020349.jpg")),
		}
	}

	cfg := tgbotapi.NewMediaGroup(chatID, photos)
	if _, err := b.Bot.SendMediaGroup(cfg); err != nil {
		log.Println("Ошибка отправки портфолио:", err)
	}

	msg := tgbotapi.NewMessage(chatID, "✨ Это лишь малая часть моих работ! Хотите подчеркнуть свою красоту?")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("📅 Записаться", "book_service"),
		),
	)
	b.Bot.Send(msg)
}

// handleCallback обрабатывает нажатия на кнопки
func (b *BotApp) handleCallback(cb *tgbotapi.CallbackQuery) {
	data := cb.Data
	log.Printf("🔔 Callback received: %s", data)

	// Админские действия должны выполняться только админом.
	if strings.HasPrefix(data, "admin_") && cb.From.ID != b.AdminID {
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Нет доступа."))
		b.Bot.Send(tgbotapi.NewCallback(cb.ID, ""))
		return
	}
	// Блокируем действия забаненного пользователя.
	if cb.From.ID != b.AdminID && b.Repo.IsBlacklisted(cb.From.ID) {
		b.Bot.Send(tgbotapi.NewCallback(cb.ID, ""))
		return
	}

	switch {
	case data == "portfolio":
		// Отправляем сообщение с текстом и ссылкой на инсту/канал или просто фотки
		msg := tgbotapi.NewMessage(cb.Message.Chat.ID, "📷 **Мои работы**\n\nВы можете посмотреть портфолио в моем Instagram или прямо здесь в канале.")
		msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonURL("🔗 Открыть Instagram", "https://instagram.com/твой_профиль"),
			),
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("📅 Перейти к записи", "book_service"),
			),
		)
		b.Bot.Send(msg)
	case data == "book_service":
		b.showServices(cb.Message.Chat.ID, cb.From.ID)

	case strings.HasPrefix(data, "select_service_"):
		serviceType := strings.TrimPrefix(data, "select_service_")
		b.showDays(cb.Message.Chat.ID, cb.From.ID, serviceType)

	case strings.HasPrefix(data, "select_date_"):
		rest := strings.TrimPrefix(data, "select_date_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) != 2 {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка выбора даты."))
			break
		}
		serviceType := parts[0]
		dateStr := parts[1]
		b.showTimes(cb.Message.Chat.ID, serviceType, dateStr)

	case strings.HasPrefix(data, "book_slot_"):
		rest := strings.TrimPrefix(data, "book_slot_")
		parts := strings.SplitN(rest, "_", 2)
		if len(parts) != 2 {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка выбора времени."))
			break
		}
		serviceType := parts[0]
		slotID, _ := strconv.Atoi(parts[1])
		b.processBooking(cb, slotID, serviceType)

	case strings.HasPrefix(data, "admin_confirm_prepayment_"):
		paymentID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_confirm_prepayment_"))
		appointmentID, customerID, err := b.Booking.ConfirmBookingPrepayment(paymentID)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка подтверждения: "+err.Error()))
			break
		}

		var (
			startTime    time.Time
			serviceType  sql.NullString
			address      sql.NullString
			totalPrice   int
			prepayAmount int
			customerName string
		)
		err = b.Repo.DB.QueryRow(`
			SELECT a.customer_name, s.start_time, a.service_type, a.address, a.price, a.prepay_amount
			FROM appointments a
			JOIN slots s ON a.slot_id = s.id
			WHERE a.id = ?
		`, appointmentID).Scan(&customerName, &startTime, &serviceType, &address, &totalPrice, &prepayAmount)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(customerID, "💰 Предоплата подтверждена! Ваше место забронировано окончательно."))
			b.Bot.Send(tgbotapi.NewEditMessageText(cb.Message.Chat.ID, cb.Message.MessageID, "✅ Предоплата подтверждена."))
			break
		}

		remaining := totalPrice - prepayAmount
		if remaining < 0 {
			remaining = 0
		}

		serviceKey := ""
		if serviceType.Valid {
			serviceKey = serviceType.String
		}
		serviceName := serviceDisplayNames[serviceKey]
		if serviceName == "" {
			serviceName = serviceKey
		}

		// Уведомление клиенту: дата/время/адрес/услуга/остаток после предоплаты.
		addrText := address.String
		if !address.Valid {
			addrText = b.SalonAddress
		}
		customerText := fmt.Sprintf(
			"✅ Запись подтверждена!\nДата: %s\nВремя: %s\nАдрес: %s\nУслуга: %s\nОсталось после предоплаты: %d₽",
			startTime.Format("02.01.2006"),
			startTime.Format("15:04"),
			addrText,
			serviceName,
			remaining,
		)
		b.Bot.Send(tgbotapi.NewMessage(customerID, customerText))

		// Сообщение администратору.
		adminText := fmt.Sprintf(
			"✅ Успешно подтвердили запись #%d\nКлиент: %s\nДата: %s %s\nУслуга: %s",
			appointmentID,
			customerName,
			startTime.Format("02.01.2006"),
			startTime.Format("15:04"),
			serviceName,
		)
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, adminText))

		b.Bot.Send(tgbotapi.NewEditMessageText(cb.Message.Chat.ID, cb.Message.MessageID, "✅ Запись подтверждена."))

	case strings.HasPrefix(data, "admin_decline_prepayment_"):
		paymentID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_decline_prepayment_"))
		customerID, err := b.Booking.DeclineBookingPrepayment(paymentID)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка отклонения: "+err.Error()))
			break
		}
		b.Bot.Send(tgbotapi.NewMessage(customerID, "⚠️ Предоплата отклонена. Слот освобожден. Выберите новое время в меню."))
		b.Bot.Send(tgbotapi.NewEditMessageText(cb.Message.Chat.ID, cb.Message.MessageID, "❌ Предоплата отклонена и слот освобожден."))

	case strings.HasPrefix(data, "admin_confirm_subscription_"):
		paymentID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_confirm_subscription_"))
		var userID int64
		err := b.Repo.DB.QueryRow(`SELECT user_id FROM pending_payments WHERE id = ?`, paymentID).Scan(&userID)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка: не найден pending payment для подписки."))
			break
		}

		b.confirmSubscription(userID, 21)
		_, _ = b.Repo.DB.Exec(`DELETE FROM pending_payments WHERE id = ?`, paymentID)
		b.Bot.Send(tgbotapi.NewMessage(userID, "👑 Elite Club активирован! Теперь вам доступна запись на 21 день вперед."))
		b.Bot.Send(tgbotapi.NewEditMessageText(cb.Message.Chat.ID, cb.Message.MessageID, "✅ Подписка подтверждена."))

	case strings.HasPrefix(data, "admin_decline_subscription_"):
		paymentID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_decline_subscription_"))
		var userID int64
		err := b.Repo.DB.QueryRow(`SELECT user_id FROM pending_payments WHERE id = ?`, paymentID).Scan(&userID)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка: не найден pending payment для подписки."))
			break
		}
		_, _ = b.Repo.DB.Exec(`DELETE FROM pending_payments WHERE id = ?`, paymentID)
		b.Bot.Send(tgbotapi.NewMessage(userID, "⚠️ Заявка на Elite Club не подтверждена. Попробуйте еще раз."))
		b.Bot.Send(tgbotapi.NewEditMessageText(cb.Message.Chat.ID, cb.Message.MessageID, "❌ Подписка отклонена."))

	case strings.HasPrefix(data, "admin_contact_client_"):
		paymentID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_contact_client_"))
		// Ищем данные клиента
		var customerID int64
		var appID sql.NullInt64
		var customerName sql.NullString
		var username sql.NullString
		err := b.Repo.DB.QueryRow(`
			SELECT pp.user_id, pp.appointment_id, a.customer_name, u.username
			FROM pending_payments pp
			LEFT JOIN appointments a ON a.id = pp.appointment_id
			LEFT JOIN users u ON u.id = pp.user_id
			WHERE pp.id = ?`, paymentID,
		).Scan(&customerID, &appID, &customerName, &username)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Клиент не найден."))
			break
		}

		if username.Valid && username.String != "" {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, fmt.Sprintf("Открой чат с клиентом: https://t.me/%s", username.String)))
		} else {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, fmt.Sprintf("Открой чат с клиентом по id: %d", customerID)))
		}
		if customerName.Valid {
			_ = customerName
		}
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "После контакта продолжайте обработку платежа по кнопкам."))

	case strings.HasPrefix(data, "admin_blacklist_user_"):
		userID, _ := strconv.ParseInt(strings.TrimPrefix(data, "admin_blacklist_user_"), 10, 64)
		_, _ = b.Repo.DB.Exec(`INSERT OR IGNORE INTO blacklist (user_id) VALUES (?)`, userID)
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, fmt.Sprintf("✅ Пользователь %d забанен.", userID)))

	case data == "view_finance":
		b.showFinance(cb.Message.Chat.ID)

	case data == "view_stats":
		b.showStats(cb.Message.Chat.ID)

	case data == "reset_finance":
		b.Finance.ResetCash()
		b.Bot.Send(tgbotapi.NewMessage(b.AdminID, "✅ Касса обнулена."))

	case data == "manage_slots":
		b.manageSlots(cb.Message.Chat.ID)

	case data == "list_free_slots":
		rows, err := b.Repo.DB.Query(`
			SELECT id, start_time FROM slots
			WHERE is_free = 1 AND start_time BETWEEN datetime('now') AND datetime('now', '+30 days')
			ORDER BY start_time ASC
			LIMIT 50
		`)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка при загрузке свободных слотов."))
			break
		}
		defer rows.Close()

		var buttons [][]tgbotapi.InlineKeyboardButton
		var row []tgbotapi.InlineKeyboardButton
		for rows.Next() {
			var id int
			var t time.Time
			if err := rows.Scan(&id, &t); err != nil {
				continue
			}
			row = append(row, tgbotapi.NewInlineKeyboardButtonData(
				fmt.Sprintf("🗑 %s", t.Format("02.01 15:04")),
				fmt.Sprintf("admin_remove_free_slot_%d", id),
			))
			if len(row) == 2 {
				buttons = append(buttons, row)
				row = nil
			}
		}
		if len(row) > 0 {
			buttons = append(buttons, row)
		}

		if len(buttons) == 0 {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Свободных слотов в ближайшие 30 дней нет."))
			break
		}

		msg := tgbotapi.NewMessage(cb.Message.Chat.ID, "Выберите свободный слот для удаления:")
		msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(buttons...)
		b.Bot.Send(msg)

	case strings.HasPrefix(data, "admin_remove_free_slot_"):
		slotID, _ := strconv.Atoi(strings.TrimPrefix(data, "admin_remove_free_slot_"))
		res, err := b.Repo.DB.Exec(`DELETE FROM slots WHERE id = ? AND is_free = 1`, slotID)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка при удалении слота."))
			break
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Слот не удален (возможно, он больше не свободен)."))
		} else {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "✅ Слот удален."))
		}

	case data == "add_slot_help":
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Чтобы добавить слот вручную:\n`/addslot YYYY-MM-DD HH:MM`\nНапример: `/addslot 2026-03-25 10:00`"))

	case data == "blacklist_help":
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Черный список ведется кнопкой при обработке платежных скриншотов.\nЗабаненные пользователи не получают ответы на сообщения/кнопки."))

	case data == "admin_elite_list":
		b.showEliteClubList(cb.Message.Chat.ID)

	case data == "admin_portfolio_add_start":
		log.Printf("🖼 Запуск режима добавления портфолио для admin_id=%d", b.AdminID)
		_, _ = b.Repo.DB.Exec(`INSERT OR IGNORE INTO admin_states (admin_id, portfolio_add_active) VALUES (?, 0)`, b.AdminID)
		_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET portfolio_add_active = 1 WHERE admin_id = ?`, b.AdminID)
		stopKB := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("Готово", "admin_portfolio_add_stop"),
			),
		)
		msg := tgbotapi.NewMessage(cb.Message.Chat.ID, "Отправьте мне фото (портфолио). Я сохраню file_id. Чтобы остановить — нажмите «Готово».")
		msg.ReplyMarkup = stopKB
		b.Bot.Send(msg)

	case data == "admin_portfolio_add_stop":
		_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET portfolio_add_active = 0 WHERE admin_id = ?`, b.AdminID)
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "Режим добавления портфолио отключен."))

	case strings.HasPrefix(data, "cancel_app_"):
		appID, _ := strconv.Atoi(strings.TrimPrefix(data, "cancel_app_"))
		b.cancelAppointment(appID)

	case data == "admin_broadcast_start":
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "📢 **Режим рассылки**\n\nОтправьте мне текст или фото с текстом, которое хотите разослать всем подписчикам.\n\nДля отмены нажмите /cancel"))
		// Включаем режим рассылки
		_, _ = b.Repo.DB.Exec(`INSERT OR IGNORE INTO admin_states (admin_id, broadcast_active) VALUES (?, 0)`, b.AdminID)
		_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET broadcast_active = 1 WHERE admin_id = ?`, b.AdminID)

	case data == "admin_broadcast_confirm":
		// Получаем текст и фото из временного хранилища
		var text, fileID string
		b.Repo.DB.QueryRow(`SELECT text, file_id FROM temp_broadcast WHERE admin_id = ?`, b.AdminID).Scan(&text, &fileID)

		if text == "" && fileID == "" {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Нет данных для рассылки."))
			break
		}

		// Получаем всех пользователей
		rows, err := b.Repo.DB.Query(`SELECT DISTINCT customer_id FROM appointments`)
		if err != nil {
			b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Ошибка при получении списка пользователей."))
			break
		}
		defer rows.Close()

		count := 0
		for rows.Next() {
			var userID int64
			rows.Scan(&userID)
			if userID == b.AdminID {
				continue
			}
			if fileID != "" {
				msg := tgbotapi.NewPhoto(userID, tgbotapi.FileID(fileID))
				msg.Caption = text
				b.Bot.Send(msg)
			} else {
				b.Bot.Send(tgbotapi.NewMessage(userID, text))
			}
			count++
		}

		// Очищаем temp данные
		_, _ = b.Repo.DB.Exec(`DELETE FROM temp_broadcast WHERE admin_id = ?`, b.AdminID)
		_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET broadcast_active = 0 WHERE admin_id = ?`, b.AdminID)

		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, fmt.Sprintf("✅ Рассылка завершена! Отправлено %d пользователям.", count)))

	case data == "admin_broadcast_cancel":
		_, _ = b.Repo.DB.Exec(`DELETE FROM temp_broadcast WHERE admin_id = ?`, b.AdminID)
		_, _ = b.Repo.DB.Exec(`UPDATE admin_states SET broadcast_active = 0 WHERE admin_id = ?`, b.AdminID)
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Рассылка отменена."))
	}

	b.Bot.Send(tgbotapi.NewCallback(cb.ID, ""))
}

func (b *BotApp) processBooking(cb *tgbotapi.CallbackQuery, slotID int, serviceType string) {
	basePrice := serviceBasePrices[serviceType]
	if basePrice <= 0 {
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Неизвестная услуга, попробуйте заново."))
		return
	}
	isVIP := b.Repo.IsVIP(cb.From.ID)
	totalPrice := calcDiscountedPrice(basePrice, isVIP)
	prepayAmount := PrepayAmount

	lockMinutes := service.PrepayLockMinutes
	appointmentID, paymentID, err := b.Booking.ReserveSlotForPrepayment(
		slotID,
		cb.From.ID,
		cb.From.FirstName,
		serviceType,
		b.SalonAddress,
		totalPrice,
		prepayAmount,
		lockMinutes,
	)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, "❌ Слот уже занят."))
		return
	}
	_ = appointmentID
	_ = paymentID

	// Инструкция по оплате
	payText := fmt.Sprintf(
		"💳 Для фиксации места переведите %d₽ на карту [номер] и пришлите скриншот.\n\n⏳ Слот заблокирован на %d минут.",
		prepayAmount, lockMinutes,
	)
	b.Bot.Send(tgbotapi.NewMessage(cb.Message.Chat.ID, payText))
}

// confirmAppointment — логика подтверждения мастером
func (b *BotApp) confirmAppointment(appID int, adminChatID int64, msgID int) {
	// 1. Обновляем статус в БД
	_, err := b.Repo.DB.Exec("UPDATE appointments SET is_confirmed = 1 WHERE id = ?", appID)
	if err != nil {
		return
	}

	// 2. Достаем данные клиента, чтобы его обрадовать
	var customerID int64
	var slotTime string
	err = b.Repo.DB.QueryRow(`
		SELECT a.customer_id, s.start_time 
		FROM appointments a 
		JOIN slots s ON a.slot_id = s.id 
		WHERE a.id = ?`, appID).Scan(&customerID, &slotTime)

	if err == nil {
		// 3. Шлем уведомление клиенту
		text := fmt.Sprintf("✅ **Запись подтверждена!**\nЖдем вас: %s\nПриходите за 5 минут до начала. ❤️", slotTime)
		b.Bot.Send(tgbotapi.NewMessage(customerID, text))
	}

	// 4. Меняем сообщение у админа (убираем кнопку, чтобы не нажать дважды)
	edit := tgbotapi.NewEditMessageText(adminChatID, msgID, "✅ Запись успешно подтверждена и добавлена в финансы.")
	b.Bot.Send(edit)
}

// sendAdminPanel — меню для тебя
func (b *BotApp) sendAdminPanel(chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "🔧 **Панель управления мастером**")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("📊 Статистика", "view_stats"),
			tgbotapi.NewInlineKeyboardButtonData("💰 Финансы", "view_finance"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("📅 Упр. слотами", "manage_slots"),
			tgbotapi.NewInlineKeyboardButtonData("🗑 Удалить свободный слот", "list_free_slots"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("➕ Добавить слот", "add_slot_help"),
			tgbotapi.NewInlineKeyboardButtonData("🚫 Черный список", "blacklist_help"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("👑 Elite Club список", "admin_elite_list"),
			tgbotapi.NewInlineKeyboardButtonData("🖼 Добавить в портфолио", "admin_portfolio_add_start"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("📢 Рассылка", "admin_broadcast_start"),
		),
	)
	b.Bot.Send(msg)
}

// notifyAdminAboutFeedback пересылает отзыв клиента тебе в админку
func (b *BotApp) notifyAdminAboutFeedback(msg *tgbotapi.Message) {
	text := fmt.Sprintf("📝 **Новый отзыв!**\nОт: %s (@%s)\nСообщение: %s",
		msg.From.FirstName, msg.From.UserName, msg.Text)

	adminMsg := tgbotapi.NewMessage(b.AdminID, text)
	b.Bot.Send(adminMsg)

	// Ответ клиенту
	b.Bot.Send(tgbotapi.NewMessage(msg.Chat.ID, "Спасибо за ваш отзыв! ❤️ Он передан мастеру."))
}

// showServices показывает выбор услуги перед выбором даты/времени.
func (b *BotApp) showServices(chatID int64, userID int64) {
	isVIP := b.Repo.IsVIP(userID)

	// Кнопки с выбором услуги (callback_data: select_service_<serviceKey>).
	keyboard := [][]tgbotapi.InlineKeyboardButton{}
	row := []tgbotapi.InlineKeyboardButton{}
	for _, serviceType := range []string{ServiceManicure, ServicePedicure, ServiceGel, ServiceExtension} {
		base := serviceBasePrices[serviceType]
		total := calcDiscountedPrice(base, isVIP)
		labelPrice := fmt.Sprintf("%d₽", total)
		if isVIP {
			labelPrice = fmt.Sprintf("%d₽ (−20%%)", total)
		}

		row = append(row, tgbotapi.NewInlineKeyboardButtonData(
			fmt.Sprintf("%s: %s", serviceDisplayNames[serviceType], labelPrice),
			fmt.Sprintf("select_service_%s", serviceType),
		))
		if len(row) == 2 {
			keyboard = append(keyboard, row)
			row = []tgbotapi.InlineKeyboardButton{}
		}
	}
	if len(row) > 0 {
		keyboard = append(keyboard, row)
	}

	msg := tgbotapi.NewMessage(chatID, "Выберите услугу:")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(keyboard...)
	b.Bot.Send(msg)
}

// showDays показывает доступные даты для записи (с учетом выбранной услуги).
func (b *BotApp) showDays(chatID int64, userID int64, serviceType string) {
	slots, err := b.Booking.GetAvailableDays(userID)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении дат. Попробуйте позже."))
		return
	}

	if len(slots) == 0 {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "🗓 Свободных окошек пока нет. Зайдите позже!"))
		return
	}

	// Группируем слоты по уникальным датам для кнопок
	uniqueDates := make(map[string]bool)
	var buttons []tgbotapi.InlineKeyboardButton

	for _, slot := range slots {
		dateStr := slot.StartTime.Format("02.01 (Mon)")
		if !uniqueDates[dateStr] {
			uniqueDates[dateStr] = true
			// callback_data содержит услугу + дату, чтобы потом показать время.
			cmd := fmt.Sprintf("select_date_%s_%s", serviceType, slot.StartTime.Format("2006-01-02"))
			buttons = append(buttons, tgbotapi.NewInlineKeyboardButtonData(dateStr, cmd))
		}
	}

	// Формируем сетку кнопок (по 2 в ряд)
	var rows [][]tgbotapi.InlineKeyboardButton
	for i := 0; i < len(buttons); i += 2 {
		end := i + 2
		if end > len(buttons) {
			end = len(buttons)
		}
		rows = append(rows, buttons[i:end])
	}

	msg := tgbotapi.NewMessage(chatID, "📅 Выберите удобную дату:")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(rows...)
	b.Bot.Send(msg)
}

// showTimes показывает свободное время на выбранную дату
func (b *BotApp) showTimes(chatID int64, serviceType string, dateStr string) {
	log.Printf("⏰ showTimes: serviceType=%s, dateStr=%s", serviceType, dateStr)

	rows, err := b.Repo.DB.Query(`
		SELECT id, start_time FROM slots 
		WHERE is_free = 1 AND date(start_time) = date(?) 
		ORDER BY start_time ASC`, dateStr)

	if err != nil {
		return
	}
	defer rows.Close()

	var buttons []tgbotapi.InlineKeyboardButton
	for rows.Next() {
		var id int
		var t time.Time
		rows.Scan(&id, &t)

		btnText := t.Format("15:04")
		// При нажатии создаем запись (пока упрощенно)
		callbackData := fmt.Sprintf("book_slot_%s_%d", serviceType, id)
		buttons = append(buttons, tgbotapi.NewInlineKeyboardButtonData(btnText, callbackData))
	}

	// Сетка кнопок: например, по 3 времени в ряд
	var timeRows [][]tgbotapi.InlineKeyboardButton
	for i := 0; i < len(buttons); i += 3 {
		end := i + 3
		if end > len(buttons) {
			end = len(buttons)
		}
		timeRows = append(timeRows, buttons[i:end])
	}

	msg := tgbotapi.NewMessage(chatID, "⏰ Выберите время:")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(timeRows...)
	b.Bot.Send(msg)
}

func (b *BotApp) showMyBookings(chatID int64, userID int64) {
	rows, err := b.Repo.DB.Query(`
		SELECT a.id, a.service_type, a.is_confirmed,
		       s.start_time
		FROM appointments a
		JOIN slots s ON a.slot_id = s.id
		WHERE a.customer_id = ?
		ORDER BY s.start_time ASC
	`, userID)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении ваших записей."))
		return
	}
	defer rows.Close()

	type item struct {
		appID      int
		start      time.Time
		statusText string
	}

	var items []item
	for rows.Next() {
		var appID int
		var serviceType sql.NullString
		var isConfirmed bool
		var start time.Time
		if err := rows.Scan(&appID, &serviceType, &isConfirmed, &start); err != nil {
			continue
		}

		status := "ждет оплаты"
		if isConfirmed {
			status = "подтверждено"
		}

		serviceKey := ""
		if serviceType.Valid {
			serviceKey = serviceType.String
		}
		serviceName := serviceDisplayNames[serviceKey]
		if serviceName == "" {
			serviceName = serviceKey
		}

		items = append(items, item{
			appID:      appID,
			start:      start,
			statusText: fmt.Sprintf("%s (%s)", status, serviceName),
		})
	}

	if len(items) == 0 {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "У вас пока нет записей."))
		return
	}

	var text string
	text = "📊 **Мои записи**\n\n"
	for _, it := range items {
		text += fmt.Sprintf("• %s - %s\n", it.start.Format("02.01 15:04"), it.statusText)
	}

	// Reply keyboard должен оставаться постоянным у клиента.
	msg := tgbotapi.NewMessage(chatID, text)
	// Добавляем reply keyboard, чтобы закрепить UI.
	msg.ReplyMarkup = b.mainMenuReplyKeyboard()
	b.Bot.Send(msg)
}

func (b *BotApp) isPortfolioAddActive() bool {
	var active int
	err := b.Repo.DB.QueryRow(`
		SELECT portfolio_add_active
		FROM admin_states
		WHERE admin_id = ?
	`, b.AdminID).Scan(&active)
	log.Printf("🔍 isPortfolioAddActive: admin_id=%d, active=%d, err=%v", b.AdminID, active, err)
	return err == nil && active == 1
}

func (b *BotApp) isBroadcastActive() bool {
	var active int
	err := b.Repo.DB.QueryRow(`
		SELECT broadcast_active
		FROM admin_states
		WHERE admin_id = ?
	`, b.AdminID).Scan(&active)
	return err == nil && active == 1
}

// showEliteClubList показывает администратору список VIP-клиентов и срок до конца подписки.
func (b *BotApp) showEliteClubList(chatID int64) {
	rows, err := b.Repo.DB.Query(`
		SELECT id, username, full_name, sub_until
		FROM users
		WHERE sub_until IS NOT NULL AND sub_until > datetime('now')
		ORDER BY sub_until ASC
		LIMIT 80
	`)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при получении списка Elite Club."))
		return
	}
	defer rows.Close()

	var text string
	text = "👑 **Elite Club: активные подписки**\n\n"

	found := false
	for rows.Next() {
		var (
			uid      int64
			username sql.NullString
			fullName sql.NullString
			subUntil sql.NullTime
		)
		if err := rows.Scan(&uid, &username, &fullName, &subUntil); err != nil {
			continue
		}
		if !subUntil.Valid {
			continue
		}

		found = true
		display := ""
		if fullName.Valid && strings.TrimSpace(fullName.String) != "" {
			display = fullName.String
		} else if username.Valid && strings.TrimSpace(username.String) != "" {
			display = "@" + username.String
		} else {
			display = fmt.Sprintf("user#%d", uid)
		}

		text += fmt.Sprintf("• %s — до %s\n", display, subUntil.Time.Format("02.01 15:04"))
	}

	if !found {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "👑 Elite Club: активных подписок сейчас нет."))
		return
	}

	b.Bot.Send(tgbotapi.NewMessage(chatID, text))
}

// showEliteClubInfo показывает статус подписки Elite Club и при необходимости создает pending payment
// для активации через отправку скриншота.
func (b *BotApp) showEliteClubInfo(chatID int64, userID int64, username, fullName string) {
	if b.Repo.IsVIP(userID) {
		// Просто показываем, что VIP активен.
		var subUntil sql.NullTime
		_ = b.Repo.DB.QueryRow(`SELECT sub_until FROM users WHERE id = ?`, userID).Scan(&subUntil)
		if subUntil.Valid {
			b.Bot.Send(tgbotapi.NewMessage(chatID, fmt.Sprintf("👑 Elite Club активен до %s.\n\n✅ Преимущества:\n• Запись на 21 день вперед\n• Скидка 20%% на все услуги", subUntil.Time.Format("02.01 15:04"))))
		} else {
			b.Bot.Send(tgbotapi.NewMessage(chatID, "👑 Elite Club активен.\n\n✅ Преимущества:\n• Запись на 21 день вперед\n• Скидка 20% на все услуги"))
		}
		return
	}

	// Upsert пользователя: чтобы позже работали username/full_name в админ-информировании и напоминаниях.
	_, _ = b.Repo.DB.Exec(`
		INSERT INTO users (id, username, full_name, sub_until, is_admin)
		VALUES (?, ?, ?, NULL, 0)
		ON CONFLICT(id) DO UPDATE SET
			username = excluded.username,
			full_name = excluded.full_name
	`, userID, username, fullName)

	// Удаляем старые незавершенные попытки подписки.
	_, _ = b.Repo.DB.Exec(`
		DELETE FROM pending_payments
		WHERE user_id = ? AND kind = 'subscription' AND expires_at > datetime('now')
	`, userID)

	// Создаем pending payment на активацию.
	expiry := time.Now().Add(time.Duration(service.PrepayLockMinutes) * time.Minute)
	_, err := b.Repo.DB.Exec(`
		INSERT INTO pending_payments (user_id, kind, appointment_id, expires_at)
		VALUES (?, 'subscription', NULL, ?)`, userID, expiry)
	if err != nil {
		b.Bot.Send(tgbotapi.NewMessage(chatID, "❌ Ошибка при создании заявки на подписку. Попробуйте позже."))
		return
	}

	b.Bot.Send(tgbotapi.NewMessage(chatID,
		fmt.Sprintf("👑 Elite Club — премиум подписка на 21 день!\n\n✅ Преимущества:\n• Запись на 21 день вперед\n• Скидка 20%% на все услуги\n\n💰 Стоимость: %d₽\n💳 Переведите на карту [номер] и пришлите скриншот.\n⏳ Слот подтверждения: %d минут.", 500, service.PrepayLockMinutes),
	))
}
