package main

import (
	"fmt"
	"log"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Service struct {
	ID          int
	Name        string
	Price       int
	DurationMin int
}

type Slot struct {
	ID        int
	StartTime time.Time
	IsFree    bool
}

type Appointment struct {
	ID           int
	SlotID       int
	CustomerID   int64
	CustomerName string
	Phone        string
	ServiceID    int
}

func main() {

	InitDB()

	token := "8671567619:AAF0UfeaGAsAdC2w1kAFwa6LH8Lbcgbmg-s"

	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Panic("Ошибка авторизации: ", err)
	}

	bot.Debug = true
	log.Printf("Бот запущен! Аккаунт: %s", bot.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		if update.Message == nil {
			continue
		}

		switch update.Message.Text {
		case "/start":
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Добро пожаловать в Beauty-запись! 💅")
			msg.ReplyMarkup = getMainKeyboard()
			bot.Send(msg)

		case "Прайс 💰":

			rows, err := db.Query("SELECT name, price FROM services")
			if err != nil {
				log.Println("Ошибка запроса к БД:", err)
				continue
			}

			response := "Наши услуги:\n\n"
			for rows.Next() {
				var name string
				var price int
				rows.Scan(&name, &price)

				response += fmt.Sprintf("▫️ %s — %d₽\n", name, price)
			}
			rows.Close()

			msg := tgbotapi.NewMessage(update.Message.Chat.ID, response)
			bot.Send(msg)

		case "Записаться 📅":
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Раздел записи в разработке...")
			bot.Send(msg)
		}
	}
}

func getMainKeyboard() tgbotapi.ReplyKeyboardMarkup {
	return tgbotapi.NewReplyKeyboard(
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("Записаться 📅"),
			tgbotapi.NewKeyboardButton("Прайс 💰"),
		),
	)
}
