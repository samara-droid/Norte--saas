package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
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

type PlanProposal struct {
	Kind      string `json:"kind"`
	BlockID   int64  `json:"block_id,omitempty"`
	Date      string `json:"date"`
	Start     string `json:"start"`
	Duration  int    `json:"duration"`
	Subject   string `json:"subject"`
	Content   string `json:"content"`
	Reason    string `json:"reason"`
	FromDate  string `json:"from_date,omitempty"`
	FromStart string `json:"from_start,omitempty"`
}

type PlanPreview struct {
	Week             string         `json:"week"`
	Period           string         `json:"period"`
	TargetMinutes    int            `json:"target_minutes"`
	ExistingMinutes  int            `json:"existing_minutes"`
	ProposedMinutes  int            `json:"proposed_minutes"`
	RemainingMinutes int            `json:"remaining_minutes"`
	ShortfallMinutes int            `json:"shortfall_minutes"`
	Proposals        []PlanProposal `json:"proposals"`
	Warnings         []string       `json:"warnings"`
	Message          string         `json:"message"`
}

type interval struct {
	date       string
	begin, end int
	subject    string
	blockID    int64
}

type plannerContext struct {
	week         time.Time
	weekKey      string
	period       string
	target       int
	availability map[string]availabilitySlot
	subjects     []prioritizedSubject
	blocks       []Block
}

func (a *App) previewPlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Week string `json:"week"`
	}
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	ctx, err := a.loadPlannerContext(input.Week)
	if err != nil {
		badRequest(w, err)
		return
	}
	preview := buildPlanPreview(ctx)
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) loadPlannerContext(week string) (*plannerContext, error) {
	start, err := time.Parse("2006-01-02", week)
	if err != nil || weekStart(start).Format("2006-01-02") != week {
		return nil, errors.New("selecione uma segunda-feira válida para montar a semana")
	}
	var weeklyHours int
	var rawAvailability string
	if err := a.db.QueryRow(`SELECT weekly_hours, availability FROM profile WHERE id=1`).Scan(&weeklyHours, &rawAvailability); err != nil {
		return nil, err
	}
	if weeklyHours*60 <= 0 {
		return nil, errors.New("defina suas horas disponíveis por semana em Configurações")
	}
	subjects, err := a.loadPlannerSubjects()
	if err != nil {
		return nil, err
	}
	if len(subjects) == 0 {
		return nil, errors.New("adicione ao menos uma matéria antes de montar a semana")
	}
	var availability map[string]availabilitySlot
	if err := json.Unmarshal([]byte(rawAvailability), &availability); err != nil {
		availability = nil
	}
	end := start.AddDate(0, 0, 7)
	blocks, err := a.loadBlocksBetween(week, end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	return &plannerContext{
		week:         start,
		weekKey:      week,
		period:       fmt.Sprintf("%s a %s", start.Format("02/01/2006"), end.AddDate(0, 0, -1).Format("02/01/2006")),
		target:       weeklyHours * 60,
		availability: availability,
		subjects:     subjects,
		blocks:       blocks,
	}, nil
}

func (a *App) loadPlannerSubjects() ([]prioritizedSubject, error) {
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

func (a *App) loadBlocksBetween(from, to string) ([]Block, error) {
	rows, err := a.db.Query(`SELECT id, date, start, duration, subject, content, status FROM plan_blocks WHERE date >= ? AND date < ? ORDER BY date, start`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocks := []Block{}
	for rows.Next() {
		var b Block
		if err := rows.Scan(&b.ID, &b.Date, &b.Start, &b.Duration, &b.Subject, &b.Content, &b.Status); err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}
	return blocks, rows.Err()
}

func buildPlanPreview(ctx *plannerContext) PlanPreview {
	preview := PlanPreview{Week: ctx.weekKey, Period: ctx.period, TargetMinutes: ctx.target, Proposals: []PlanProposal{}, Warnings: []string{}}
	occupied := []interval{}
	existingMinutes := 0
	for _, b := range ctx.blocks {
		if b.Status == "cancelled" {
			continue
		}
		existingMinutes += b.Duration
		for i := range ctx.subjects {
			if ctx.subjects[i].Name == b.Subject {
				ctx.subjects[i].Minutes += b.Duration
			}
		}
		if begin, end, ok := intervalOf(b.Start, b.Duration); ok {
			occupied = append(occupied, interval{date: b.Date, begin: begin, end: end, subject: b.Subject, blockID: b.ID})
		}
	}
	preview.ExistingMinutes = existingMinutes

	// Primeiro, cada bloco adiado recebe uma sugestão individual em um horário
	// livre. O bloco antigo deixa de ocupar a agenda, mas não é alterado antes da
	// confirmação explícita do usuário.
	postponed := []Block{}
	for _, b := range ctx.blocks {
		if b.Status == "postponed" {
			postponed = append(postponed, b)
		}
	}
	sort.Slice(postponed, func(i, j int) bool {
		if postponed[i].Date == postponed[j].Date {
			return postponed[i].Start < postponed[j].Start
		}
		return postponed[i].Date < postponed[j].Date
	})
	for _, block := range postponed {
		// O horário original continua reservado: outra sugestão não deve ocupá-lo,
		// e o próprio bloco não deve ser "remarcado" para o mesmo lugar.
		slot, ok := findFreeSlot(ctx.week, ctx.availability, occupied, block.Duration, block.Date, block.Start)
		if !ok {
			preview.Warnings = append(preview.Warnings, fmt.Sprintf("Não encontrei um horário livre para remarcar %s (%s, %s). O bloco continua adiado até você ajustar sua disponibilidade.", block.Subject, formatShortDate(block.Date), block.Start))
			continue
		}
		occupied = append(occupied, interval{date: slot.date, begin: slot.begin, end: slot.begin + block.Duration, subject: block.Subject})
		preview.Proposals = append(preview.Proposals, PlanProposal{
			Kind: "move", BlockID: block.ID, Date: slot.date, Start: slot.start, Duration: block.Duration,
			Subject: block.Subject, Content: block.Content,
			Reason:   fmt.Sprintf("Bloco adiado em %s às %s; sugestão individual em um horário livre da sua disponibilidade.", formatShortDate(block.Date), block.Start),
			FromDate: block.Date, FromStart: block.Start,
		})
	}

	remaining := ctx.target - existingMinutes
	if remaining < 0 {
		remaining = 0
	}
	proposed := 0
	if remaining > 0 {
		for remaining >= 5 {
			duration := 50
			if remaining < duration {
				duration = remaining
			}
			slot, ok := findFreeSlot(ctx.week, ctx.availability, occupied, duration, "", "")
			if !ok {
				break
			}
			selected := chooseSubject(ctx.subjects)
			if selected < 0 {
				break
			}
			subject := ctx.subjects[selected]
			preview.Proposals = append(preview.Proposals, PlanProposal{
				Kind: "create", Date: slot.date, Start: slot.start, Duration: duration,
				Subject: subject.Name, Content: "Estudo planejado",
				Reason: fmt.Sprintf("Horário livre na sua disponibilidade; %s está com maior déficit em relação à prioridade.", subject.Name),
			})
			occupied = append(occupied, interval{date: slot.date, begin: slot.begin, end: slot.begin + duration, subject: subject.Name})
			ctx.subjects[selected].Minutes += duration
			proposed += duration
			remaining -= duration
		}
	}
	preview.ProposedMinutes = proposed
	preview.RemainingMinutes = remaining
	if remaining > 0 {
		preview.ShortfallMinutes = remaining
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("Ainda faltam %s para alcançar sua meta semanal. Você pode ampliar os horários disponíveis ou reduzir a meta.", minutesText(remaining)))
	}
	created := 0
	for _, p := range preview.Proposals {
		if p.Kind == "create" {
			created++
		}
	}
	if len(preview.Proposals) == 0 {
		preview.Message = "Nada novo foi sugerido para esta semana. Sua agenda já cobre a meta ou não há horários livres na disponibilidade atual. Nenhum dado foi alterado."
	} else {
		preview.Message = fmt.Sprintf("Prévia com %d novo(s) bloco(s) e %d sugestão(ões) de remarcação. Revise, edite ou descarte antes de salvar.", created, len(preview.Proposals)-created)
	}
	return preview
}

func (a *App) applyPlan(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Week      string         `json:"week"`
		Proposals []PlanProposal `json:"proposals"`
	}
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	if parsed, err := time.Parse("2006-01-02", input.Week); err != nil || weekStart(parsed).Format("2006-01-02") != input.Week {
		badRequest(w, errors.New("selecione uma segunda-feira válida para aplicar a prévia"))
		return
	}
	if len(input.Proposals) > 200 {
		badRequest(w, errors.New("a prévia tem propostas demais; tente novamente"))
		return
	}
	tx, err := a.db.Begin()
	if err != nil {
		serverError(w, err)
		return
	}
	created, moved := 0, 0
	for _, proposal := range input.Proposals {
		switch proposal.Kind {
		case "create":
			block := Block{Date: proposal.Date, Start: proposal.Start, Duration: proposal.Duration, Subject: proposal.Subject, Content: proposal.Content, Status: "planned"}
			if err := validateBlock(block); err != nil {
				_ = tx.Rollback()
				badRequest(w, err)
				return
			}
			conflict, err := findConflict(tx, block.Date, block.Start, block.Duration, 0)
			if err != nil {
				_ = tx.Rollback()
				serverError(w, err)
				return
			}
			if conflict != nil {
				_ = tx.Rollback()
				badRequest(w, fmt.Errorf("não foi possível criar %s: %s", block.Subject, conflictText(conflict)))
				return
			}
			if _, err := tx.Exec(`INSERT INTO plan_blocks(date,start,duration,subject,content,status) VALUES(?,?,?,?,?,'planned')`, block.Date, block.Start, block.Duration, block.Subject, block.Content); err != nil {
				_ = tx.Rollback()
				serverError(w, err)
				return
			}
			created++
		case "move":
			block, err := loadBlock(tx, proposal.BlockID)
			if err != nil {
				_ = tx.Rollback()
				if err == sql.ErrNoRows {
					badRequest(w, errors.New("um dos blocos da prévia não existe mais; gere outra prévia"))
				} else {
					serverError(w, err)
				}
				return
			}
			if block.Status != "postponed" {
				_ = tx.Rollback()
				badRequest(w, fmt.Errorf("%s não está mais adiado; gere outra prévia antes de salvar", block.Subject))
				return
			}
			updated := Block{Date: proposal.Date, Start: proposal.Start, Duration: proposal.Duration, Subject: proposal.Subject, Content: proposal.Content, Status: "planned"}
			if err := validateBlock(updated); err != nil {
				_ = tx.Rollback()
				badRequest(w, err)
				return
			}
			conflict, err := findConflict(tx, updated.Date, updated.Start, updated.Duration, block.ID)
			if err != nil {
				_ = tx.Rollback()
				serverError(w, err)
				return
			}
			if conflict != nil {
				_ = tx.Rollback()
				badRequest(w, fmt.Errorf("não foi possível remarcar %s: %s", block.Subject, conflictText(conflict)))
				return
			}
			if _, err := tx.Exec(`UPDATE plan_blocks SET date=?,start=?,duration=?,subject=?,content=?,status='planned' WHERE id=?`, updated.Date, updated.Start, updated.Duration, updated.Subject, updated.Content, block.ID); err != nil {
				_ = tx.Rollback()
				serverError(w, err)
				return
			}
			moved++
		default:
			_ = tx.Rollback()
			badRequest(w, errors.New("proposta inválida na prévia"))
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"applied": created + moved, "created": created, "moved": moved,
		"message": fmt.Sprintf("Prévia aplicada: %d bloco(s) criado(s) e %d remarcado(s).", created, moved),
	})
}

func loadBlock(q blockQuerier, id int64) (Block, error) {
	var b Block
	err := q.QueryRow(`SELECT id, date, start, duration, subject, content, status FROM plan_blocks WHERE id=?`, id).
		Scan(&b.ID, &b.Date, &b.Start, &b.Duration, &b.Subject, &b.Content, &b.Status)
	return b, err
}

func intervalOf(start string, duration int) (int, int, bool) {
	parsed, err := time.Parse("15:04", start)
	if err != nil {
		return 0, 0, false
	}
	begin := parsed.Hour()*60 + parsed.Minute()
	return begin, begin + duration, true
}

type freeSlot struct {
	date, start string
	begin       int
}

// findFreeSlot percorre a disponibilidade da segunda à domingo e devolve o
// primeiro espaço livre. skipDate/skipStart evitam sugerir o mesmo horário que
// o bloco adiado já ocupava.
func findFreeSlot(week time.Time, availability map[string]availabilitySlot, occupied []interval, duration int, skipDate, skipStart string) (freeSlot, bool) {
	if duration < 5 {
		return freeSlot{}, false
	}
	for day := 0; day < 7; day++ {
		key := fmt.Sprint(day + 1)
		slot, found := availability[key]
		if !found {
			// Primeira execução: noites de dias úteis como sugestão conservadora.
			slot = availabilitySlot{Enabled: day < 5, Start: "18:00", End: "21:00"}
		}
		if !slot.Enabled {
			continue
		}
		windowStart, err1 := time.Parse("15:04", slot.Start)
		windowEnd, err2 := time.Parse("15:04", slot.End)
		if err1 != nil || err2 != nil || !windowEnd.After(windowStart) {
			continue
		}
		date := week.AddDate(0, 0, day).Format("2006-01-02")
		begin := windowStart.Hour()*60 + windowStart.Minute()
		end := windowEnd.Hour()*60 + windowEnd.Minute()
		for cursor := begin; cursor+duration <= end; cursor += 5 {
			if date == skipDate && skipStart != "" {
				// Não basta comparar o início: qualquer sobreposição com o
				// horário original também deve ser evitada.
				if original, err := time.Parse("15:04", skipStart); err == nil {
					originalBegin := original.Hour()*60 + original.Minute()
					if cursor < originalBegin+duration && cursor+duration > originalBegin {
						continue
					}
				}
			}
			if overlapsAny(date, cursor, cursor+duration, occupied) {
				continue
			}
			return freeSlot{date: date, start: fmt.Sprintf("%02d:%02d", cursor/60, cursor%60), begin: cursor}, true
		}
	}
	return freeSlot{}, false
}

func overlapsAny(date string, begin, end int, occupied []interval) bool {
	for _, item := range occupied {
		if item.date == date && begin < item.end && end > item.begin {
			return true
		}
	}
	return false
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

func formatShortDate(value string) string {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return value
	}
	return parsed.Format("02/01/2006")
}
