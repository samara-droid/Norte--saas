package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	staticweb "enemsaas/web"
	_ "modernc.org/sqlite"
)

type App struct {
	db          *sql.DB
	rootDB      *sql.DB
	static      http.Handler
	aiCalls     *aiCallState
	usersDir    string
	userDBMu    *sync.Mutex
	userDBs     map[string]*sql.DB
	maxAccounts int
}

type Profile struct {
	Name         string          `json:"name"`
	Goal         string          `json:"goal"`
	TargetDate   string          `json:"target_date"`
	WeeklyHours  int             `json:"weekly_hours"`
	Availability json.RawMessage `json:"availability"`
}

type Subject struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
	Color    string `json:"color"`
}

type Block struct {
	ID       int64  `json:"id"`
	Date     string `json:"date"`
	Start    string `json:"start"`
	Duration int    `json:"duration"`
	Subject  string `json:"subject"`
	Content  string `json:"content"`
	Status   string `json:"status"`
}

type Session struct {
	ID         int64  `json:"id"`
	BlockID    int64  `json:"block_id"`
	Date       string `json:"date"`
	Start      string `json:"start"`
	Duration   int    `json:"duration"`
	Subject    string `json:"subject"`
	Content    string `json:"content"`
	Activity   string `json:"activity"`
	Focus      int    `json:"focus"`
	Difficulty int    `json:"difficulty"`
	Notes      string `json:"notes"`
}

func New(databasePath string) (*App, error) {
	maxAccounts, err := configuredMaxAccounts()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(databasePath), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;`); err != nil {
		db.Close()
		return nil, err
	}
	usersDir := databasePath + ".users"
	if err := os.MkdirAll(usersDir, 0o700); err != nil {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(usersDir, 0o700); err != nil && !os.IsPermission(err) {
		db.Close()
		return nil, err
	}
	if err := migrateAuth(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(databasePath, 0o600); err != nil && !os.IsPermission(err) {
		db.Close()
		return nil, err
	}
	static, err := fs.Sub(staticweb.Files, "dist")
	if err != nil {
		db.Close()
		return nil, err
	}
	application := &App{
		db: db, rootDB: db, static: http.FileServer(http.FS(static)),
		aiCalls: &aiCallState{}, usersDir: usersDir,
		userDBMu: &sync.Mutex{}, userDBs: map[string]*sql.DB{}, maxAccounts: maxAccounts,
	}
	if username, password := os.Getenv("NORTE_DEMO_USERNAME"), os.Getenv("NORTE_DEMO_PASSWORD"); username != "" && password != "" {
		if err := application.ensureDemoAccount(username, password); err != nil {
			_ = application.Close()
			return nil, err
		}
	}
	return application, nil
}

func (a *App) Close() error {
	a.userDBMu.Lock()
	defer a.userDBMu.Unlock()
	var closeErr error
	for _, db := range a.userDBs {
		if err := db.Close(); err != nil && closeErr == nil {
			closeErr = err
		}
	}
	if err := a.rootDB.Close(); err != nil && closeErr == nil {
		closeErr = err
	}
	return closeErr
}

func (a *App) tenantDB(userID string) (*sql.DB, error) {
	a.userDBMu.Lock()
	defer a.userDBMu.Unlock()
	if db := a.userDBs[userID]; db != nil {
		return db, nil
	}
	if len(userID) != 32 {
		return nil, errors.New("identificador de conta inválido")
	}
	for _, r := range userID {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return nil, errors.New("identificador de conta inválido")
		}
	}
	path := filepath.Join(a.usersDir, userID+".db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err = migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err = os.Chmod(path, 0o600); err != nil && !os.IsPermission(err) {
		_ = db.Close()
		return nil, err
	}
	a.userDBs[userID] = db
	return db, nil
}

func migrate(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS profile (id INTEGER PRIMARY KEY CHECK (id = 1), name TEXT NOT NULL DEFAULT '', goal TEXT NOT NULL DEFAULT 'ENEM', target_date TEXT NOT NULL DEFAULT '', weekly_hours INTEGER NOT NULL DEFAULT 10, availability TEXT NOT NULL DEFAULT '{}')`,
		`INSERT OR IGNORE INTO profile (id) VALUES (1)`,
		`CREATE TABLE IF NOT EXISTS subjects (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE, priority INTEGER NOT NULL DEFAULT 3, color TEXT NOT NULL DEFAULT '#7257d8')`,
		`CREATE TABLE IF NOT EXISTS plan_blocks (id INTEGER PRIMARY KEY AUTOINCREMENT, date TEXT NOT NULL, start TEXT NOT NULL, duration INTEGER NOT NULL CHECK(duration > 0), subject TEXT NOT NULL, content TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'planned' CHECK(status IN ('planned','done','postponed','cancelled')), created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS study_sessions (id INTEGER PRIMARY KEY AUTOINCREMENT, block_id INTEGER, date TEXT NOT NULL, start TEXT NOT NULL DEFAULT '', duration INTEGER NOT NULL CHECK(duration > 0), subject TEXT NOT NULL, content TEXT NOT NULL DEFAULT '', activity TEXT NOT NULL DEFAULT 'Leitura', focus INTEGER NOT NULL DEFAULT 0, difficulty INTEGER NOT NULL DEFAULT 0, notes TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_plan_blocks_date ON plan_blocks(date)`,
		`CREATE INDEX IF NOT EXISTS idx_study_sessions_date ON study_sessions(date)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("migração do banco: %w", err)
		}
	}
	// Instalações anteriores não tinham o vínculo opcional entre sessão e bloco.
	// ALTER TABLE ADD COLUMN é compatível com SQLite e preserva os dados existentes.
	if err := ensureColumn(db, "study_sessions", "block_id", "INTEGER"); err != nil {
		return fmt.Errorf("migração do banco: %w", err)
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_study_sessions_block ON study_sessions(block_id)`); err != nil {
		return fmt.Errorf("migração do banco: %w", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM subjects`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		for i, name := range []string{"Matemática", "Linguagens", "Ciências da Natureza", "Ciências Humanas", "Redação"} {
			colors := []string{"#7257d8", "#e17b5f", "#39a88a", "#e2a53b", "#4f91c4"}
			if _, err := db.Exec(`INSERT INTO subjects(name, priority, color) VALUES (?, ?, ?)`, name, 5-i/2, colors[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/auth/session", a.authSession)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "name": "Norte"})
	})
	mux.Handle("/", http.HandlerFunc(a.serveFrontend))
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, _, ok := a.authenticatedUser(w, r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "faça login para continuar"})
			return
		}
		db, err := a.tenantDB(userID)
		if err != nil {
			serverError(w, err)
			return
		}
		tenant := *a
		tenant.db = db
		tenant.apiHandler().ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r.RemoteAddr) || !validHost(r.Host) {
			http.Error(w, "acesso local ou por proxy local", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
				http.Error(w, "origem inválida", http.StatusForbidden)
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *App) apiHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bootstrap", a.bootstrap)
	mux.HandleFunc("PUT /api/profile", a.saveProfile)
	mux.HandleFunc("POST /api/subjects", a.createSubject)
	mux.HandleFunc("PATCH /api/subjects/{id}", a.updateSubject)
	mux.HandleFunc("DELETE /api/subjects/{id}", a.deleteSubject)
	mux.HandleFunc("POST /api/blocks", a.createBlock)
	mux.HandleFunc("POST /api/plan/preview", a.previewPlan)
	mux.HandleFunc("POST /api/plan/generate", a.previewPlan)
	mux.HandleFunc("POST /api/plan/apply", a.applyPlan)
	mux.HandleFunc("POST /api/plan/simulate", a.simulatePlan)
	mux.HandleFunc("PATCH /api/blocks/{id}", a.updateBlock)
	mux.HandleFunc("DELETE /api/blocks/{id}", a.deleteBlock)
	mux.HandleFunc("POST /api/sessions", a.createSession)
	mux.HandleFunc("PATCH /api/sessions/{id}", a.updateSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", a.deleteSession)
	mux.HandleFunc("PUT /api/settings", a.saveSettings)
	mux.HandleFunc("POST /api/ai/chat", a.chat)
	mux.HandleFunc("GET /api/export", a.exportData)
	mux.HandleFunc("DELETE /api/data", a.deleteData)
	return mux
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	return err == nil && net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
}

func validHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\") {
		return false
	}
	parsed, err := url.Parse("//" + host)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	if strings.EqualFold(os.Getenv("NORTE_TRUST_LOCAL_PROXY"), "true") {
		return true
	}
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "localhost" {
		return true
	}
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

func (a *App) serveFrontend(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
	if path != "." {
		if _, err := fs.Stat(staticweb.Files, filepath.ToSlash(filepath.Join("dist", path))); err == nil {
			a.static.ServeHTTP(w, r)
			return
		}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	index, err := staticweb.Files.ReadFile("dist/index.html")
	if err != nil {
		http.Error(w, "frontend não encontrado", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(index)
}

func (a *App) bootstrap(w http.ResponseWriter, r *http.Request) {
	week := r.URL.Query().Get("week")
	if parsed, err := time.Parse("2006-01-02", week); err != nil {
		week = weekStart(time.Now()).Format("2006-01-02")
	} else {
		week = weekStart(parsed).Format("2006-01-02")
	}
	start, _ := time.Parse("2006-01-02", week)
	end := start.AddDate(0, 0, 7)
	var profile Profile
	var availability string
	if err := a.db.QueryRow(`SELECT name, goal, target_date, weekly_hours, availability FROM profile WHERE id=1`).Scan(&profile.Name, &profile.Goal, &profile.TargetDate, &profile.WeeklyHours, &availability); err != nil {
		serverError(w, err)
		return
	}
	profile.Availability = json.RawMessage(availability)
	subjects := []Subject{}
	rows, err := a.db.Query(`SELECT id, name, priority, color FROM subjects ORDER BY priority DESC, name`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var s Subject
		if err = rows.Scan(&s.ID, &s.Name, &s.Priority, &s.Color); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		subjects = append(subjects, s)
	}
	rows.Close()
	blocks := []Block{}
	rows, err = a.db.Query(`SELECT id, date, start, duration, subject, content, status FROM plan_blocks WHERE date >= ? AND date < ? ORDER BY date, start`, week, end.Format("2006-01-02"))
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var b Block
		if err = rows.Scan(&b.ID, &b.Date, &b.Start, &b.Duration, &b.Subject, &b.Content, &b.Status); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		blocks = append(blocks, b)
	}
	rows.Close()
	sessions := []Session{}
	rows, err = a.db.Query(`SELECT id, COALESCE(block_id,0), date, start, duration, subject, content, activity, focus, difficulty, notes FROM study_sessions WHERE date >= ? AND date < ? ORDER BY date DESC, start DESC`, week, end.Format("2006-01-02"))
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var s Session
		if err = rows.Scan(&s.ID, &s.BlockID, &s.Date, &s.Start, &s.Duration, &s.Subject, &s.Content, &s.Activity, &s.Focus, &s.Difficulty, &s.Notes); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		sessions = append(sessions, s)
	}
	rows.Close()
	twin, err := a.twinAnalysis(week)
	if err != nil {
		serverError(w, err)
		return
	}
	report, err := buildWeeklyReport(week, subjects, blocks, sessions)
	if err != nil {
		serverError(w, err)
		return
	}
	var keyConfigured int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key='openrouter_key' AND value <> ''`).Scan(&keyConfigured)
	var model string
	_ = a.db.QueryRow(`SELECT value FROM settings WHERE key='openrouter_model'`).Scan(&model)
	if model == "" {
		model = "openai/gpt-4o-mini"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": profile, "subjects": subjects, "blocks": blocks, "sessions": sessions,
		"week": week, "metrics": metrics(blocks, sessions), "insights": twin.Insights, "twin": twin, "report": report,
		"settings": map[string]any{"openrouter_configured": keyConfigured > 0, "model": model},
	})
}

type Metrics struct {
	PlannedMinutes   int            `json:"planned_minutes"`
	StudiedMinutes   int            `json:"studied_minutes"`
	DoneMinutes      int            `json:"done_minutes"`
	DoneBlocks       int            `json:"done_blocks"`
	Postponed        int            `json:"postponed_blocks"`
	Pending          int            `json:"pending_blocks"`
	Cancelled        int            `json:"cancelled_blocks"`
	Sessions         int            `json:"sessions"`
	LinkedSessions   int            `json:"linked_sessions"`
	UnlinkedSessions int            `json:"unlinked_sessions"`
	BySubject        map[string]int `json:"by_subject"`
	BySubjectPlanned map[string]int `json:"by_subject_planned"`
	BySubjectDone    map[string]int `json:"by_subject_done"`
}

// metrics mantém três leituras separadas: tempo planejado, tempo registrado em
// sessões e duração dos blocos marcados como concluídos. O tempo concluído não
// é somado ao registrado para evitar contar a mesma execução duas vezes.
func metrics(blocks []Block, sessions []Session) Metrics {
	m := Metrics{
		BySubject:        map[string]int{},
		BySubjectPlanned: map[string]int{},
		BySubjectDone:    map[string]int{},
	}
	for _, b := range blocks {
		if b.Status != "cancelled" {
			m.PlannedMinutes += b.Duration
			m.BySubjectPlanned[b.Subject] += b.Duration
		}
		switch b.Status {
		case "done":
			m.DoneBlocks++
			m.DoneMinutes += b.Duration
			m.BySubjectDone[b.Subject] += b.Duration
		case "postponed":
			m.Postponed++
		case "planned":
			m.Pending++
		case "cancelled":
			m.Cancelled++
		}
	}
	for _, s := range sessions {
		m.StudiedMinutes += s.Duration
		m.BySubject[s.Subject] += s.Duration
		if s.BlockID > 0 {
			m.LinkedSessions++
		} else {
			m.UnlinkedSessions++
		}
	}
	m.Sessions = len(sessions)
	return m
}

func portugueseDay(day string) string {
	for k, v := range map[string]string{"Monday": "segunda-feira", "Tuesday": "terça-feira", "Wednesday": "quarta-feira", "Thursday": "quinta-feira", "Friday": "sexta-feira", "Saturday": "sábado", "Sunday": "domingo"} {
		if day == k {
			return v
		}
	}
	return day
}

func weekStart(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	offset := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -offset)
}

func (a *App) saveProfile(w http.ResponseWriter, r *http.Request) {
	var p Profile
	if err := decode(r, &p); err != nil {
		badRequest(w, err)
		return
	}
	if p.WeeklyHours < 0 || p.WeeklyHours > 168 {
		badRequest(w, errors.New("horas semanais devem estar entre 0 e 168"))
		return
	}
	availability := p.Availability
	if len(availability) == 0 || !json.Valid(availability) {
		availability = json.RawMessage(`{}`)
	}
	_, err := a.db.Exec(`UPDATE profile SET name=?, goal=?, target_date=?, weekly_hours=?, availability=? WHERE id=1`, strings.TrimSpace(p.Name), p.Goal, p.TargetDate, p.WeeklyHours, string(availability))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (a *App) createSubject(w http.ResponseWriter, r *http.Request) {
	var s Subject
	if err := decode(r, &s); err != nil {
		badRequest(w, err)
		return
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		badRequest(w, errors.New("informe o nome da matéria"))
		return
	}
	if s.Priority < 1 || s.Priority > 5 {
		s.Priority = 3
	}
	if s.Color == "" {
		s.Color = "#7257d8"
	}
	res, err := a.db.Exec(`INSERT INTO subjects(name,priority,color) VALUES(?,?,?)`, s.Name, s.Priority, s.Color)
	if err != nil {
		badRequest(w, errors.New("matéria já cadastrada ou inválida"))
		return
	}
	s.ID, _ = res.LastInsertId()
	writeJSON(w, http.StatusCreated, s)
}

func (a *App) deleteSubject(w http.ResponseWriter, r *http.Request) {
	if _, err := a.db.Exec(`DELETE FROM subjects WHERE id=?`, r.PathValue("id")); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) updateSubject(w http.ResponseWriter, r *http.Request) {
	var subject Subject
	if err := decode(r, &subject); err != nil {
		badRequest(w, err)
		return
	}
	if subject.Priority < 1 || subject.Priority > 5 {
		badRequest(w, errors.New("prioridade deve estar entre 1 e 5"))
		return
	}
	result, err := a.db.Exec(`UPDATE subjects SET priority=? WHERE id=?`, subject.Priority, r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "matéria não encontrada"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (a *App) createBlock(w http.ResponseWriter, r *http.Request) {
	var b Block
	if err := decode(r, &b); err != nil {
		badRequest(w, err)
		return
	}
	if err := validateBlock(b); err != nil {
		badRequest(w, err)
		return
	}
	if b.Status == "" {
		b.Status = "planned"
	}
	if b.Status != "planned" && b.Status != "done" && b.Status != "postponed" && b.Status != "cancelled" {
		badRequest(w, errors.New("status inválido"))
		return
	}
	if b.Status != "cancelled" {
		conflict, err := findConflict(a.db, b.Date, b.Start, b.Duration, 0)
		if err != nil {
			serverError(w, err)
			return
		}
		if conflict != nil {
			badRequest(w, errors.New(conflictText(conflict)))
			return
		}
	}
	res, err := a.db.Exec(`INSERT INTO plan_blocks(date,start,duration,subject,content,status) VALUES(?,?,?,?,?,?)`, b.Date, b.Start, b.Duration, b.Subject, b.Content, b.Status)
	if err != nil {
		serverError(w, err)
		return
	}
	b.ID, _ = res.LastInsertId()
	writeJSON(w, http.StatusCreated, b)
}

func validateBlock(b Block) error {
	if _, err := time.Parse("2006-01-02", b.Date); err != nil {
		return errors.New("data inválida")
	}
	start, err := time.Parse("15:04", b.Start)
	if err != nil {
		return errors.New("horário inválido")
	}
	if b.Duration < 5 || b.Duration > 720 {
		return errors.New("duração deve ser entre 5 e 720 minutos")
	}
	if start.Hour()*60+start.Minute()+b.Duration > 24*60 {
		return errors.New("o bloco precisa terminar no mesmo dia")
	}
	if strings.TrimSpace(b.Subject) == "" {
		return errors.New("selecione uma matéria")
	}
	return nil
}

type blockQuerier interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// findConflict procura um bloco ativo que se sobreponha ao intervalo pedido.
// Blocos cancelados não ocupam a agenda; o próprio bloco pode ser excluído da
// busca ao editar ou simular uma mudança.
func findConflict(q blockQuerier, date, start string, duration int, excludeID int64) (*Block, error) {
	startAt, err := time.Parse("15:04", start)
	if err != nil {
		return nil, err
	}
	begin := startAt.Hour()*60 + startAt.Minute()
	finish := begin + duration
	rows, err := q.Query(`SELECT id, date, start, duration, subject, content, status FROM plan_blocks WHERE date=? AND status<>'cancelled' AND id<>? ORDER BY start`, date, excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b Block
		if err := rows.Scan(&b.ID, &b.Date, &b.Start, &b.Duration, &b.Subject, &b.Content, &b.Status); err != nil {
			return nil, err
		}
		otherStart, err := time.Parse("15:04", b.Start)
		if err != nil {
			continue
		}
		otherBegin := otherStart.Hour()*60 + otherStart.Minute()
		if begin < otherBegin+b.Duration && finish > otherBegin {
			conflict := b
			return &conflict, nil
		}
	}
	return nil, rows.Err()
}

func conflictText(conflict *Block) string {
	return fmt.Sprintf("há conflito com %s às %s (%s)", conflict.Subject, conflict.Start, minutesText(conflict.Duration))
}

func (a *App) updateBlock(w http.ResponseWriter, r *http.Request) {
	var b Block
	if err := decode(r, &b); err != nil {
		badRequest(w, err)
		return
	}
	if b.Status != "planned" && b.Status != "done" && b.Status != "postponed" && b.Status != "cancelled" {
		badRequest(w, errors.New("status inválido"))
		return
	}
	if err := validateBlock(b); err != nil {
		badRequest(w, err)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		badRequest(w, errors.New("bloco inválido"))
		return
	}
	if b.Status != "cancelled" {
		conflict, err := findConflict(a.db, b.Date, b.Start, b.Duration, id)
		if err != nil {
			serverError(w, err)
			return
		}
		if conflict != nil {
			badRequest(w, errors.New(conflictText(conflict)))
			return
		}
	}
	result, err := a.db.Exec(`UPDATE plan_blocks SET date=?,start=?,duration=?,subject=?,content=?,status=? WHERE id=?`, b.Date, b.Start, b.Duration, b.Subject, b.Content, b.Status, id)
	if err != nil {
		serverError(w, err)
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bloco não encontrado"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (a *App) deleteBlock(w http.ResponseWriter, r *http.Request) {
	tx, err := a.db.Begin()
	if err != nil {
		serverError(w, err)
		return
	}
	// Sessões continuam válidas como registros avulsos quando o bloco é excluído.
	if _, err = tx.Exec(`UPDATE study_sessions SET block_id=NULL WHERE block_id=?`, r.PathValue("id")); err != nil {
		_ = tx.Rollback()
		serverError(w, err)
		return
	}
	if _, err = tx.Exec(`DELETE FROM plan_blocks WHERE id=?`, r.PathValue("id")); err != nil {
		_ = tx.Rollback()
		serverError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) createSession(w http.ResponseWriter, r *http.Request) {
	var s Session
	if err := decode(r, &s); err != nil {
		badRequest(w, err)
		return
	}
	if err := validateBlock(Block{Date: s.Date, Start: s.Start, Duration: s.Duration, Subject: s.Subject}); err != nil {
		badRequest(w, err)
		return
	}
	if s.Focus < 0 || s.Focus > 5 {
		s.Focus = 0
	}
	if s.Difficulty < 0 || s.Difficulty > 5 {
		s.Difficulty = 0
	}
	if s.Activity == "" {
		s.Activity = "Leitura"
	}
	if err := a.validateSessionLink(s.BlockID); err != nil {
		badRequest(w, err)
		return
	}
	res, err := a.db.Exec(`INSERT INTO study_sessions(block_id,date,start,duration,subject,content,activity,focus,difficulty,notes) VALUES(?,?,?,?,?,?,?,?,?,?)`, nullableID(s.BlockID), s.Date, s.Start, s.Duration, s.Subject, s.Content, s.Activity, s.Focus, s.Difficulty, s.Notes)
	if err != nil {
		serverError(w, err)
		return
	}
	s.ID, _ = res.LastInsertId()
	writeJSON(w, http.StatusCreated, s)
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func (a *App) validateSessionLink(blockID int64) error {
	if blockID <= 0 {
		return nil
	}
	var exists int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM plan_blocks WHERE id=?`, blockID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return errors.New("o bloco vinculado não existe mais; registre a sessão sem vínculo")
	}
	return nil
}

func (a *App) updateSession(w http.ResponseWriter, r *http.Request) {
	var s Session
	if err := decode(r, &s); err != nil {
		badRequest(w, err)
		return
	}
	if err := validateBlock(Block{Date: s.Date, Start: s.Start, Duration: s.Duration, Subject: s.Subject}); err != nil {
		badRequest(w, err)
		return
	}
	if s.Focus < 0 || s.Focus > 5 {
		s.Focus = 0
	}
	if s.Difficulty < 0 || s.Difficulty > 5 {
		s.Difficulty = 0
	}
	if s.Activity == "" {
		s.Activity = "Leitura"
	}
	if err := a.validateSessionLink(s.BlockID); err != nil {
		badRequest(w, err)
		return
	}
	_, err := a.db.Exec(`UPDATE study_sessions SET block_id=?,date=?,start=?,duration=?,subject=?,content=?,activity=?,focus=?,difficulty=?,notes=? WHERE id=?`, nullableID(s.BlockID), s.Date, s.Start, s.Duration, s.Subject, s.Content, s.Activity, s.Focus, s.Difficulty, s.Notes, r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (a *App) deleteSession(w http.ResponseWriter, r *http.Request) {
	if _, err := a.db.Exec(`DELETE FROM study_sessions WHERE id=?`, r.PathValue("id")); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) saveSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key   string `json:"key"`
		Model string `json:"model"`
	}
	if err := decode(r, &body); err != nil {
		badRequest(w, err)
		return
	}
	body.Key = strings.TrimSpace(body.Key)
	body.Model = strings.TrimSpace(body.Model)
	if body.Model == "" {
		body.Model = "openai/gpt-4o-mini"
	}
	if len(body.Model) > 160 || len(body.Key) > 300 {
		badRequest(w, errors.New("valor muito longo"))
		return
	}
	if body.Key != "" {
		_, err := a.db.Exec(`INSERT INTO settings(key,value) VALUES('openrouter_key',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, body.Key)
		if err != nil {
			serverError(w, err)
			return
		}
	}
	_, err := a.db.Exec(`INSERT INTO settings(key,value) VALUES('openrouter_model',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, body.Model)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (a *App) exportData(w http.ResponseWriter, r *http.Request) {
	tables := []string{"profile", "subjects", "plan_blocks", "study_sessions"}
	result := map[string]any{}
	for _, table := range tables {
		rows, err := a.db.Query(`SELECT * FROM ` + table)
		if err != nil {
			serverError(w, err)
			return
		}
		cols, _ := rows.Columns()
		entries := []map[string]any{}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for i := range vals {
				ptr[i] = &vals[i]
			}
			if err = rows.Scan(ptr...); err != nil {
				rows.Close()
				serverError(w, err)
				return
			}
			row := map[string]any{}
			for i, c := range cols {
				switch v := vals[i].(type) {
				case []byte:
					row[c] = string(v)
				default:
					row[c] = v
				}
			}
			entries = append(entries, row)
		}
		rows.Close()
		result[table] = entries
	}
	var model string
	_ = a.db.QueryRow(`SELECT value FROM settings WHERE key='openrouter_model'`).Scan(&model)
	var configured int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key='openrouter_key' AND value <> ''`).Scan(&configured)
	result["settings"] = map[string]any{"openrouter_model": model, "openrouter_key_configured": configured > 0}
	w.Header().Set("Content-Disposition", "attachment; filename=norte-export.json")
	writeJSON(w, http.StatusOK, result)
}

func (a *App) deleteData(w http.ResponseWriter, r *http.Request) {
	for _, table := range []string{"plan_blocks", "study_sessions", "subjects", "settings"} {
		if _, err := a.db.Exec(`DELETE FROM ` + table); err != nil {
			serverError(w, err)
			return
		}
	}
	if _, err := a.db.Exec(`UPDATE profile SET name='',goal='ENEM',target_date='',weekly_hours=10,availability='{}'`); err != nil {
		serverError(w, err)
		return
	}
	_, _ = a.db.Exec(`INSERT INTO subjects(name,priority,color) VALUES('Matemática',5,'#7257d8'),('Linguagens',4,'#e17b5f'),('Ciências da Natureza',3,'#39a88a'),('Ciências Humanas',3,'#e2a53b'),('Redação',2,'#4f91c4')`)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func badRequest(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}
func serverError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "erro interno ao acessar os dados"})
	log.Printf("erro interno: %v", err)
}
