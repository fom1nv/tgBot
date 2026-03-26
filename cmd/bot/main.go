package main

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"beauty-bot/internal/app"
	"beauty-bot/internal/repository/sqlite"
	"beauty-bot/internal/service"

	_ "github.com/glebarez/go-sqlite"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
)

// setupLogging настраивает логирование в файл с ротацией
func setupLogging() {
	// Создаём папку для логов
	os.MkdirAll("./logs", 0755)

	// Открываем файл логов
	logFile, err := os.OpenFile(
		"./logs/bot.log",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0666,
	)
	if err != nil {
		log.Println("⚠️ Не удалось создать файл логов:", err)
		// Продолжаем без файла
		return
	}

	// Устанавливаем вывод в файл + в консоль
	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)

	// Запускаем ротацию в фоновом режиме
	go rotateLogs(logFile)
}

// rotateLogs ротирует логи каждый день
func rotateLogs(currentFile *os.File) {
	for {
		// Ждём до полуночи
		now := time.Now()
		nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.Local)
		duration := nextMidnight.Sub(now)

		log.Printf("⏰ Ротация логов через %v часов", duration.Hours())
		time.Sleep(duration)

		// Переименовываем старый файл с датой
		oldFilename := fmt.Sprintf("./logs/bot_%s.log", time.Now().AddDate(0, 0, -1).Format("2006-01-02"))
		currentFile.Close()
		os.Rename("./logs/bot.log", oldFilename)

		// Сжимаем старый файл (переименовываем в .gz)
		go func() {
			// Удаляем логи старше 7 дней
			files, _ := filepath.Glob("./logs/bot_*.log")
			for _, f := range files {
				info, _ := os.Stat(f)
				if time.Since(info.ModTime()) > 7*24*time.Hour {
					os.Remove(f)
					log.Printf("🗑 Удалён старый лог: %s", f)
				}
			}
		}()

		// Открываем новый файл
		newFile, err := os.OpenFile("./logs/bot.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
		if err != nil {
			log.Println("⚠️ Не удалось создать новый файл логов:", err)
			return
		}
		multiWriter := io.MultiWriter(os.Stdout, newFile)
		log.SetOutput(multiWriter)
		currentFile = newFile

		log.Println("✅ Ротация логов выполнена")
	}
}

func main() {
	// Настраиваем логирование
	setupLogging()

	log.Println("🚀 Запуск бота...")

	// 1. Пытаемся загрузить .env (не паникуем, если не нашли сразу)
	_ = godotenv.Load("env.env")
	_ = godotenv.Load("../../env.env")

	token := os.Getenv("TELEGRAM_APITOKEN")
	if token == "" {
		dir, _ := os.Getwd()
		log.Fatalf("❌ Токен не найден! Ищу env.env в: %s", dir)
	}

	adminIDStr := os.Getenv("ADMIN_ID")
	adminID, _ := strconv.ParseInt(adminIDStr, 10, 64)
	salonAddress := os.Getenv("SALON_ADDRESS")
	if salonAddress == "" {
		salonAddress = "Адрес салона: уточните у мастера"
	}

	// 2. Подключаем БД
	db, err := sql.Open("sqlite", "./bot.db")
	if err != nil {
		log.Fatal("Ошибка БД:", err)
	}

	repo := &sqlite.Repo{DB: db}
	if err := repo.Init(); err != nil {
		log.Fatal("Ошибка инициализации таблиц:", err)
	}

	// 3. Инициализируем бота
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatal("Ошибка Bot API:", err)
	}

	// 4. Инициализируем сервисы
	booking := &service.BookingService{Repo: repo}
	finance := &service.FinanceService{Repo: repo}

	scheduler := &service.Scheduler{
		Repo:    repo,
		Bot:     bot,
		AdminID: adminID,
	}

	// 5. Запускаем фоновые задачи и генерацию слотов
	scheduler.Start()

	// Генерируем слоты на 21 день вперед СИНХРОННО (сразу при запуске)
	if err := booking.AutoGenerateSlots(); err != nil {
		log.Println("Ошибка автогенерации слотов:", err)
	} else {
		log.Println("✅ Слоты на 21 день созданы")
	}

	// Запускаем ежедневный генератор слотов (24/7)
	booking.StartSlotGenerator()

	// 6. Запускаем приложение
	beautyBot := &app.BotApp{
		Bot:          bot,
		Repo:         repo,
		Booking:      booking,
		Finance:      finance,
		AdminID:      adminID,
		SalonAddress: salonAddress,
	}

	log.Printf("✅ Бот запущен! Имя: %s", bot.Self.UserName)
	beautyBot.HandleUpdates()
}
