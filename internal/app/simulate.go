package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type SimulationDay struct {
	Date    string `json:"date"`
	Blocks  int    `json:"blocks"`
	Minutes int    `json:"minutes"`
}

type Simulation struct {
	Block              Block         `json:"block"`
	FromDate           string        `json:"from_date"`
	FromStart          string        `json:"from_start"`
	ToDate             string        `json:"to_date"`
	ToStart            string        `json:"to_start"`
	Current            SimulationDay `json:"current"`
	Proposed           SimulationDay `json:"proposed"`
	Conflict           *Block        `json:"conflict"`
	WithinAvailability bool          `json:"within_availability"`
	AvailabilityWindow string        `json:"availability_window"`
	Warnings           []string      `json:"warnings"`
	Message            string        `json:"message"`
}

// simulatePlan compara o cenário atual com um cenário proposto. Nada é gravado:
// a aplicação de qualquer mudança continua exigindo uma ação explícita.
func (a *App) simulatePlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		BlockID int64  `json:"block_id"`
		Date    string `json:"date"`
		Start   string `json:"start"`
	}
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	block, err := loadBlock(a.db, input.BlockID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bloco não encontrado"})
		return
	}
	if block.Status == "cancelled" {
		badRequest(w, errors.New("este bloco está cancelado e não ocupa a agenda"))
		return
	}
	if _, err := time.Parse("2006-01-02", input.Date); err != nil {
		badRequest(w, errors.New("data inválida"))
		return
	}
	start := input.Start
	if start == "" {
		start = block.Start
	}
	if _, err := time.Parse("15:04", start); err != nil {
		badRequest(w, errors.New("horário inválido"))
		return
	}
	if err := validateBlock(Block{Date: input.Date, Start: start, Duration: block.Duration, Subject: block.Subject}); err != nil {
		badRequest(w, err)
		return
	}
	result := Simulation{
		Block: block, FromDate: block.Date, FromStart: block.Start,
		ToDate: input.Date, ToStart: start, Warnings: []string{},
	}
	result.Current, err = a.daySummary(input.BlockID, block.Date, true)
	if err != nil {
		serverError(w, err)
		return
	}
	result.Proposed, err = a.daySummary(input.BlockID, input.Date, false)
	if err != nil {
		serverError(w, err)
		return
	}
	// O cenário proposto inclui o bloco no dia de destino, mesmo quando ele já
	// ocupava esse dia em outro horário.
	result.Proposed.Blocks++
	result.Proposed.Minutes += block.Duration
	conflict, err := findConflict(a.db, input.Date, start, block.Duration, block.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	result.Conflict = conflict
	within, window := a.withinAvailability(input.Date, start, block.Duration)
	result.WithinAvailability = within
	result.AvailabilityWindow = window
	if conflict != nil {
		result.Warnings = append(result.Warnings, "O horário proposto se sobrepõe a outro bloco ativo.")
	}
	if !within {
		if window == "" {
			result.Warnings = append(result.Warnings, "O dia de destino não está marcado como disponível no seu perfil.")
		} else {
			result.Warnings = append(result.Warnings, fmt.Sprintf("O bloco ficaria fora da disponibilidade configurada (%s).", window))
		}
	}
	if conflict != nil {
		result.Message = fmt.Sprintf("Cenário com conflito: %s em %s às %s coincide com %s. Nada foi alterado.", block.Subject, formatShortDate(input.Date), start, conflict.Subject)
	} else if !within {
		result.Message = fmt.Sprintf("Cenário possível, mas fora da disponibilidade: %s em %s às %s. Nada foi alterado.", block.Subject, formatShortDate(input.Date), start)
	} else {
		result.Message = fmt.Sprintf("Cenário possível: %s em %s às %s. O dia passaria de %d para %d blocos. Nada foi alterado.", block.Subject, formatShortDate(input.Date), start, result.Current.Blocks, result.Proposed.Blocks)
	}
	writeJSON(w, http.StatusOK, result)
}

// daySummary conta blocos e minutos de um dia. includeBlock controla se o bloco
// simulado entra na contagem do dia de origem.
func (a *App) daySummary(blockID int64, date string, includeBlock bool) (SimulationDay, error) {
	rows, err := a.db.Query(`SELECT id, duration FROM plan_blocks WHERE date=? AND status<>'cancelled'`, date)
	if err != nil {
		return SimulationDay{}, err
	}
	defer rows.Close()
	summary := SimulationDay{Date: date}
	for rows.Next() {
		var id int64
		var duration int
		if err := rows.Scan(&id, &duration); err != nil {
			return SimulationDay{}, err
		}
		if !includeBlock && id == blockID {
			continue
		}
		summary.Blocks++
		summary.Minutes += duration
	}
	return summary, rows.Err()
}

func (a *App) withinAvailability(date, start string, duration int) (bool, string) {
	target, err := time.Parse("2006-01-02", date)
	if err != nil {
		return false, ""
	}
	var raw string
	if err := a.db.QueryRow(`SELECT availability FROM profile WHERE id=1`).Scan(&raw); err != nil {
		return false, ""
	}
	var availability map[string]availabilitySlot
	if err := json.Unmarshal([]byte(raw), &availability); err != nil {
		availability = nil
	}
	index := (int(target.Weekday()) + 6) % 7
	key := fmt.Sprint(index + 1)
	slot, found := availability[key]
	if !found {
		slot = availabilitySlot{Enabled: index < 5, Start: "18:00", End: "21:00"}
	}
	if !slot.Enabled {
		return false, ""
	}
	windowStart, err1 := time.Parse("15:04", slot.Start)
	windowEnd, err2 := time.Parse("15:04", slot.End)
	startAt, err3 := time.Parse("15:04", start)
	if err1 != nil || err2 != nil || err3 != nil || !windowEnd.After(windowStart) {
		return false, ""
	}
	begin := startAt.Hour()*60 + startAt.Minute()
	windowBegin := windowStart.Hour()*60 + windowStart.Minute()
	windowFinish := windowEnd.Hour()*60 + windowEnd.Minute()
	window := fmt.Sprintf("%s às %s", slot.Start, slot.End)
	return begin >= windowBegin && begin+duration <= windowFinish, window
}
