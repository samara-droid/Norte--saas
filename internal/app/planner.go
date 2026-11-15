package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type availabilitySlot struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type prioritizedSubject struct {
	Name     string
	Priority int
	Minutes  int
}

func (a *App) generatePlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Week string `json:"week"`
	}
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	start, err := time.Parse("2006-01-02", input.Week)
	if err != nil || weekStart(start).Format("2006-01-02") != input.Week {
		badRequest(w, fmt.Errorf("selecione uma segunda-feira válida para montar a semana"))
		return
	}
	var weeklyHours int
	var rawAvailability string
	if err = a.db.QueryRow(`SELECT weekly_hours, availability FROM profile WHERE id=1`).Scan(&weeklyHours, &rawAvailability); err != nil {
		serverError(w, err)
		return
	}
	target := weeklyHours * 60
	if target <= 0 {
		badRequest(w, fmt.Errorf("defina suas horas disponíveis por semana em Configurações"))
		return
	}
	var availability map[string]availabilitySlot
	if err := json.Unmarshal([]byte(rawAvailability), &availability); err != nil {
		availability = nil
	}
	subjects, err := a.loadPlannerSubjects(input.Week)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(subjects) == 0 {
		badRequest(w, fmt.Errorf("adicione ao menos uma matéria antes de montar a semana"))
		return
	}
	end := start.AddDate(0, 0, 7)
	rows, err := a.db.Query(`SELECT date, start, duration, subject, status FROM plan_blocks WHERE date>=? AND date<?`, input.Week, end.Format("2006-01-02"))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	type existingBlock struct {
		date, start, subject, status string
		duration                     int
	}
	blocks := []existingBlock{}
	plannedMinutes := 0
	for rows.Next() {
		var b existingBlock
		if err := rows.Scan(&b.date, &b.start, &b.duration, &b.subject, &b.status); err != nil {
			serverError(w, err)
			return
		}
		blocks = append(blocks, b)
		if b.status != "cancelled" {
			plannedMinutes += b.duration
			for i := range subjects {
				if subjects[i].Name == b.subject {
					subjects[i].Minutes += b.duration
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		serverError(w, err)
		return
	}
	remaining := target - plannedMinutes
	if remaining <= 0 {
		writeJSON(w, http.StatusOK, map[string]any{"created": 0, "minutes": 0, "message": "Sua agenda já atingiu o tempo semanal definido. Você pode ajustar as horas ou sua agenda nas configurações."})
		return
	}
	type candidate struct {
		date, start, subject string
		duration             int
	}
	candidates := []candidate{}
	for day := 0; day < 7 && remaining > 0; day++ {
		key := fmt.Sprint(day + 1)
		slot, found := availability[key]
		if !found {
			// A sensible first-run fallback: weekday evenings, with weekends free.
			slot = availabilitySlot{Enabled: day < 5, Start: "18:00", End: "21:00"}
		}
		if !slot.Enabled {
			continue
		}
		windowStart, e1 := time.Parse("15:04", slot.Start)
		windowEnd, e2 := time.Parse("15:04", slot.End)
		if e1 != nil || e2 != nil || !windowEnd.After(windowStart) {
			continue
		}
		date := start.AddDate(0, 0, day).Format("2006-01-02")
		cursor := windowStart
		for !cursor.Add(5*time.Minute).After(windowEnd) && remaining >= 5 {
			duration := 50
			if remaining < duration {
				duration = remaining
			}
			if cursor.Add(time.Duration(duration) * time.Minute).After(windowEnd) {
				break
			}
			conflictEnd := time.Time{}
			hasConflict := false
			for _, b := range blocks {
				if b.date != date || b.status == "cancelled" {
					continue
				}
				otherStart, parseErr := time.Parse("15:04", b.start)
				if parseErr != nil {
					continue
				}
				otherEnd := otherStart.Add(time.Duration(b.duration) * time.Minute)
				candidateEnd := cursor.Add(time.Duration(duration) * time.Minute)
				if cursor.Before(otherEnd) && candidateEnd.After(otherStart) && (!hasConflict || otherEnd.After(conflictEnd)) {
					conflictEnd = otherEnd
					hasConflict = true
				}
			}
			if hasConflict {
				cursor = conflictEnd.Add(10 * time.Minute)
				continue
			}
			selected := chooseSubject(subjects)
			if selected < 0 {
				break
			}
			candidates = append(candidates, candidate{date: date, start: cursor.Format("15:04"), subject: subjects[selected].Name, duration: duration})
			blocks = append(blocks, existingBlock{date: date, start: cursor.Format("15:04"), subject: subjects[selected].Name, status: "planned", duration: duration})
			subjects[selected].Minutes += duration
			remaining -= duration
			cursor = cursor.Add(time.Duration(duration+10) * time.Minute)
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		serverError(w, err)
		return
	}
	for _, c := range candidates {
		if _, err := tx.Exec(`INSERT INTO plan_blocks(date,start,duration,subject,content,status) VALUES(?,?,?,?,?, 'planned')`, c.date, c.start, c.duration, c.subject, "Estudo planejado"); err != nil {
			_ = tx.Rollback()
			serverError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	createdMinutes := target - plannedMinutes - remaining
	message := fmt.Sprintf("Adicionei %d blocos possíveis à sua semana. Revise-os e ajuste o que não fizer sentido.", len(candidates))
	if remaining > 0 {
		message = fmt.Sprintf("Encontrei espaço para %d blocos (%s). Ainda faltam %s para alcançar sua meta semanal; você pode ampliar os horários disponíveis ou reduzir a meta.", len(candidates), minutesText(createdMinutes), minutesText(remaining))
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": len(candidates), "minutes": createdMinutes, "message": message})
}

func (a *App) loadPlannerSubjects(week string) ([]prioritizedSubject, error) {
	rows, err := a.db.Query(`SELECT name, priority FROM subjects ORDER BY priority DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []prioritizedSubject{}
	for rows.Next() {
		var subject prioritizedSubject
		if err := rows.Scan(&subject.Name, &subject.Priority); err != nil {
			return nil, err
		}
		result = append(result, subject)
	}
	return result, rows.Err()
}

func chooseSubject(subjects []prioritizedSubject) int {
	if len(subjects) == 0 {
		return -1
	}
	// Allocate toward priority-weighted targets without starving lower-priority subjects.
	totalPriority := 0
	for _, subject := range subjects {
		priority := subject.Priority
		if priority < 1 {
			priority = 1
		}
		totalPriority += priority
	}
	best, greatestDeficit := -1, -1e9
	totalMinutes := 0
	for _, subject := range subjects {
		totalMinutes += subject.Minutes
	}
	for i, subject := range subjects {
		priority := subject.Priority
		if priority < 1 {
			priority = 1
		}
		deficit := float64(totalMinutes+50)*float64(priority)/float64(totalPriority) - float64(subject.Minutes)
		if deficit > greatestDeficit {
			best, greatestDeficit = i, deficit
		}
	}
	return best
}

func minutesText(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	hours := minutes / 60
	rest := minutes % 60
	if rest == 0 {
		return fmt.Sprintf("%d h", hours)
	}
	return fmt.Sprintf("%d h %d min", hours, rest)
}
