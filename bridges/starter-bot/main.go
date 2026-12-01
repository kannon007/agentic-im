package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/kannon007/agentic-im/bridges/starter-bot/bot"
)

func main() {
	serverURL := flag.String("server", getenv("OPENIM_SERVER_URL", "http://127.0.0.1:8090"), "agentic-im-server base URL")
	botID := flag.String("bot-id", getenv("OPENIM_BOT_ID", ""), "Bound Bot ID")
	botKey := flag.String("bot-key", "", "Bound Bot Key (defaults to OPENIM_BOT_KEY env)")
	workspaceID := flag.String("workspace", getenv("OPENIM_WORKSPACE_ID", "ws_default"), "Workspace ID")
	flag.Parse()

	resolvedBotKey := strings.TrimSpace(*botKey)
	if resolvedBotKey == "" {
		resolvedBotKey = strings.TrimSpace(os.Getenv("OPENIM_BOT_KEY"))
	}

	logger := log.New(os.Stdout, "[starter-bot] ", log.LstdFlags)

	cfg := bot.Config{
		ServerURL:   *serverURL,
		BotID:       *botID,
		BotKey:      resolvedBotKey,
		WorkspaceID: *workspaceID,
		Logger:      logger,
	}

	runner, err := bot.NewRunner(cfg)
	if err != nil {
		logger.Fatalf("invalid configuration (set OPENIM_BOT_ID and OPENIM_BOT_KEY): %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Printf("connecting unprivileged reference starter-bot id=%s server=%s", cfg.BotID, cfg.ServerURL)
	if err := runner.Run(ctx); err != nil {
		logger.Fatalf("starter-bot exited with error: %v", err)
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
