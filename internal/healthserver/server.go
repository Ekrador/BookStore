package healthserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type healthResponse struct {
	Service string `json:"service"`
	Status  string `json:"status"`
}

// Run запускает HTTP-эндпоинт проверки состояния приложения. Тот же бинарный файл
// принимает аргумент "healthcheck" для периодической проверки Docker.
func Run(serviceName string) error {
	return RunWithHandler(serviceName, nil)
}

// RunWithHandler запускает HTTP-сервер проверки состояния и переданный обработчик приложения.
func RunWithHandler(serviceName string, appHandler http.Handler) error {
	if IsHealthcheck() {
		return checkHealth()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(healthResponse{Service: serviceName, Status: "ok"})
	})
	if appHandler != nil {
		mux.Handle("/", appHandler)
	}

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(os.Stderr, "graceful shutdown: %v\n", err)
		}
	}()

	fmt.Fprintf(os.Stdout, "%s listening on %s\n", serviceName, addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// IsHealthcheck сообщает, запустил ли Docker этот бинарный файл для проверки состояния.
func IsHealthcheck() bool {
	return len(os.Args) > 1 && os.Args[1] == "healthcheck"
}

func checkHealth() error {
	client := http.Client{Timeout: time.Second}
	resp, err := client.Get("http://127.0.0.1:8080/health")
	if err != nil {
		return fmt.Errorf("request health endpoint: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %s", resp.Status)
	}
	return nil
}
