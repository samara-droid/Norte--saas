package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestMetrics(t *testing.T) {
	got := metrics([]Block{
		{Duration: 60, Status: "planned"},
		{Duration: 30, Status: "done"},
		{Duration: 20, Status: "postponed"},
		{Duration: 45, Status: "cancelled"},
	}, []Session{
		{Duration: 35, Subject: "Matemática"},
		{Duration: 25, Subject: "Matemática"},
		{Duration: 40, Subject: "Redação"},
	})
	if got.PlannedMinutes != 110 || got.StudiedMinutes != 100 || got.DoneBlocks != 1 || got.Postponed != 1 || got.Pending != 1 {
		t.Fatalf("métricas inesperadas: %+v", got)
	}
	if got.BySubject["Matemática"] != 60 || got.Sessions != 3 {
		t.Fatalf("distribuição inesperada: %+v", got)
	}
}

func TestWeekStartUsesMonday(t *testing.T) {
	input := time.Date(2026, time.November, 15, 17, 30, 0, 0, time.UTC) // Sunday
	if got, want := weekStart(input).Format("2006-01-02"), "2026-11-09"; got != want {
		t.Fatalf("weekStart() = %s, want %s", got, want)
	}
}

func TestGeneratePlanRespectsAvailabilityAndExistingBlocks(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	_, err = application.db.Exec(`UPDATE profile SET weekly_hours=3, availability='{"1":{"enabled":true,"start":"18:00","end":"21:00"}}' WHERE id=1`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = application.db.Exec(`INSERT INTO plan_blocks(date,start,duration,subject,status) VALUES('2026-11-09','18:00',50,'Matemática','planned')`)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"week": "2026-11-09"})
	req := httptest.NewRequest(http.MethodPost, "/api/plan/generate", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = "127.0.0.1:8080"
	response := httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var result struct {
		Created int `json:"created"`
		Minutes int `json:"minutes"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Created == 0 || result.Minutes == 0 {
		t.Fatalf("planner não criou blocos: %+v", result)
	}
	rows, err := application.db.Query(`SELECT start,duration FROM plan_blocks WHERE date='2026-11-09' ORDER BY start`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type block struct {
		start    string
		duration int
	}
	blocks := []block{}
	for rows.Next() {
		var b block
		if err := rows.Scan(&b.start, &b.duration); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, b)
	}
	if len(blocks) < 2 {
		t.Fatalf("esperava manter bloco existente e adicionar outros: %+v", blocks)
	}
	for i := 1; i < len(blocks); i++ {
		priorEnd, _ := time.Parse("15:04", blocks[i-1].start)
		currentStart, _ := time.Parse("15:04", blocks[i].start)
		if currentStart.Before(priorEnd.Add(time.Duration(blocks[i-1].duration) * time.Minute)) {
			t.Fatalf("blocos sobrepostos: %+v", blocks)
		}
	}
}

func TestHandlerRejectsNonLocalRequests(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Host = "127.0.0.1:8080"
	response := httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestExportDoesNotContainOpenRouterSecret(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if _, err := application.db.Exec(`INSERT INTO settings(key,value) VALUES('openrouter_key','secret-test-key'),('openrouter_model','openai/gpt-4o-mini')`); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/export", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = "127.0.0.1:8080"
	response := httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d", response.Code)
	}
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte("secret-test-key")) || !bytes.Contains(content, []byte(`"openrouter_key_configured":true`)) {
		t.Fatalf("exportação deve omitir a chave e preservar apenas o indicador de configuração: %s", content)
	}
}
