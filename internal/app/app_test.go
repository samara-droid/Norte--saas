package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var testAuthCookies sync.Map

func testApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("NORTE_MAX_ACCOUNTS", "50")
	t.Setenv("NORTE_DEMO_USERNAME", "")
	t.Setenv("NORTE_DEMO_PASSWORD", "")
	t.Setenv("NORTE_TRUST_LOCAL_PROXY", "")
	t.Setenv("NORTE_COOKIE_SECURE", "")
	application, err := New(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Close() })
	response := requestJSON(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "test-user", Password: "test-password-123",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("não foi possível criar conta de teste: %d %s", response.Code, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("cadastro não criou sessão")
	}
	testAuthCookies.Store(application, cookies[0])
	var userID string
	if err := application.rootDB.QueryRow(`SELECT id FROM accounts WHERE username='test-user'`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	tenantDB, err := application.tenantDB(userID)
	if err != nil {
		t.Fatal(err)
	}
	application.db = tenantDB
	t.Cleanup(func() { testAuthCookies.Delete(application) })
	return application
}

func requestJSON(t *testing.T, application *App, method, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var cookie *http.Cookie
	if value, ok := testAuthCookies.Load(application); ok {
		cookie = value.(*http.Cookie)
	}
	return requestJSONWithCookie(t, application, method, path, payload, cookie, "127.0.0.1:8080", "")
}

func requestJSONWithCookie(t *testing.T, application *App, method, path string, payload any, cookie *http.Cookie, host, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, path, body)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	return response
}

func TestOpenAccountsLoginAndDataIsolation(t *testing.T) {
	application := testApp(t)
	t.Setenv("NORTE_TRUST_LOCAL_PROXY", "true")
	t.Setenv("NORTE_COOKIE_SECURE", "true")
	firstProfile := Profile{Name: "Primeira conta", Goal: "ENEM", WeeklyHours: 10, Availability: json.RawMessage(`{}`)}
	if response := requestJSON(t, application, http.MethodPut, "/api/profile", firstProfile); response.Code != http.StatusOK {
		t.Fatalf("não foi possível salvar perfil da primeira conta: %d %s", response.Code, response.Body.String())
	}

	register := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "segunda-conta", Password: "senha-segura-de-teste-123",
	}, nil, "estudos.exemplo.test:8443", "https://estudos.exemplo.test:8443")
	if register.Code != http.StatusCreated {
		t.Fatalf("cadastro convidado falhou: %d %s", register.Code, register.Body.String())
	}
	cookies := register.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cadastro não criou cookie de sessão protegido: %+v", cookies)
	}
	secondCookie := cookies[0]
	bootstrap := requestJSONWithCookie(t, application, http.MethodGet, "/api/bootstrap?week=2026-11-09", nil, secondCookie, "estudos.exemplo.test:8443", "")
	if bootstrap.Code != http.StatusOK {
		t.Fatalf("domínio arbitrário não aceito pelo app: %d %s", bootstrap.Code, bootstrap.Body.String())
	}
	var second struct {
		Profile Profile `json:"profile"`
	}
	if err := json.Unmarshal(bootstrap.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if second.Profile.Name == firstProfile.Name {
		t.Fatal("a segunda conta recebeu dados da primeira")
	}

	logout := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/logout", map[string]string{}, secondCookie, "estudos.exemplo.test:8443", "https://estudos.exemplo.test:8443")
	if logout.Code != http.StatusOK {
		t.Fatalf("logout falhou: %d %s", logout.Code, logout.Body.String())
	}
	login := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/login", authPayload{
		Username: "segunda-conta", Password: "senha-segura-de-teste-123",
	}, nil, "norte.outro-dominio.test", "http://norte.outro-dominio.test")
	if login.Code != http.StatusOK {
		t.Fatalf("login da conta cadastrada falhou: %d %s", login.Code, login.Body.String())
	}
}

func TestRegisterAcceptsSixCharacterPassword(t *testing.T) {
	application := testApp(t)

	short := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "short-password", Password: "abcde",
	}, nil, "127.0.0.1:8080", "")
	if short.Code != http.StatusBadRequest {
		t.Fatalf("senha com menos de 6 caracteres deveria ser rejeitada: %d %s", short.Code, short.Body.String())
	}

	minimum := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "minimum-password", Password: "abcdef",
	}, nil, "127.0.0.1:8080", "")
	if minimum.Code != http.StatusCreated {
		t.Fatalf("senha com 6 caracteres deveria ser aceita: %d %s", minimum.Code, minimum.Body.String())
	}
}

func TestProtectedAPIRequiresLoginAndRejectsCrossOrigin(t *testing.T) {
	application := testApp(t)
	t.Setenv("NORTE_TRUST_LOCAL_PROXY", "true")
	unauthenticated := requestJSONWithCookie(t, application, http.MethodGet, "/api/bootstrap", nil, nil, "planner.example.test", "")
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("API privada sem login: status %d", unauthenticated.Code)
	}
	cookie, _ := testAuthCookies.Load(application)
	crossOrigin := requestJSONWithCookie(t, application, http.MethodPost, "/api/subjects", Subject{Name: "Física"}, cookie.(*http.Cookie), "planner.example.test", "https://attacker.example.test")
	if crossOrigin.Code != http.StatusForbidden {
		t.Fatalf("origem externa deveria ser bloqueada, status %d", crossOrigin.Code)
	}
}

func TestOpenRegistrationStopsAtAccountLimit(t *testing.T) {
	t.Setenv("NORTE_MAX_ACCOUNTS", "2")
	t.Setenv("NORTE_DEMO_USERNAME", "")
	t.Setenv("NORTE_DEMO_PASSWORD", "")
	t.Setenv("NORTE_TRUST_LOCAL_PROXY", "")
	t.Setenv("NORTE_COOKIE_SECURE", "")
	application, err := New(filepath.Join(t.TempDir(), "limited.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	for i, username := range []string{"first-user", "second-user"} {
		response := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
			Username: username, Password: "senha-segura-de-teste-123",
		}, nil, "localhost:8080", "http://localhost:8080")
		if response.Code != http.StatusCreated {
			t.Fatalf("cadastro %d deveria ser aceito: %d %s", i+1, response.Code, response.Body.String())
		}
	}
	third := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "third-user", Password: "senha-segura-de-teste-123",
	}, nil, "localhost:8080", "http://localhost:8080")
	if third.Code != http.StatusConflict || !strings.Contains(third.Body.String(), "limite de 2 contas atingido") {
		t.Fatalf("cadastro acima do limite deveria retornar conflito: %d %s", third.Code, third.Body.String())
	}
	var count int
	if err := application.rootDB.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("limite permitiu %d contas; esperava 2", count)
	}
}

func TestDefaultAccountLimitIsFifty(t *testing.T) {
	t.Setenv("NORTE_MAX_ACCOUNTS", "")
	t.Setenv("NORTE_DEMO_USERNAME", "")
	t.Setenv("NORTE_DEMO_PASSWORD", "")
	application, err := New(filepath.Join(t.TempDir(), "default-limit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if application.maxAccounts != 50 {
		t.Fatalf("limite padrão = %d; esperava 50", application.maxAccounts)
	}
}

func TestDemoAccountCanBeProvisionedFromEnvironment(t *testing.T) {
	t.Setenv("NORTE_MAX_ACCOUNTS", "1")
	t.Setenv("NORTE_TRUST_LOCAL_PROXY", "")
	t.Setenv("NORTE_COOKIE_SECURE", "")
	t.Setenv("NORTE_DEMO_USERNAME", "demo-user")
	t.Setenv("NORTE_DEMO_PASSWORD", "senha-demo-longa-e-temporaria")
	application, err := New(filepath.Join(t.TempDir(), "demo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	var storedHash string
	if err := application.rootDB.QueryRow(`SELECT password_hash FROM accounts WHERE username='demo-user'`).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash == "senha-demo-longa-e-temporaria" || !strings.HasPrefix(storedHash, "pbkdf2-sha256$") {
		t.Fatalf("senha de demonstração não foi armazenada com hash: %q", storedHash)
	}
	login := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/login", authPayload{
		Username: "demo-user", Password: "senha-demo-longa-e-temporaria",
	}, nil, "localhost:8080", "http://localhost:8080")
	if login.Code != http.StatusOK {
		t.Fatalf("login da conta provisionada falhou: %d %s", login.Code, login.Body.String())
	}
	cookies := login.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("login não criou sessão")
	}
	bootstrap := requestJSONWithCookie(t, application, http.MethodGet, "/api/bootstrap", nil, cookies[0], "localhost:8080", "")
	if bootstrap.Code != http.StatusOK {
		t.Fatalf("conta provisionada não acessou a API protegida: %d %s", bootstrap.Code, bootstrap.Body.String())
	}
	extra := requestJSONWithCookie(t, application, http.MethodPost, "/api/auth/register", authPayload{
		Username: "extra-user", Password: "senha-segura-de-teste-123",
	}, nil, "localhost:8080", "http://localhost:8080")
	if extra.Code != http.StatusConflict {
		t.Fatalf("conta de demonstração deveria consumir uma vaga: %d %s", extra.Code, extra.Body.String())
	}
}

func decodeResponse[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("resposta inválida (%d): %s", response.Code, response.Body.String())
	}
	return result
}

func TestMetricsSeparatePlannedRegisteredAndDone(t *testing.T) {
	got := metrics([]Block{
		{Duration: 60, Status: "planned", Subject: "Matemática"},
		{Duration: 30, Status: "done", Subject: "Matemática"},
		{Duration: 20, Status: "postponed", Subject: "Redação"},
		{Duration: 45, Status: "cancelled", Subject: "Redação"},
	}, []Session{
		{Duration: 35, Subject: "Matemática", BlockID: 2},
		{Duration: 25, Subject: "Matemática"},
		{Duration: 40, Subject: "Redação"},
	})
	if got.PlannedMinutes != 110 || got.StudiedMinutes != 100 || got.DoneMinutes != 30 {
		t.Fatalf("métricas inesperadas: %+v", got)
	}
	if got.DoneBlocks != 1 || got.Postponed != 1 || got.Pending != 1 || got.Cancelled != 1 {
		t.Fatalf("estados inesperados: %+v", got)
	}
	if got.LinkedSessions != 1 || got.UnlinkedSessions != 2 || got.Sessions != 3 {
		t.Fatalf("vínculos inesperados: %+v", got)
	}
	if got.BySubject["Matemática"] != 60 || got.BySubjectPlanned["Matemática"] != 90 || got.BySubjectDone["Matemática"] != 30 {
		t.Fatalf("distribuição inesperada: %+v", got)
	}
}

func TestWeekStartUsesMonday(t *testing.T) {
	input := time.Date(2026, time.November, 15, 17, 30, 0, 0, time.UTC) // Sunday
	if got, want := weekStart(input).Format("2006-01-02"), "2026-11-09"; got != want {
		t.Fatalf("weekStart() = %s, want %s", got, want)
	}
}

func TestPreviewDoesNotPersistAndApplyPersistsOnlyReviewedProposals(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`UPDATE profile SET weekly_hours=3, availability='{"1":{"enabled":true,"start":"18:00","end":"21:00"}}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	previewResponse := requestJSON(t, application, http.MethodPost, "/api/plan/preview", map[string]string{"week": "2026-11-09"})
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("status %d: %s", previewResponse.Code, previewResponse.Body.String())
	}
	preview := decodeResponse[PlanPreview](t, previewResponse)
	if len(preview.Proposals) == 0 || preview.ProposedMinutes == 0 {
		t.Fatalf("prévia não sugeriu blocos: %+v", preview)
	}
	var count int
	if err := application.db.QueryRow(`SELECT COUNT(*) FROM plan_blocks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("gerar prévia gravou %d blocos; deveria manter o banco intacto", count)
	}

	applyResponse := requestJSON(t, application, http.MethodPost, "/api/plan/apply", map[string]any{"week": "2026-11-09", "proposals": preview.Proposals[:1]})
	if applyResponse.Code != http.StatusOK {
		t.Fatalf("status %d: %s", applyResponse.Code, applyResponse.Body.String())
	}
	if err := application.db.QueryRow(`SELECT COUNT(*) FROM plan_blocks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("aceitar uma proposta aplicou %d blocos; esperava somente 1", count)
	}
	applyResponse = requestJSON(t, application, http.MethodPost, "/api/plan/apply", map[string]any{"week": "2026-11-09", "proposals": preview.Proposals[1:]})
	if applyResponse.Code != http.StatusOK {
		t.Fatalf("status %d: %s", applyResponse.Code, applyResponse.Body.String())
	}
	if err := application.db.QueryRow(`SELECT COUNT(*) FROM plan_blocks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(preview.Proposals) {
		t.Fatalf("aplicou %d blocos, esperava %d", count, len(preview.Proposals))
	}
	blocks, err := application.loadBlocksBetween("2026-11-09", "2026-11-16")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(blocks); i++ {
		if blocks[i-1].Date != blocks[i].Date {
			continue
		}
		_, priorEnd, _ := intervalOf(blocks[i-1].Start, blocks[i-1].Duration)
		currentBegin, _, _ := intervalOf(blocks[i].Start, blocks[i].Duration)
		if currentBegin < priorEnd {
			t.Fatalf("blocos sobrepostos após aplicar: %+v", blocks)
		}
	}
}

func TestApplyPlanAcceptsEditedProposal(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`UPDATE profile SET weekly_hours=2, availability='{"1":{"enabled":true,"start":"18:00","end":"21:00"}}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	preview := decodeResponse[PlanPreview](t, requestJSON(t, application, http.MethodPost, "/api/plan/preview", map[string]string{"week": "2026-11-09"}))
	if len(preview.Proposals) == 0 || preview.Proposals[0].Kind != "create" {
		t.Fatalf("prévia inesperada: %+v", preview.Proposals)
	}
	edited := preview.Proposals[0]
	edited.Start, edited.Duration, edited.Subject = "20:00", 30, "Redação"
	response := requestJSON(t, application, http.MethodPost, "/api/plan/apply", map[string]any{"week": "2026-11-09", "proposals": []PlanProposal{edited}})
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var start, subject string
	var duration int
	if err := application.db.QueryRow(`SELECT start, duration, subject FROM plan_blocks`).Scan(&start, &duration, &subject); err != nil {
		t.Fatal(err)
	}
	if start != "20:00" || duration != 30 || subject != "Redação" {
		t.Fatalf("edição da prévia não foi aplicada: %s %d %s", start, duration, subject)
	}
}

func TestPreviewSuggestsIndividualMoveForPostponedBlock(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`UPDATE profile SET weekly_hours=3, availability='{"1":{"enabled":true,"start":"18:00","end":"21:00"},"2":{"enabled":true,"start":"18:00","end":"21:00"}}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := application.db.Exec(`INSERT INTO plan_blocks(date,start,duration,subject,status) VALUES('2026-11-09','18:00',50,'Matemática','postponed')`); err != nil {
		t.Fatal(err)
	}
	response := requestJSON(t, application, http.MethodPost, "/api/plan/preview", map[string]string{"week": "2026-11-09"})
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	preview := decodeResponse[PlanPreview](t, response)
	var move *PlanProposal
	for i := range preview.Proposals {
		if preview.Proposals[i].Kind == "move" {
			move = &preview.Proposals[i]
			break
		}
	}
	if move == nil {
		t.Fatalf("esperava uma sugestão de remarcação: %+v", preview.Proposals)
	}
	if move.BlockID == 0 || (move.Date == move.FromDate && move.Start == move.FromStart) {
		t.Fatalf("sugestão de remarcação inválida: %+v", move)
	}
	var status string
	if err := application.db.QueryRow(`SELECT status FROM plan_blocks WHERE id=?`, move.BlockID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "postponed" {
		t.Fatalf("prévia alterou o status do bloco para %s", status)
	}
	apply := requestJSON(t, application, http.MethodPost, "/api/plan/apply", map[string]any{"week": "2026-11-09", "proposals": preview.Proposals})
	if apply.Code != http.StatusOK {
		t.Fatalf("status %d: %s", apply.Code, apply.Body.String())
	}
	if err := application.db.QueryRow(`SELECT status FROM plan_blocks WHERE id=?`, move.BlockID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "planned" {
		t.Fatalf("status após aplicar = %s, esperava planned", status)
	}
}

func TestBlockConflictIsRejected(t *testing.T) {
	application := testApp(t)
	first := requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "planned"})
	if first.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", first.Code, first.Body.String())
	}
	conflict := requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:30", Duration: 50, Subject: "Redação", Status: "planned"})
	if conflict.Code != http.StatusBadRequest {
		t.Fatalf("esperava 400 para sobreposição, got %d: %s", conflict.Code, conflict.Body.String())
	}
	sequential := requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "19:00", Duration: 50, Subject: "Redação", Status: "planned"})
	if sequential.Code != http.StatusCreated {
		t.Fatalf("blocos consecutivos deveriam ser aceitos: %d %s", sequential.Code, sequential.Body.String())
	}
}

func TestMigrationAddsBlockLinkAndPreservesSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec(`CREATE TABLE study_sessions (id INTEGER PRIMARY KEY AUTOINCREMENT, date TEXT NOT NULL, start TEXT NOT NULL DEFAULT '', duration INTEGER NOT NULL, subject TEXT NOT NULL, content TEXT NOT NULL DEFAULT '', activity TEXT NOT NULL DEFAULT 'Leitura', focus INTEGER NOT NULL DEFAULT 0, difficulty INTEGER NOT NULL DEFAULT 0, notes TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec(`INSERT INTO study_sessions(date,start,duration,subject) VALUES('2026-11-09','18:00',50,'Matemática')`); err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if err := migrate(legacy); err != nil {
		t.Fatal(err)
	}
	var nullable sql.NullInt64
	if err := legacy.QueryRow(`SELECT block_id FROM study_sessions`).Scan(&nullable); err != nil {
		t.Fatalf("coluna block_id não foi adicionada: %v", err)
	}
	if nullable.Valid {
		t.Fatalf("sessão antiga deveria continuar sem vínculo: %+v", nullable)
	}
	var sessions int
	if err := legacy.QueryRow(`SELECT COUNT(*) FROM study_sessions`).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("sessão antiga não foi preservada: %d %v", sessions, err)
	}
	rows, err := legacy.Query(`PRAGMA table_info(study_sessions)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &pk); err != nil {
			t.Fatal(err)
		}
		if name == "block_id" {
			found = true
		}
	}
	if !found {
		t.Fatal("block_id não está presente após a migração")
	}
}

func TestLinkedSessionRecalculatesAndIsNotCountedTwice(t *testing.T) {
	application := testApp(t)
	blockResponse := requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "planned"})
	block := decodeResponse[Block](t, blockResponse)
	sessionResponse := requestJSON(t, application, http.MethodPost, "/api/sessions", Session{BlockID: block.ID, Date: "2026-11-09", Start: "18:00", Duration: 45, Subject: "Matemática", Activity: "Leitura"})
	if sessionResponse.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", sessionResponse.Code, sessionResponse.Body.String())
	}
	session := decodeResponse[Session](t, sessionResponse)
	payload := decodeBootstrap(t, application, "2026-11-09")
	if payload.Metrics.LinkedSessions != 1 || payload.Metrics.StudiedMinutes != 45 || payload.Metrics.PlannedMinutes != 50 {
		t.Fatalf("métricas iniciais inesperadas: %+v", payload.Metrics)
	}
	if payload.Metrics.DoneMinutes != 0 {
		t.Fatalf("tempo concluído não deveria existir antes de marcar o bloco: %+v", payload.Metrics)
	}
	update := requestJSON(t, application, http.MethodPatch, "/api/blocks/"+itoa(block.ID), Block{ID: block.ID, Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "done"})
	if update.Code != http.StatusOK {
		t.Fatalf("status %d: %s", update.Code, update.Body.String())
	}
	payload = decodeBootstrap(t, application, "2026-11-09")
	if payload.Metrics.DoneMinutes != 50 || payload.Metrics.StudiedMinutes != 45 || payload.Metrics.LinkedSessions != 1 {
		t.Fatalf("tempo concluído e registrado devem permanecer separados: %+v", payload.Metrics)
	}
	remove := requestJSON(t, application, http.MethodDelete, "/api/sessions/"+itoa(session.ID), nil)
	if remove.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", remove.Code, remove.Body.String())
	}
	payload = decodeBootstrap(t, application, "2026-11-09")
	if payload.Metrics.StudiedMinutes != 0 || payload.Metrics.Sessions != 0 || payload.Metrics.LinkedSessions != 0 {
		t.Fatalf("excluir sessão vinculada deveria recalcular os indicadores: %+v", payload.Metrics)
	}
}

func TestDeletingBlockKeepsSessionAsUnlinked(t *testing.T) {
	application := testApp(t)
	block := decodeResponse[Block](t, requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "planned"}))
	session := decodeResponse[Session](t, requestJSON(t, application, http.MethodPost, "/api/sessions", Session{BlockID: block.ID, Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Activity: "Leitura"}))
	remove := requestJSON(t, application, http.MethodDelete, "/api/blocks/"+itoa(block.ID), nil)
	if remove.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", remove.Code, remove.Body.String())
	}
	payload := decodeBootstrap(t, application, "2026-11-09")
	if len(payload.Sessions) != 1 || payload.Sessions[0].ID != session.ID || payload.Sessions[0].BlockID != 0 {
		t.Fatalf("sessão deveria continuar como registro avulso: %+v", payload.Sessions)
	}
}

func TestTwinRequiresMinimumSampleAndAddsEvidence(t *testing.T) {
	application := testApp(t)
	payload := decodeBootstrap(t, application, "2026-11-09")
	if payload.Twin.EnoughData || payload.Twin.MissingSessions != twinMinimumSessions {
		t.Fatalf("amostra vazia deveria ser insuficiente: %+v", payload.Twin)
	}
	if len(payload.Twin.Insights) != 1 || payload.Twin.Insights[0].Kind != "note" {
		t.Fatalf("esperava explicação explícita de amostra insuficiente: %+v", payload.Twin.Insights)
	}
	for i := 0; i < twinMinimumSessions; i++ {
		date := "2026-11-02"
		if i >= 3 {
			date = "2026-11-09"
		}
		if _, err := application.db.Exec(`INSERT INTO study_sessions(date,start,duration,subject,activity) VALUES(?,?,?,?,?)`, date, "18:00", 50, "Matemática", "Leitura"); err != nil {
			t.Fatal(err)
		}
	}
	payload = decodeBootstrap(t, application, "2026-11-09")
	if !payload.Twin.EnoughData || payload.Twin.Sessions != twinMinimumSessions {
		t.Fatalf("amostra deveria ser suficiente: %+v", payload.Twin)
	}
	if len(payload.Twin.Insights) == 0 {
		t.Fatal("esperava insights com evidências")
	}
	for _, insight := range payload.Twin.Insights {
		if insight.Evidence == "" || insight.Period == "" {
			t.Fatalf("insight sem evidência verificável: %+v", insight)
		}
		if strings.Contains(strings.ToLower(insight.Text), "você aprende melhor") {
			t.Fatalf("insight não deve afirmar melhor horário de aprendizagem: %s", insight.Text)
		}
	}
}

func TestAssistantContextUsesSelectedWeek(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`INSERT INTO study_sessions(date,start,duration,subject,activity) VALUES('2026-11-09','18:00',50,'Matemática','Leitura'),('2026-11-02','18:00',40,'Redação','Leitura')`); err != nil {
		t.Fatal(err)
	}
	contextText, err := application.studyContext("2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(contextText, "09/11/2026 a 15/11/2026") || !strings.Contains(contextText, "Matemática") {
		t.Fatalf("contexto não identifica a semana selecionada: %s", contextText)
	}
	if strings.Contains(contextText, "Redação") {
		t.Fatalf("contexto incluiu dados de outra semana: %s", contextText)
	}
}

func TestWeeklyReportIsLocalAndRecalculates(t *testing.T) {
	application := testApp(t)
	requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "planned"})
	requestJSON(t, application, http.MethodPost, "/api/sessions", Session{Date: "2026-11-09", Start: "19:00", Duration: 30, Subject: "Matemática", Activity: "Leitura"})
	payload := decodeBootstrap(t, application, "2026-11-09")
	if payload.Report.Period != "09/11/2026 a 15/11/2026" || !payload.Report.SufficientData {
		t.Fatalf("relatório deveria identificar a semana: %+v", payload.Report)
	}
	if payload.Report.PlannedMinutes != 50 || payload.Report.RegisteredMinutes != 30 || payload.Report.Sessions != 1 {
		t.Fatalf("totais inesperados: %+v", payload.Report)
	}
	if len(payload.Report.Suggestions) == 0 || len(payload.Report.Suggestions) > 2 {
		t.Fatalf("esperava uma ou duas sugestões: %+v", payload.Report.Suggestions)
	}
	requestJSON(t, application, http.MethodPost, "/api/sessions", Session{Date: "2026-11-09", Start: "20:00", Duration: 20, Subject: "Matemática", Activity: "Leitura"})
	payload = decodeBootstrap(t, application, "2026-11-09")
	if payload.Report.RegisteredMinutes != 50 || payload.Report.Sessions != 2 {
		t.Fatalf("relatório não recalculou após novo registro: %+v", payload.Report)
	}
}

func TestSimulationDoesNotPersistAndDetectsConflictAndAvailability(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`UPDATE profile SET availability='{"1":{"enabled":true,"start":"18:00","end":"21:00"}}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	first := decodeResponse[Block](t, requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "18:00", Duration: 50, Subject: "Matemática", Status: "planned"}))
	requestJSON(t, application, http.MethodPost, "/api/blocks", Block{Date: "2026-11-09", Start: "19:00", Duration: 50, Subject: "Redação", Status: "planned"})
	conflict := decodeResponse[Simulation](t, requestJSON(t, application, http.MethodPost, "/api/plan/simulate", map[string]any{"block_id": first.ID, "date": "2026-11-09", "start": "19:10"}))
	if conflict.Conflict == nil || !conflict.WithinAvailability {
		t.Fatalf("esperava conflito dentro da disponibilidade: %+v", conflict)
	}
	if conflict.Current.Blocks != 2 || conflict.Proposed.Blocks != 2 {
		t.Fatalf("contagem dos dias inesperada: %+v", conflict)
	}
	outside := decodeResponse[Simulation](t, requestJSON(t, application, http.MethodPost, "/api/plan/simulate", map[string]any{"block_id": first.ID, "date": "2026-11-15", "start": "19:00"}))
	if outside.WithinAvailability || outside.Conflict != nil {
		t.Fatalf("domingo sem disponibilidade deveria gerar aviso: %+v", outside)
	}
	var date, start string
	if err := application.db.QueryRow(`SELECT date,start FROM plan_blocks WHERE id=?`, first.ID).Scan(&date, &start); err != nil {
		t.Fatal(err)
	}
	if date != "2026-11-09" || start != "18:00" {
		t.Fatalf("simulação alterou o bloco: %s %s", date, start)
	}
}

func TestAssistantRequiresConfiguredKeyButAppWorksWithoutIt(t *testing.T) {
	application := testApp(t)
	response := requestJSON(t, application, http.MethodPost, "/api/ai/chat", map[string]string{"message": "Como foi minha semana?", "week": "2026-11-09"})
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "OpenRouter") {
		t.Fatalf("assistente deveria exigir configuração explícita: %d %s", response.Code, response.Body.String())
	}
	bootstrap := requestJSON(t, application, http.MethodGet, "/api/bootstrap?week=2026-11-09", nil)
	if bootstrap.Code != http.StatusOK {
		t.Fatalf("funcionalidades centrais devem operar sem IA: %d %s", bootstrap.Code, bootstrap.Body.String())
	}
}

func TestHandlerRejectsNonLocalRequests(t *testing.T) {
	application := testApp(t)
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Host = "127.0.0.1:8080"
	response := httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status %d, want %d", response.Code, http.StatusForbidden)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = "untrusted.example.test"
	response = httptest.NewRecorder()
	application.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("host arbitrário deveria ser recusado sem proxy confiável, status=%d", response.Code)
	}
}

func TestExportDoesNotContainOpenRouterSecret(t *testing.T) {
	application := testApp(t)
	if _, err := application.db.Exec(`INSERT INTO settings(key,value) VALUES('openrouter_key','secret-test-key'),('openrouter_model','openai/gpt-4o-mini')`); err != nil {
		t.Fatal(err)
	}
	response := requestJSON(t, application, http.MethodGet, "/api/export", nil)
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

type bootstrapPayload struct {
	Metrics  Metrics      `json:"metrics"`
	Twin     TwinAnalysis `json:"twin"`
	Report   WeeklyReport `json:"report"`
	Sessions []Session    `json:"sessions"`
}

func decodeBootstrap(t *testing.T, application *App, week string) bootstrapPayload {
	t.Helper()
	response := requestJSON(t, application, http.MethodGet, "/api/bootstrap?week="+week, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("bootstrap status %d: %s", response.Code, response.Body.String())
	}
	return decodeResponse[bootstrapPayload](t, response)
}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}
