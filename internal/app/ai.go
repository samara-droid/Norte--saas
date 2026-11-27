package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

func (a *App) chat(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Message string `json:"message"`
		Week    string `json:"week"`
	}
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	input.Message = strings.TrimSpace(input.Message)
	if input.Message == "" || len(input.Message) > 3000 {
		badRequest(w, errors.New("escreva uma pergunta de até 3.000 caracteres"))
		return
	}
	input.Week = strings.TrimSpace(input.Week)
	if input.Week == "" {
		input.Week = weekStart(time.Now()).Format("2006-01-02")
	}
	parsedWeek, err := time.Parse("2006-01-02", input.Week)
	if err != nil || weekStart(parsedWeek).Format("2006-01-02") != input.Week {
		badRequest(w, errors.New("selecione uma semana válida para o assistente"))
		return
	}
	if !a.allowAICall() {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "limite local de uso atingido; tente novamente mais tarde"})
		return
	}
	var key, model string
	err = a.db.QueryRow(`SELECT value FROM settings WHERE key='openrouter_key'`).Scan(&key)
	if err == sql.ErrNoRows || key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "adicione sua chave OpenRouter em Configurações para usar o assistente"})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	_ = a.db.QueryRow(`SELECT value FROM settings WHERE key='openrouter_model'`).Scan(&model)
	if model == "" {
		model = "openai/gpt-4o-mini"
	}
	contextText, err := a.studyContext(input.Week)
	if err != nil {
		serverError(w, err)
		return
	}
	requestBody := map[string]any{
		"model":       model,
		"temperature": 0.2,
		"max_tokens":  700,
		"messages": []map[string]string{
			{"role": "system", "content": `Você é o assistente de rotina de estudos do Norte para uma pessoa que se prepara para o ENEM. Use apenas os dados fornecidos no contexto. Nunca invente sessões, horas, metas, blocos ou resultados. Se os dados não permitirem concluir, diga isso claramente. Não afirme que tempo estudado comprova aprendizagem ou prevê aprovação. Responda em português brasileiro, com acolhimento e concisão. Organize a resposta separando explicitamente: “Registros” (o que foi registrado), “Leitura dos dados” (cálculos e comparações verificáveis) e “Sugestão” (recomendações opcionais). Não trate minutos registrados como domínio do conteúdo. Caso não haja dados suficientes, explique o limite em vez de preencher lacunas. Nunca altere a agenda: você só pode sugerir mudanças que a pessoa aplicará manualmente.`},
			{"role": "user", "content": fmt.Sprintf("Contexto registrado no período selecionado:\n%s\n\nPergunta: %s", contextText, input.Message)},
		},
	}
	body, err := json.Marshal(requestBody)
	if err != nil {
		serverError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		serverError(w, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", "Norte - Rotina de Estudos")
	client := &http.Client{Timeout: 45 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "não foi possível conectar ao OpenRouter; confira a conexão e tente novamente"})
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "OpenRouter recusou a solicitação; confira sua chave, saldo e modelo configurado"})
		return
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil || len(result.Choices) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "resposta inválida do OpenRouter"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"answer": result.Choices[0].Message.Content})
}

type aiCallState struct {
	mu    sync.Mutex
	calls []time.Time
}

func (a *App) allowAICall() bool {
	a.aiCalls.mu.Lock()
	defer a.aiCalls.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-time.Hour)
	kept := a.aiCalls.calls[:0]
	for _, call := range a.aiCalls.calls {
		if call.After(cutoff) {
			kept = append(kept, call)
		}
	}
	a.aiCalls.calls = kept
	if len(a.aiCalls.calls) >= 20 {
		return false
	}
	a.aiCalls.calls = append(a.aiCalls.calls, now)
	return true
}

func (a *App) studyContext(week string) (string, error) {
	start, err := time.Parse("2006-01-02", week)
	if err != nil {
		return "", err
	}
	end := start.AddDate(0, 0, 7)
	var summary strings.Builder
	var planned, done, postponed, pending, cancelled int
	err = a.db.QueryRow(`SELECT COALESCE(SUM(CASE WHEN status <> 'cancelled' THEN duration ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='done' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='postponed' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='planned' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='cancelled' THEN 1 ELSE 0 END),0) FROM plan_blocks WHERE date >= ? AND date < ?`, week, end.Format("2006-01-02")).Scan(&planned, &done, &postponed, &pending, &cancelled)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&summary, "Período selecionado: %s a %s.\n", start.Format("02/01/2006"), end.AddDate(0, 0, -1).Format("02/01/2006"))
	fmt.Fprintf(&summary, "Planejado: %d minutos em blocos não cancelados. Blocos: %d concluídos, %d adiados, %d pendentes, %d cancelados.\n", planned, done, postponed, pending, cancelled)

	type subjectContext struct {
		planned, registered, done int
		sessions                  int
	}
	subjects := map[string]*subjectContext{}
	getSubject := func(name string) *subjectContext {
		item := subjects[name]
		if item == nil {
			item = &subjectContext{}
			subjects[name] = item
		}
		return item
	}
	rows, err := a.db.Query(`SELECT subject, SUM(duration), SUM(CASE WHEN status='done' THEN duration ELSE 0 END) FROM plan_blocks WHERE date >= ? AND date < ? AND status<>'cancelled' GROUP BY subject`, week, end.Format("2006-01-02"))
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var subject string
		var minutes, doneMinutes int
		if err := rows.Scan(&subject, &minutes, &doneMinutes); err != nil {
			rows.Close()
			return "", err
		}
		item := getSubject(subject)
		item.planned = minutes
		item.done = doneMinutes
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", err
	}
	rows.Close()
	rows, err = a.db.Query(`SELECT subject, SUM(duration), COUNT(*), SUM(CASE WHEN COALESCE(block_id,0)>0 THEN 1 ELSE 0 END) FROM study_sessions WHERE date >= ? AND date < ? GROUP BY subject ORDER BY subject`, week, end.Format("2006-01-02"))
	if err != nil {
		return "", err
	}
	var any bool
	for rows.Next() {
		var subject string
		var minutes, count, linked int
		if err := rows.Scan(&subject, &minutes, &count, &linked); err != nil {
			return "", err
		}
		any = true
		item := getSubject(subject)
		item.registered = minutes
		item.sessions = count
		fmt.Fprintf(&summary, "Matéria %s: planejado %d min; registrado %d min em %d sessões (%d vinculadas a blocos); blocos concluídos somam %d min.\n", subject, item.planned, item.registered, count, linked, item.done)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", err
	}
	rows.Close()
	for name, item := range subjects {
		if item.sessions == 0 {
			fmt.Fprintf(&summary, "Matéria %s: planejado %d min; nenhuma sessão registrada; blocos concluídos somam %d min.\n", name, item.planned, item.done)
		}
	}
	if !any {
		summary.WriteString("Nenhuma sessão foi registrada neste período.\n")
	}
	var blockCount int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM plan_blocks WHERE date >= ? AND date < ?`, week, end.Format("2006-01-02")).Scan(&blockCount); err != nil {
		return "", err
	}
	if blockCount > 0 && blockCount <= 30 {
		rows, err = a.db.Query(`SELECT date, start, duration, subject, status, (SELECT COUNT(*) FROM study_sessions s WHERE s.block_id = plan_blocks.id) FROM plan_blocks WHERE date >= ? AND date < ? ORDER BY date, start`, week, end.Format("2006-01-02"))
		if err != nil {
			return "", err
		}
		for rows.Next() {
			var date, start, subject, status string
			var duration, linked int
			if err := rows.Scan(&date, &start, &duration, &subject, &status, &linked); err != nil {
				rows.Close()
				return "", err
			}
			fmt.Fprintf(&summary, "Bloco em %s às %s: %d min de %s, estado %s, %d sessão(ões) vinculada(s).\n", date, start, duration, subject, status, linked)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return "", err
		}
		rows.Close()
	} else if blockCount > 30 {
		fmt.Fprintf(&summary, "Há %d blocos neste período; a lista detalhada foi omitida para manter o contexto curto.\n", blockCount)
	}
	summary.WriteString("Observação: tempo planejado, tempo registrado e duração de blocos concluídos são métricas separadas; não representam aprendizagem.\n")
	return summary.String(), nil
}
