package app

import (
	"fmt"
	"sort"
	"time"
)

const (
	twinHistoryWeeks    = 8
	twinMinimumSessions = 6
	twinMinimumWeeks    = 2
)

type Insight struct {
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Evidence string `json:"evidence"`
	Period   string `json:"period"`
	Support  int    `json:"support"`
}

type TwinAnalysis struct {
	Period          string    `json:"period"`
	HistoryWeeks    int       `json:"history_weeks"`
	Sessions        int       `json:"sessions"`
	Blocks          int       `json:"blocks"`
	MinimumSessions int       `json:"minimum_sessions"`
	MinimumWeeks    int       `json:"minimum_weeks"`
	EnoughData      bool      `json:"enough_data"`
	MissingSessions int       `json:"missing_sessions"`
	Insights        []Insight `json:"insights"`
}

func (a *App) twinAnalysis(selectedWeek string) (TwinAnalysis, error) {
	start, err := time.Parse("2006-01-02", selectedWeek)
	if err != nil {
		return TwinAnalysis{}, err
	}
	historyStart := start.AddDate(0, 0, -7*(twinHistoryWeeks-1))
	end := start.AddDate(0, 0, 7)
	period := fmt.Sprintf("%s a %s", historyStart.Format("02/01/2006"), end.AddDate(0, 0, -1).Format("02/01/2006"))
	blocks, err := a.loadBlocksBetween(historyStart.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return TwinAnalysis{}, err
	}
	sessions, err := a.loadSessionsBetween(historyStart.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return TwinAnalysis{}, err
	}
	twin := TwinAnalysis{Period: period, HistoryWeeks: twinHistoryWeeks, Sessions: len(sessions), Blocks: len(blocks), MinimumSessions: twinMinimumSessions, MinimumWeeks: twinMinimumWeeks}
	weeksWithRecords := map[string]bool{}
	for _, s := range sessions {
		if parsed, err := time.Parse("2006-01-02", s.Date); err == nil {
			weeksWithRecords[weekStart(parsed).Format("2006-01-02")] = true
		}
	}
	twin.EnoughData = len(sessions) >= twinMinimumSessions && len(weeksWithRecords) >= twinMinimumWeeks
	if !twin.EnoughData {
		if len(sessions) < twinMinimumSessions {
			twin.MissingSessions = twinMinimumSessions - len(sessions)
		}
		text := fmt.Sprintf("No período de %s, há %d sessões registradas em %d semana(s). O Gêmeo Digital precisa de pelo menos %d sessões em %d semanas para comparar padrões.", period, len(sessions), len(weeksWithRecords), twinMinimumSessions, twinMinimumWeeks)
		if twin.MissingSessions > 0 {
			text += fmt.Sprintf(" Faltam %d sessão(ões) para atingir a amostra mínima.", twin.MissingSessions)
		} else {
			text += " Ainda faltam registros em outra semana para formar uma amostra comparável."
		}
		twin.Insights = append(twin.Insights, Insight{
			Kind: "note", Title: "Amostra ainda pequena", Text: text,
			Evidence: fmt.Sprintf("%d sessões; %d semanas com registros; mínimo de %d sessões em %d semanas.", len(sessions), len(weeksWithRecords), twinMinimumSessions, twinMinimumWeeks),
			Period:   period, Support: len(sessions),
		})
		return twin, nil
	}

	weekdays := []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}
	byDay := map[string]int{}
	for _, s := range sessions {
		if parsed, err := time.Parse("2006-01-02", s.Date); err == nil {
			byDay[parsed.Weekday().String()]++
		}
	}
	bestDay, bestCount := "", 0
	for _, day := range weekdays {
		if byDay[day] > bestCount {
			bestDay, bestCount = day, byDay[day]
		}
	}
	if bestDay != "" && bestCount >= 2 {
		twin.Insights = append(twin.Insights, Insight{
			Kind:     "fact",
			Title:    "Dias com mais registros",
			Text:     fmt.Sprintf("%d de %d sessões registradas no período ocorreram em %s. Isso descreve quando você registrou estudo, não quando aprende melhor.", bestCount, len(sessions), portugueseDay(bestDay)),
			Evidence: fmt.Sprintf("%d de %d sessões em %s; %d semanas com registros.", bestCount, len(sessions), portugueseDay(bestDay), len(weeksWithRecords)),
			Period:   period, Support: bestCount,
		})
	}

	bands := []struct {
		name       string
		begin, end int
	}{{"manhã", 5 * 60, 12 * 60}, {"tarde", 12 * 60, 18 * 60}, {"noite", 18 * 60, 24 * 60}}
	bandCounts := map[string]int{}
	for _, s := range sessions {
		if parsed, err := time.Parse("15:04", s.Start); err == nil {
			minute := parsed.Hour()*60 + parsed.Minute()
			for _, band := range bands {
				if minute >= band.begin && minute < band.end {
					bandCounts[band.name]++
					break
				}
			}
		}
	}
	bestBand, bestBandCount := "", 0
	for _, band := range bands {
		if bandCounts[band.name] > bestBandCount {
			bestBand, bestBandCount = band.name, bandCounts[band.name]
		}
	}
	if bestBand != "" && bestBandCount >= 2 {
		twin.Insights = append(twin.Insights, Insight{
			Kind:     "fact",
			Title:    "Faixa de horário dos registros",
			Text:     fmt.Sprintf("%d de %d sessões registradas começaram no período da %s. Esse é um dado sobre seus registros, não sobre o melhor horário para aprender.", bestBandCount, len(sessions), bestBand),
			Evidence: fmt.Sprintf("%d de %d sessões iniciadas entre %s.", bestBandCount, len(sessions), bandLabel(bestBand)),
			Period:   period, Support: bestBandCount,
		})
	}

	type subjectTotals struct {
		planned, registered int
		plannedWeeks        map[string]bool
		sessions            int
	}
	subjectMap := map[string]*subjectTotals{}
	for _, b := range blocks {
		if b.Status == "cancelled" {
			continue
		}
		item := subjectMap[b.Subject]
		if item == nil {
			item = &subjectTotals{plannedWeeks: map[string]bool{}}
			subjectMap[b.Subject] = item
		}
		item.planned += b.Duration
		if parsed, err := time.Parse("2006-01-02", b.Date); err == nil {
			item.plannedWeeks[weekStart(parsed).Format("2006-01-02")] = true
		}
	}
	for _, s := range sessions {
		item := subjectMap[s.Subject]
		if item == nil {
			item = &subjectTotals{plannedWeeks: map[string]bool{}}
			subjectMap[s.Subject] = item
		}
		item.registered += s.Duration
		item.sessions++
	}
	gapSubject, gapAmount, gapPlanned, gapRegistered, gapWeeks := "", 0, 0, 0, 0
	for name, item := range subjectMap {
		gap := item.planned - item.registered
		if item.planned >= 90 && len(item.plannedWeeks) >= 2 && item.registered < item.planned*7/10 && gap > gapAmount {
			gapSubject, gapAmount = name, gap
			gapPlanned, gapRegistered, gapWeeks = item.planned, item.registered, len(item.plannedWeeks)
		}
	}
	if gapSubject != "" {
		twin.Insights = append(twin.Insights, Insight{
			Kind:     "fact",
			Title:    "Plano e registro de " + gapSubject,
			Text:     fmt.Sprintf("Em %d semanas com plano para %s, foram planejados %s e registrados %s em sessões. A diferença descreve a adesão ao plano, não o aprendizado.", gapWeeks, gapSubject, minutesText(gapPlanned), minutesText(gapRegistered)),
			Evidence: fmt.Sprintf("Planejado: %d min; registrado: %d min; semanas com plano: %d; diferença: %d min.", gapPlanned, gapRegistered, gapWeeks, gapAmount),
			Period:   period, Support: gapWeeks,
		})
	}

	postponed, postponedWeeks := 0, map[string]bool{}
	for _, b := range blocks {
		if b.Status == "postponed" {
			postponed++
			if parsed, err := time.Parse("2006-01-02", b.Date); err == nil {
				postponedWeeks[weekStart(parsed).Format("2006-01-02")] = true
			}
		}
	}
	if postponed >= 3 && len(postponedWeeks) >= 2 {
		twin.Insights = append(twin.Insights, Insight{
			Kind:     "suggestion",
			Title:    "Adiamentos recorrentes",
			Text:     fmt.Sprintf("Há %d blocos adiados em %d semanas do período. Isso mostra remanejamentos na rotina; não é uma falha. Você pode revisar se os horários ainda cabem e descartar o que não faz mais sentido.", postponed, len(postponedWeeks)),
			Evidence: fmt.Sprintf("%d blocos com estado adiado em %d semanas; %d blocos no período.", postponed, len(postponedWeeks), len(blocks)),
			Period:   period, Support: postponed,
		})
	}

	if len(twin.Insights) == 0 {
		twin.Insights = append(twin.Insights, Insight{
			Kind: "fact", Title: "Rotina em andamento",
			Text:     fmt.Sprintf("Há %d sessões registradas em %d semanas, mas nenhum padrão se repetiu o suficiente para virar uma observação. Os indicadores descrevem organização, não domínio do conteúdo.", len(sessions), len(weeksWithRecords)),
			Evidence: fmt.Sprintf("%d sessões e %d blocos no período.", len(sessions), len(blocks)),
			Period:   period, Support: len(sessions),
		})
	}
	return twin, nil
}

func (a *App) loadSessionsBetween(from, to string) ([]Session, error) {
	rows, err := a.db.Query(`SELECT id, COALESCE(block_id,0), date, start, duration, subject, content, activity, focus, difficulty, notes FROM study_sessions WHERE date >= ? AND date < ? ORDER BY date, start`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.BlockID, &s.Date, &s.Start, &s.Duration, &s.Subject, &s.Content, &s.Activity, &s.Focus, &s.Difficulty, &s.Notes); err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

func bandLabel(name string) string {
	switch name {
	case "manhã":
		return "05:00 e 11:59"
	case "tarde":
		return "12:00 e 17:59"
	default:
		return "18:00 e 23:59"
	}
}

type ReportSubject struct {
	Name              string `json:"name"`
	Color             string `json:"color"`
	PlannedMinutes    int    `json:"planned_minutes"`
	RegisteredMinutes int    `json:"registered_minutes"`
	DoneMinutes       int    `json:"done_minutes"`
}

type WeeklyReport struct {
	Week              string          `json:"week"`
	Period            string          `json:"period"`
	SufficientData    bool            `json:"sufficient_data"`
	Sessions          int             `json:"sessions"`
	PlannedMinutes    int             `json:"planned_minutes"`
	RegisteredMinutes int             `json:"registered_minutes"`
	DoneMinutes       int             `json:"done_minutes"`
	LinkedSessions    int             `json:"linked_sessions"`
	UnlinkedSessions  int             `json:"unlinked_sessions"`
	BlockStates       map[string]int  `json:"block_states"`
	BySubject         []ReportSubject `json:"by_subject"`
	Suggestions       []string        `json:"suggestions"`
	Note              string          `json:"note"`
}

func buildWeeklyReport(week string, subjects []Subject, blocks []Block, sessions []Session) (WeeklyReport, error) {
	start, err := time.Parse("2006-01-02", week)
	if err != nil {
		return WeeklyReport{}, err
	}
	report := WeeklyReport{
		Week: week, Period: fmt.Sprintf("%s a %s", start.Format("02/01/2006"), start.AddDate(0, 0, 6).Format("02/01/2006")),
		Sessions: len(sessions), BlockStates: map[string]int{"planned": 0, "done": 0, "postponed": 0, "cancelled": 0},
		BySubject: []ReportSubject{}, Suggestions: []string{},
	}
	colors := map[string]string{}
	for _, subject := range subjects {
		colors[subject.Name] = subject.Color
	}
	subjectMap := map[string]*ReportSubject{}
	getSubject := func(name string) *ReportSubject {
		item := subjectMap[name]
		if item == nil {
			item = &ReportSubject{Name: name, Color: colors[name]}
			if item.Color == "" {
				item.Color = "#7257d8"
			}
			subjectMap[name] = item
		}
		return item
	}
	for _, b := range blocks {
		report.BlockStates[b.Status]++
		if b.Status == "cancelled" {
			continue
		}
		report.PlannedMinutes += b.Duration
		item := getSubject(b.Subject)
		item.PlannedMinutes += b.Duration
		if b.Status == "done" {
			report.DoneMinutes += b.Duration
			item.DoneMinutes += b.Duration
		}
	}
	for _, s := range sessions {
		report.RegisteredMinutes += s.Duration
		item := getSubject(s.Subject)
		item.RegisteredMinutes += s.Duration
		if s.BlockID > 0 {
			report.LinkedSessions++
		} else {
			report.UnlinkedSessions++
		}
	}
	report.SufficientData = len(sessions) > 0
	if !report.SufficientData {
		report.Note = "Ainda não há sessões registradas nesta semana. O resumo mostra apenas o que foi planejado; não há base para uma sugestão sobre a rotina."
	} else if len(sessions) < 3 {
		report.Note = fmt.Sprintf("Há %d sessão(ões) registrada(s) nesta semana. A leitura é possível, mas a amostra é pequena para generalizar padrões.", len(sessions))
	} else {
		report.Note = "Resumo calculado localmente a partir dos blocos e sessões desta semana. Horas registradas descrevem a rotina, não o domínio do conteúdo."
	}

	for _, item := range subjectMap {
		report.BySubject = append(report.BySubject, *item)
	}
	sort.Slice(report.BySubject, func(i, j int) bool {
		left := report.BySubject[i].PlannedMinutes + report.BySubject[i].RegisteredMinutes
		right := report.BySubject[j].PlannedMinutes + report.BySubject[j].RegisteredMinutes
		if left == right {
			return report.BySubject[i].Name < report.BySubject[j].Name
		}
		return left > right
	})

	if report.SufficientData {
		worst, worstGap := ReportSubject{}, 0
		for _, item := range report.BySubject {
			if item.PlannedMinutes >= 60 {
				if gap := item.PlannedMinutes - item.RegisteredMinutes; gap > worstGap {
					worst, worstGap = item, gap
				}
			}
		}
		if worstGap > 0 {
			report.Suggestions = append(report.Suggestions, fmt.Sprintf("Em %s, o plano somou %s e as sessões registradas somaram %s. Se fizer sentido, teste um bloco mais curto ou revise o horário desse bloco.", worst.Name, minutesText(worst.PlannedMinutes), minutesText(worst.RegisteredMinutes)))
		}
		if report.BlockStates["postponed"] >= 2 {
			report.Suggestions = append(report.Suggestions, fmt.Sprintf("Há %d blocos adiados nesta semana. Escolha quais ainda fazem sentido e descarte os demais para manter o plano possível.", report.BlockStates["postponed"]))
		}
		if report.PlannedMinutes == 0 {
			report.Suggestions = append(report.Suggestions, fmt.Sprintf("Não há tempo planejado nesta semana; as %d sessões registradas contam como tempo registrado avulso.", report.Sessions))
		}
		if len(report.Suggestions) > 2 {
			report.Suggestions = report.Suggestions[:2]
		}
		if len(report.Suggestions) == 0 {
			report.Suggestions = append(report.Suggestions, "Não há desvio entre o tempo planejado e o registrado neste recorte. Você pode manter o plano atual e ajustar apenas o que não couber na rotina.")
		}
	}
	return report, nil
}
