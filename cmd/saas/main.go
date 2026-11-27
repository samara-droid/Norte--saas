package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"enemsaas/internal/app"
)

func main() {
	port := flag.String("port", "8080", "porta HTTP local")
	noBrowser := flag.Bool("no-browser", false, "não abrir o navegador automaticamente")
	dataDir := flag.String("data-dir", "", "pasta para data.db (padrão: ao lado do executável)")
	flag.Parse()

	dir := *dataDir
	if dir == "" {
		var err error
		var exe string
		if exe, err = os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		}
		// `go run` places its temporary executable in /tmp; keep development data
		// in the project/current directory instead of losing it after each run.
		if dir == "" || os.TempDir() == dir || filepath.HasPrefix(dir, filepath.Clean(os.TempDir())+string(os.PathSeparator)) {
			dir, _ = os.Getwd()
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatal(err)
	}

	application, err := app.New(filepath.Join(dir, "data.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer application.Close()

	address := net.JoinHostPort("127.0.0.1", *port)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatalf("não foi possível abrir %s: %v", address, err)
	}
	url := "http://127.0.0.1:" + strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	log.Printf("Norte disponível em %s (contas e sessões: %s)", url, filepath.Join(dir, "data.db"))
	if !*noBrowser {
		go func() {
			time.Sleep(350 * time.Millisecond)
			openBrowser(url)
		}()
	}
	server := &http.Server{Handler: application.Handler(), ReadHeaderTimeout: 5 * time.Second}
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func openBrowser(url string) {
	var command string
	var args []string
	switch runtime.GOOS {
	case "windows":
		command, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		command, args = "open", []string{url}
	default:
		command, args = "xdg-open", []string{url}
	}
	if command != "" {
		_ = exec.Command(command, args...).Start()
	}
}
