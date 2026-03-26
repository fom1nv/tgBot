package models

import "time"

// User описывает клиента или админа
type User struct {
	ID       int64
	Username string
	FullName string
	SubUntil *time.Time // Дата окончания Elite Club (может быть nil)
	IsAdmin  bool
}

// Slot описывает временной слот для записи
type Slot struct {
	ID        int
	StartTime time.Time
	IsFree    bool
}

// Appointment описывает саму запись
type Appointment struct {
	ID           int
	SlotID       int
	CustomerID   int64
	CustomerName string
	Price        int
	IsConfirmed  bool
	IsPrepaid    bool
	FeedbackSent bool
}

// FinanceReport для выдачи статистики
type FinanceReport struct {
	Earned  int // Уже заработано (подтвержденные сеансы в прошлом)
	Planned int // Будет заработано (подтвержденные сеансы в будущем)
}

// StatisticsReport для выдачи статистики по записям
type StatisticsReport struct {
	MostPopularDay          time.Time // День с наибольшим количеством записей
	MostPopularDayCount     int       // Количество записей в этот день
	MostPopularServicePrice int       // Цена услуги с наибольшим количеством записей
	MostPopularServiceCount int       // Количество записей для этой услуги
}
