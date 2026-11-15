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
	"time"
)

func (a *App) chat(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Message string `json:"message"`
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
	if !a.allowAICall() {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "limite local de uso atingido; tente novamente mais tarde"})
		return
	}
	var key, model string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key='openrouter_key'`).Scan(&key)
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
	contextText, err := a.studyContext()
	if err != nil {
		serverError(w, err)
		return
	}
	requestBody := map[string]any{
		"model":       model,
		"temperature": 0.2,
		"max_tokens":  700,
		"messages": []map[string]string{
			{"role": "system", "content": `Você é o assistente de rotina de estudos do SAAs para uma pessoa que se prepara para o ENEM. Use apenas os dados fornecidos no contexto. Nunca invente sessões, horas, metas ou resultados. Se os dados não permitirem concluir, diga isso claramente. Não afirme que tempo estudado comprova aprendizagem ou prevê aprovação. Responda em português brasileiro, com acolhimento e concisão. Separe sua resposta nas seções “Registros”, “Leitura dos dados” e “Sugestão” quando fizer recomendações; identifique recomendações como opcionais. Caso não haja dados suficientes, explique o limite em vez de preencher lacunas.`},
			{"role": "user", "content": fmt.Sprintf("Contexto registrado desta semana:\n%s\n\nPergunta: %s", contextText, input.Message)},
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
	req.Header.Set("HTTP-Referer", "http://127.0.0.1")
	req.Header.Set("X-Title", "SAAs - Rotina de Estudos")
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

func (a *App) allowAICall() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-time.Hour)
	kept := a.aiCalls[:0]
	for _, call := range a.aiCalls {
		if call.After(cutoff) {
			kept = append(kept, call)
		}
	}
	a.aiCalls = kept
	if len(a.aiCalls) >= 20 {
		return false
	}
	a.aiCalls = append(a.aiCalls, now)
	return true
}

func (a *App) studyContext() (string, error) {
	week := weekStart(time.Now()).Format("2006-01-02")
	end, _ := time.Parse("2006-01-02", week)
	end = end.AddDate(0, 0, 7)
	var summary strings.Builder
	var planned, done, postponed int
	err := a.db.QueryRow(`SELECT COALESCE(SUM(CASE WHEN status <> 'cancelled' THEN duration ELSE 0 END),0), SUM(CASE WHEN status='done' THEN 1 ELSE 0 END), SUM(CASE WHEN status='postponed' THEN 1 ELSE 0 END) FROM plan_blocks WHERE date >= ? AND date < ?`, week, end.Format("2006-01-02")).Scan(&planned, &done, &postponed)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&summary, "Período: %s a %s. Minutos planejados: %d. Blocos concluídos: %d. Blocos adiados: %d.\n", week, end.AddDate(0, 0, -1).Format("2006-01-02"), planned, done, postponed)
	rows, err := a.db.Query(`SELECT subject, SUM(duration), COUNT(*) FROM study_sessions WHERE date >= ? AND date < ? GROUP BY subject ORDER BY subject`, week, end.Format("2006-01-02"))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var any bool
	for rows.Next() {
		var subject string
		var minutes, count int
		if err := rows.Scan(&subject, &minutes, &count); err != nil {
			return "", err
		}
		any = true
		fmt.Fprintf(&summary, "Registros de %s: %d sessões, %d minutos.\n", subject, count, minutes)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if !any {
		summary.WriteString("Nenhuma sessão foi registrada nesta semana.\n")
	}
	return summary.String(), nil
}
