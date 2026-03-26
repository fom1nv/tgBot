package service

import (
	"beauty-bot/internal/models"
	"beauty-bot/internal/repository/sqlite"
	"log"
)

type FinanceService struct {
	Repo *sqlite.Repo
}

// GetStats возвращает отчет: сколько в кассе и сколько в ожидании
func (f *FinanceService) GetStats() (models.FinanceReport, error) {
	report, err := f.Repo.GetFinances()
	if err != nil {
		log.Printf("Ошибка при расчете финансов: %v", err)
		return models.FinanceReport{}, err
	}
	return report, nil
}

// ResetCash обнуляет "Заработано", фиксируя текущую дату как точку отсчета
func (f *FinanceService) ResetCash() error {
	err := f.Repo.ResetFinances()
	if err != nil {
		log.Printf("Ошибка при сбросе финансов: %v", err)
		return err
	}
	return nil
}
